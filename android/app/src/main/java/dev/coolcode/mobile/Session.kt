package dev.coolcode.mobile

import android.app.Application
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.*
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject
import java.security.cert.CertificateException
import java.util.concurrent.Executors
import javax.net.ssl.SSLPeerUnverifiedException

// A dropped connection during the handshake can also throw an SSLException.
// Only a rejected identity or credential makes this pairing unusable.
internal fun Throwable.identityRejected() = generateSequence(this) { it.cause }.take(12).any {
    it is CertificateException || it is SSLPeerUnverifiedException
}

internal val main = Handler(Looper.getMainLooper())
internal val worker = Executors.newFixedThreadPool(4)
fun JSONObject.objects(key: String): List<JSONObject> {
    val a = optJSONArray(key) ?: return emptyList()
    return List(a.length()) { a.getJSONObject(it) }
}
fun JSONObject.strings(key: String): List<String> {
    val a = optJSONArray(key) ?: return emptyList()
    return List(a.length()) { a.getString(it) }
}

class CompanionApp : Application() {
    val sessions = mutableStateListOf<Session>()
    var selected by mutableStateOf<Session?>(null)
    var pairing by mutableStateOf(false)
    var problem by mutableStateOf("")
    var watching by mutableStateOf(false)
    var visible = false
    private val vault by lazy { Vault(this) }

    override fun onCreate() {
        super.onCreate()
        worker.execute {
            runCatching { vault.load() }.onSuccess { peers ->
                main.post { peers.forEach { add(it) } }
            }.onFailure { main.post { problem = "Could not read saved devices. Reset app storage and pair again." } }
        }
    }

    private fun add(endpoint: Endpoint): Session {
        sessions.firstOrNull { it.endpoint.pin == endpoint.pin }?.let { return it }
        val session = Session(this, endpoint)
        sessions.add(session)
        if (visible || watching) session.connect()
        return session
    }

    fun pair(code: String) {
        if (pairing) return
        pairing = true
        problem = ""
        worker.execute {
            var stage = "Paste the whole invitation from the laptop."
            try {
                val peer = Endpoint.parse(code)
                stage = if (peer.loopback) {
                    val port = peer.address.substringAfterLast(':')
                    "Check USB and run adb reverse --no-rebind localabstract:cool-code-$port tcp:$port on the laptop."
                } else "Check the laptop address, network and invitation."
                val result = peer.post(peer.client(), "pair")
                stage = "Could not store the connection securely. Restart sharing and pair again."
                val value = "cc1|${peer.address}|${peer.pin}|${result.getString("token")}"
                vault.save(value)
                main.post { selected = add(Endpoint.parse(value)) }
            } catch (e: Exception) {
                main.post {
                    problem = when {
                        e is AccessDenied -> "Invitation expired or already used. Restart sharing on the laptop."
                        e.identityRejected() -> "Laptop identity could not be verified. Scan a fresh invitation."
                        else -> stage
                    }
                }
            } finally {
                main.post { pairing = false }
            }
        }
    }

    fun forget(session: Session) {
        session.pause()
        worker.execute {
            val removed = vault.forget(session.endpoint)
            main.post {
                if (removed) {
                    sessions.remove(session)
                    if (selected === session) selected = null
                    getSystemService(android.app.NotificationManager::class.java).cancel(session.endpoint.pin, 2)
                    if (sessions.isEmpty()) LiveService.watch(this, false)
                } else session.issue = "Could not remove the saved connection. Check device storage."
            }
        }
    }

    fun updateConnections() = sessions.forEach {
        if (visible || watching) it.connect() else it.pause()
    }
}

class Session(private val app: CompanionApp, val endpoint: Endpoint) {
    private val client = endpoint.client()
    private var socket: WebSocket? = null
    private var accessEnded = false
    private var attempt = 0
    private var generation = 0
    var state by mutableStateOf(JSONObject())
        private set
    var rows by mutableStateOf(emptyList<JSONObject>())
        private set
    var connected by mutableStateOf(false)
        private set
    var sending by mutableStateOf(false)
        private set
    var issue by mutableStateOf("")
    var phase by mutableStateOf("Connecting")
        private set
    var draft by mutableStateOf("")
    val busy get() = state.optBoolean("Busy")
    val ready get() = connected && !sending
    val project get() = state.optString("Project", endpoint.address)
    val status get() = if (connected) {
        if (state.hasPrompt()) "Needs input" else state.optString("Status").ifBlank { if (busy) "Working" else "Ready" }
    } else phase

    fun pause() {
        generation++
        socket?.cancel()
        socket = null
        connected = false
        if (!accessEnded) phase = "Disconnected"
    }

    // A suspended route may leave a socket open with no live peer. Refresh
    // the snapshot only. POSTs may have reached the host and must not replay.
    fun refresh() {
        if (accessEnded || !(app.watching || app.visible)) return
        pause()
        client.connectionPool.evictAll()
        connect()
    }

    fun connect() {
        if (socket != null || accessEnded) return
        phase = if (attempt == 0) "Connecting" else "Reconnecting"
        val id = ++generation
        socket = client.newWebSocket(endpoint.request("live").build(), object : WebSocketListener() {
            override fun onMessage(webSocket: WebSocket, text: String) {
                val data = runCatching { JSONObject(text) }.getOrNull() ?: return
                main.post {
                    if (id != generation) return@post
                    attempt = 0
                    val reset = data.optBoolean("Reset")
                    val old = state
                    if (data.optString("Session") != old.optString("Session")) draft = ""
                    if (reset || old.optLong("Cursor") != data.optLong("Cursor")) {
                        rows = ((if (reset) emptyList() else rows) + data.objects("Rows")).takeLast(80)
                    }
                    if (!reset && data.optBoolean("AppendStream")) {
                        data.put("Stream", old.optString("Stream") + data.optString("Stream"))
                    }
                    state = data
                    connected = data.optString("Session").isNotEmpty()
                    if (connected) phase = "Connected"
                    if (app.watching) LiveService.alert(app, this@Session, old, data)
                }
            }

            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
                lost(false)
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) =
                lost(t.identityRejected() || response?.code == 401 || response?.code == 403)

            private fun lost(expired: Boolean) {
                main.post {
                    if (id != generation) return@post
                    connected = false
                    socket = null
                    accessEnded = expired
                    phase = if (expired) "Pair again" else "Reconnecting"
                    if (!expired) {
                        val delay = (1000L shl attempt.coerceAtMost(5))
                        attempt++
                        main.postDelayed({ if (id == generation) connect() }, delay)
                    }
                }
            }
        })
    }

    // Keep the exact turn and prompt the person reviewed, even if device
    // authentication took long enough for the desktop to move on.
    fun act(op: String, value: String = "", expected: JSONObject = state, done: (JSONObject) -> Unit = {}) {
        if (!ready) return
        val inspect = op in listOf("files", "read", "diff", "threads", "models")
        if (!inspect) sending = true
        issue = ""
        val action = JSONObject().put("Op", op).put("Value", value)
            .put("Session", expected.optString("Session")).put("Turn", expected.optString("Turn"))
            .put("Prompt", expected.optJSONObject("Prompt")?.optString("ID") ?: "")
        worker.execute {
            val result = runCatching { endpoint.post(client, if (op == "revoke") "revoke" else "action", action) }
            main.post {
                if (!inspect) sending = false
                if (this !in app.sessions) return@post
                result.onSuccess {
                    if (op == "revoke") app.forget(this)
                    else if (expected.optString("Session") == state.optString("Session")) done(it)
                }.onFailure {
                    issue = when (it) {
                        is ActionError -> it.message.orEmpty()
                        is AccessDenied -> "Access ended. Pair with the laptop again."
                        else -> if (inspect) {
                            "Could not load the result. Check the connection and try again."
                        } else "No confirmation from the laptop. Check the chat before retrying."
                    }
                }
            }
        }
    }
}

fun JSONObject.hasPrompt() = optJSONObject("Prompt") != null
