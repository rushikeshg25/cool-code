package dev.coolcode.mobile

import android.net.LocalSocket
import android.net.LocalSocketAddress
import java.io.IOException
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import java.net.SocketAddress
import java.net.SocketException
import javax.net.SocketFactory

// An ADB localabstract reverse avoids unreliable TCP loopback on some phones.
// OkHttp still owns TLS, verifies the invitation pin and sends the HTTP request
// only after the handshake. Fall back only before any bytes have been sent.
internal object UsbSocketFactory : SocketFactory() {
    override fun createSocket(): Socket = UsbSocket()
    override fun createSocket(host: String, port: Int): Socket = throw SocketException()
    override fun createSocket(host: InetAddress, port: Int): Socket = throw SocketException()
    override fun createSocket(host: String, port: Int, addr: InetAddress, local: Int): Socket = throw SocketException()
    override fun createSocket(host: InetAddress, port: Int, addr: InetAddress, local: Int): Socket = throw SocketException()
}

private class UsbSocket : Socket() {
    @Volatile private var usb: LocalSocket? = null
    private var target: InetSocketAddress? = null
    override fun connect(endpoint: SocketAddress, timeout: Int) {
        require(endpoint is InetSocketAddress && endpoint.address.isLoopbackAddress)
        val local = LocalSocket()
        try {
            local.connect(LocalSocketAddress("cool-code-${endpoint.port}"))
        } catch (e: IOException) {
            local.close()
            super.connect(endpoint, timeout)
            return
        }
        synchronized(this) {
            if (isClosed) {
                local.close()
                throw SocketException("Socket closed")
            }
            usb = local
            target = endpoint
            local.soTimeout = super.getSoTimeout()
        }
    }

    override fun getInetAddress(): InetAddress? = target?.address ?: super.getInetAddress()
    override fun getPort() = target?.port ?: super.getPort()
    override fun isConnected() = usb != null || super.isConnected()
    override fun getInputStream() = usb?.inputStream ?: super.getInputStream()
    override fun getOutputStream() = usb?.outputStream ?: super.getOutputStream()
    override fun setSoTimeout(ms: Int) {
        super.setSoTimeout(ms)
        usb?.soTimeout = ms
    }
    @Synchronized override fun close() {
        try { usb?.close() } finally { super.close() }
    }
}
