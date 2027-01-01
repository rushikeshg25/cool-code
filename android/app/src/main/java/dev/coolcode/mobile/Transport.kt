package dev.coolcode.mobile

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.io.IOException
import java.net.InetAddress
import java.net.Proxy
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.Base64
import java.util.concurrent.TimeUnit
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager

// Every invitation names a single IP and the exact ephemeral certificate
// displayed by that laptop. Never follow redirects with a pairing secret.
class Endpoint private constructor(val address: String, val pin: String, private val credential: String) {
    companion object {
        fun parse(text: String): Endpoint {
            val parts = text.trim().split('|')
            require(parts.size == 4 && parts[0] == "cc1")
            val (_, address, pin, secret) = parts
            require(listOf(pin, secret).all { it.matches(Regex("[A-Za-z0-9_-]{43}")) })
            require(address.matches(Regex("""(?:[0-9.]+|\[[\da-fA-F:]+]):[0-9]{1,5}""")))
            val url = "https://$address/".toHttpUrl()
            val ip = InetAddress.getByName(url.host)
            val b = ip.address
            val tail = b.size == 4 && b[0].toInt() == 100 && b[1].toInt() in 64..127
            val local6 = b.size == 16 && (b[0].toInt() and 254) == 252
            require(ip.isLoopbackAddress || ip.isSiteLocalAddress || local6 || tail)
            return Endpoint(address, pin, secret)
        }
    }

    val loopback get() = address.startsWith("127.0.0.1:")

    fun client(): OkHttpClient {
        val expected = Base64.getUrlDecoder().decode(pin)
        val trust = object : X509TrustManager {
            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
            override fun checkClientTrusted(chain: Array<X509Certificate>, type: String) =
                throw CertificateException()
            override fun checkServerTrusted(chain: Array<X509Certificate>, type: String) {
                val cert = chain.firstOrNull() ?: throw CertificateException()
                cert.checkValidity()
                if (!MessageDigest.isEqual(expected, MessageDigest.getInstance("SHA-256").digest(cert.encoded))) {
                    throw CertificateException("The laptop identity changed")
                }
            }
        }
        val tls = SSLContext.getInstance("TLS").apply { init(null, arrayOf(trust), null) }
        return OkHttpClient.Builder().sslSocketFactory(tls.socketFactory, trust)
            .apply { if (loopback) socketFactory(UsbSocketFactory) }
            .proxy(Proxy.NO_PROXY).followRedirects(false).followSslRedirects(false)
            .retryOnConnectionFailure(false).pingInterval(20, TimeUnit.SECONDS)
            .connectTimeout(6, TimeUnit.SECONDS).readTimeout(25, TimeUnit.SECONDS).build()
    }

    fun request(path: String) = Request.Builder().url("https://$address/$path")
        .header("Authorization", "Bearer $credential")

    fun post(client: OkHttpClient, path: String, data: JSONObject = JSONObject()): JSONObject {
        val req = request(path).post(data.toString().toRequestBody()).build()
        client.newCall(req).execute().use { response ->
            if (response.code == 204) return JSONObject()
            if (response.code == 401 || response.code == 403) throw AccessDenied()
            if (!response.isSuccessful && response.code != 409) throw IOException()
            val result = JSONObject(response.body?.string() ?: throw IOException())
            if (!response.isSuccessful) throw ActionError(result.optString("error").take(240))
            return result
        }
    }
}

class AccessDenied : IOException()
class ActionError(message: String) : IOException(message)

// Only sealed tokens are persisted. Messages, files and invitations stay in memory.
class Vault(context: Context) {
    private val prefs = context.getSharedPreferences("paired", Context.MODE_PRIVATE)
    private val alias = "cool-code-mobile"
    private fun key(): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        return store.getKey(alias, null) as? SecretKey ?: KeyGenerator.getInstance(
            KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore"
        ).apply {
            init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
        }.generateKey()
    }

    @Synchronized fun save(value: String) {
        val peer = Endpoint.parse(value)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key())
        val bytes = cipher.iv + cipher.doFinal(value.toByteArray())
        check(prefs.edit().putString(peer.pin, Base64.getEncoder().encodeToString(bytes)).commit())
    }

    @Synchronized fun load() = prefs.all.values.map { sealed ->
        val bytes = Base64.getDecoder().decode(sealed as String)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes, 0, 12))
        Endpoint.parse(String(cipher.doFinal(bytes, 12, bytes.size - 12)))
    }

    @Synchronized fun forget(peer: Endpoint) = prefs.edit().remove(peer.pin).commit()
}
