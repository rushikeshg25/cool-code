package dev.coolcode.mobile

import android.app.*
import android.content.Context
import android.content.Intent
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

        fun alert(app: CompanionApp, session: Session, before: JSONObject, now: JSONObject) {
            val prompts = now.optJSONObject("Prompt")
            val text = when {
                prompts != null && prompts.optString("ID") != before.optJSONObject("Prompt")?.optString("ID") ->
                    "An agent needs your input"
                before.optBoolean("Busy") && !now.optBoolean("Busy") -> when (now.optString("Status")) {
                    "Failed" -> "An agent encountered a problem"
                    "Done" -> "An agent finished"
                    else -> return
                }
                else -> return
            }
            val manager = app.getSystemService(NotificationManager::class.java)
            if (manager.areNotificationsEnabled()) {
                manager.notify(session.endpoint.pin, 2, notice(app, events, text))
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
        (application as CompanionApp).apply { watching = true; updateConnections() }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int) = START_NOT_STICKY
    override fun onDestroy() {
        (application as CompanionApp).apply { watching = false; updateConnections() }
        super.onDestroy()
    }
}
