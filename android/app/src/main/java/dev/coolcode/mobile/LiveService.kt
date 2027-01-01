package dev.coolcode.mobile

import android.app.*
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.os.PowerManager
import org.json.JSONObject

class LiveService : Service() {
    companion object {
        private const val monitorChannel = "watch"
        private const val events = "events"

        fun watch(app: CompanionApp, enabled: Boolean) {
            val intent = Intent(app, LiveService::class.java)
            if (!enabled) {
                app.stopService(intent)
                return
            }
            runCatching { app.startForegroundService(intent) }.onFailure {
                app.problem = "Android could not start background monitoring."
            }
        }

        private fun notice(context: Context, channel: String, text: String): Notification {
            val intent = Intent(context, MainActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
            return Notification.Builder(context, channel)
                .setSmallIcon(android.R.drawable.stat_notify_sync_noanim)
                .setContentTitle(context.getString(R.string.app_name))
                .setContentText(text)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentIntent(PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE))
                .setOngoing(channel == monitorChannel).setAutoCancel(channel == events).build()
        }

        internal fun alertText(before: JSONObject, now: JSONObject): String? {
            val prompts = now.optJSONObject("Prompt")
            val sameChat = before.optString("Session").isNotEmpty() &&
                before.optString("Session") == now.optString("Session")
            // A whole turn can run while the phone has no network. The host
            // changes Turn on completion even when we missed the busy frame.
            val advanced = before.optString("Turn") != now.optString("Turn")
            return when {
                prompts != null && prompts.optString("ID") != before.optJSONObject("Prompt")?.optString("ID") ->
                    "An agent needs your input"
                sameChat && (before.optBoolean("Busy") || advanced) && !now.optBoolean("Busy") -> when (now.optString("Status")) {
                    "Failed" -> "An agent encountered a problem"
                    "Done" -> "An agent finished"
                    else -> null
                }
                else -> null
            }
        }

        fun alert(app: CompanionApp, session: Session, before: JSONObject, now: JSONObject) {
            val text = alertText(before, now) ?: return
            val manager = app.getSystemService(NotificationManager::class.java)
            if (manager.areNotificationsEnabled()) {
                manager.notify(session.endpoint.pin, 2, notice(app, events, text))
            }
        }
    }

    private val app get() = application as CompanionApp
    private val connectivity by lazy { getSystemService(ConnectivityManager::class.java) }
    private val network = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            if (!app.watching) return
            app.sessions.filterNot { it.endpoint.loopback }.forEach { it.refresh() }
        }
    }
    private val idle = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (app.watching && !getSystemService(PowerManager::class.java).isDeviceIdleMode) {
                app.sessions.forEach { it.refresh() }
            }
        }
    }

    override fun onBind(intent: Intent?) = null
    override fun onCreate() {
        super.onCreate()
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(monitorChannel, "Monitoring", NotificationManager.IMPORTANCE_LOW))
        manager.createNotificationChannel(NotificationChannel(events, "Agent updates", NotificationManager.IMPORTANCE_HIGH))
        startForeground(1, notice(this, monitorChannel, "Monitoring shared projects"))
        connectivity.registerDefaultNetworkCallback(network, main)
        registerReceiver(idle, IntentFilter(PowerManager.ACTION_DEVICE_IDLE_MODE_CHANGED))
        app.watching = true
        app.updateConnections()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int) = START_STICKY
    override fun onDestroy() {
        app.watching = false
        connectivity.unregisterNetworkCallback(network)
        unregisterReceiver(idle)
        app.updateConnections()
        super.onDestroy()
    }
}
