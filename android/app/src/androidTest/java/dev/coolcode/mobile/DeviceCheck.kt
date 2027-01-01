package dev.coolcode.mobile

import android.content.Intent
import android.view.accessibility.AccessibilityNodeInfo
import android.app.Activity
import android.app.Instrumentation
import android.os.Bundle
import android.os.SystemClock
import java.io.File
import org.json.JSONObject
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit

// Opt-in test for a disposable project. The invitation enters via run-as
// stdin, never a build property, instrumentation argument or log message.
class DeviceCheck : Instrumentation() {
    private var ui = false
    private var startScreen = false
    private var background = false
    private var externalDrop = false
    private var testAddress: String? = null
    override fun onCreate(arguments: Bundle?) {
        ui = arguments?.getString("ui") == "true"
        background = arguments?.getString("background") == "true"
        externalDrop = arguments?.getString("externalDrop") == "true"
        testAddress = arguments?.getString("testAddress")
        startScreen = ui || background || arguments?.getString("foreground") == "true"
        super.onCreate(arguments)
        start()
    }

    private fun findNode(predicate: (AccessibilityNodeInfo) -> Boolean): AccessibilityNodeInfo {
        fun search(node: AccessibilityNodeInfo): AccessibilityNodeInfo? {
            if (node.packageName == targetContext.packageName && predicate(node)) return node
            for (i in 0 until node.childCount) {
                node.getChild(i)?.let { search(it)?.let { found -> return found } }
            }
            return null
        }
        val end = SystemClock.elapsedRealtime() + 30000
        while (SystemClock.elapsedRealtime() < end) {
            uiAutomation.rootInActiveWindow?.let { search(it) }?.let { return it }
            Thread.sleep(200)
        }
        error("missing control")
    }

    private fun enter(text: String) {
        val args = Bundle().apply { putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, text) }
        val end = SystemClock.elapsedRealtime() + 15000
        do {
            val editor = findNode { it.isEditable && it.isVisibleToUser }
            if (editor.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)) {
                waitForIdleSync()
                return
            }
            Thread.sleep(125)
        } while (SystemClock.elapsedRealtime() < end)
        error("editor unavailable")
    }

    private fun tap(label: String) {
        val end = SystemClock.elapsedRealtime() + 15000
        do {
            waitForIdleSync()
            var n = findNode { it.text?.toString() == label }
            while (!n.isClickable) n = n.parent ?: break
            if (n.isEnabled && n.isClickable && n.performAction(AccessibilityNodeInfo.ACTION_CLICK)) return
            Thread.sleep(125)
        } while (SystemClock.elapsedRealtime() < end)
        error("button unavailable")
    }

    override fun onStart() {
        var step = "read invitation"
        val report = Bundle()
        val started = SystemClock.elapsedRealtime()
        try {
            val app = targetContext.applicationContext as CompanionApp
            val input = File(targetContext.filesDir, "test-invite")
            val code = input.readText().trim()
            check(input.delete())
            val ep = Endpoint.parse(code)
            check(testAddress?.let { ep.address == it } ?: ep.address.startsWith("127.0.0.1:"))
            check(!background || !ui)
            if (startScreen) {
                step = "open screen"
                val intent = Intent(targetContext, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                val activity = if (background) {
                    // A locked screen can defer the first draw indefinitely.
                    // Observe launch without requiring a frame on the display.
                    val monitor = addMonitor(MainActivity::class.java.name, null, false)
                    targetContext.startActivity(intent)
                    checkNotNull(waitForMonitorWithTimeout(monitor, 20000))
                } else startActivitySync(intent)
                step = "start background monitoring"
                runOnMainSync { LiveService.watch(app, true) }
                val deadline = SystemClock.elapsedRealtime() + 8000
                while (!app.watching && SystemClock.elapsedRealtime() < deadline) Thread.sleep(100)
                check(app.watching)
                if (background) {
                    step = "move activity to background"
                    runOnMainSync { activity.moveTaskToBack(true) }
                    val until = SystemClock.elapsedRealtime() + 5000
                    var hidden = false
                    while (!hidden && SystemClock.elapsedRealtime() < until) {
                        runOnMainSync { hidden = app.watching && !app.visible }
                        if (!hidden) Thread.sleep(100)
                    }
                    check(hidden)
                }
            }
            step = "pin rejection"
            val split = code.split('|').toMutableList()
            split[2] = "a".repeat(43)
            val wrong = Endpoint.parse(split.joinToString("|"))
            val rejected = runCatching { wrong.post(wrong.client(), "pair") }.exceptionOrNull()
            if (rejected !is javax.net.ssl.SSLException) throw rejected ?: error("unexpected acceptance")
            check(rejected.identityRejected())
            check(!javax.net.ssl.SSLHandshakeException("Interrupted").identityRejected())
            step = "pair and receive first snapshot"
            if (ui) {
                if (app.sessions.isNotEmpty()) tap("+  Pair another project")
                enter(code)
                findNode { it.text?.toString() == "Connect" && it.isEnabled }
                tap("Connect")
            } else runOnMainSync {
                if (!startScreen) app.visible = true
                app.pair(code)
            }
            fun await(condition: () -> Boolean) {
                val end = SystemClock.elapsedRealtime() + 30000
                while (SystemClock.elapsedRealtime() < end) {
                    var ready = false
                    runOnMainSync {
                        ready = condition()
                        if (app.selected?.phase == "Pair again") report.putString("last_phase", "Pair again")
                    }
                    if (report.getString("last_phase") == "Pair again") error("pairing lost")
                    if (ready) return
                    Thread.sleep(70)
                }
                error("timeout")
            }
            await { app.selected?.connected == true }
            val session = checkNotNull(app.selected)
            report.putLong("pair_ms", SystemClock.elapsedRealtime() - started)
            step = "keystore"
            val saved = Vault(app).load().single { it.pin == ep.pin }
            val client = saved.client()
            check(runCatching { ep.post(client, "pair") }.exceptionOrNull() is AccessDenied)
            step = "list project"
            val latch = CountDownLatch(1)
            runOnMainSync {
                session.act("files") { if ("demo.go" in it.strings("files")) latch.countDown() }
            }
            check(latch.await(25, TimeUnit.SECONDS))
            step = "stream prompt"
            val sent = SystemClock.elapsedRealtime()
            val message = "Reply with the words Mobile test. No tools."
            if (ui) {
                findNode { it.text?.toString() == "Send" }
                enter(message)
                findNode { it.text?.toString() == "Send" && it.isEnabled }
                tap("Send")
            } else runOnMainSync { session.act("send", message) }
            await { session.busy || session.rows.any { it.optString("Role") == "assistant" } }
            report.putLong("first_update_ms", SystemClock.elapsedRealtime() - sent)
            step = "disconnect then recover"
            if (externalDrop) {
                await { !session.connected }
            } else {
                runOnMainSync { session.pause() }
                Thread.sleep(1800)
            }
            val recon = SystemClock.elapsedRealtime()
            if (!externalDrop) runOnMainSync { session.connect() }
            await { session.connected && !session.busy && session.rows.any { it.optString("Role") == "assistant" && it.optString("Text").contains("Mobile test", true) } }
            report.putLong("recover_ms", SystemClock.elapsedRealtime() - recon)
            if (ui) {
                step = "inspect changes"
                tap("Files")
                findNode { it.text?.toString() == "demo.go" }
                tap("Staged changes")
                findNode { it.text?.contains("diff --git") == true }
                step = "inspect chats"
                tap("Chats")
                findNode { it.text?.contains("Mobile test", true) == true }
                tap("Activity")
                findNode { it.text?.toString() == "Recent tools" }
                tap("Model")
                findNode { it.text?.toString() == "Current chat" }
                tap("Chat")
            }
            step = "confirm single delivery"
            runOnMainSync { check(session.rows.count { it.optString("Role") == "user" && it.optString("Text") == message } == 1) }
            if (background) {
                step = "confirm background monitoring"
                runOnMainSync { check(app.watching && !app.visible) }
                val manager = app.getSystemService(android.app.NotificationManager::class.java)
                if (manager.areNotificationsEnabled()) {
                    step = "completion notification"
                    await { manager.activeNotifications.any { it.tag == ep.pin && it.id == 2 } }
                    report.putString("notification", "posted")
                }
            }
            step = "missed and duplicate updates"
            fun frame(turn: String) = JSONObject().put("Session", "one").put("Turn", turn).put("Status", "Done")
            val last = frame("end")
            check(LiveService.alertText(frame("start"), last) == "An agent finished")
            check(LiveService.alertText(last, last) == null)
            check(LiveService.alertText(JSONObject(), last) == null)
            check(LiveService.alertText(frame("other").put("Session", "two"), last) == null)
            step = "revoke"
            runOnMainSync { session.act("revoke") }
            await { session !in app.sessions }
            check(Vault(app).load().none { it.pin == ep.pin })
            report.putString("result", "PASS")
            finish(Activity.RESULT_OK, report)
        } catch (e: Throwable) {
            report.putString("failed", step + " (" + e.javaClass.simpleName + ")")
            report.putString("cause", generateSequence(e) { it.cause }.take(5).map { it.javaClass.name }.joinToString())
            report.putString("at", e.stackTrace.take(4).joinToString())
            finish(Activity.RESULT_CANCELED, report)
        }
    }
}
