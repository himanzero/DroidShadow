package com.droidshadow.companion.sync

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import com.droidshadow.companion.R

/**
 * Lightweight non-exported foreground dataSync service that keeps the Companion process
 * alive during PC-orchestrated Stage 1.6 Smart Hybrid Wireless Sync transfers even if the
 * screen turns off. Falls back silently if the OS disallows foreground service start.
 */
class HybridSyncService : Service() {

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            stopSelf()
            return START_NOT_STICKY
        }

        val notification = buildNotification()
        runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                startForeground(
                    NOTIFICATION_ID,
                    notification,
                    ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
                )
            } else {
                startForeground(NOTIFICATION_ID, notification)
            }
        }.onFailure {
            stopSelf()
        }
        return START_NOT_STICKY
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        stopSelf()
    }

    private fun buildNotification(): Notification {
        val manager = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel = NotificationChannel(
                CHANNEL_ID,
                getString(R.string.notif_sync_channel_name),
                NotificationManager.IMPORTANCE_LOW,
            )
            manager.createNotificationChannel(channel)
        }
        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle(getString(R.string.notif_hybrid_sync_title))
            .setContentText(getString(R.string.sync_progress_hybrid_mtls))
            .setOngoing(true)
            .setSilent(true)
            .setProgress(0, 0, true)
            .build()
    }

    companion object {
        private const val CHANNEL_ID = "droidshadow_sync"
        private const val NOTIFICATION_ID = 4202
        private const val ACTION_STOP = "com.droidshadow.companion.ACTION_STOP_HYBRID_SERVICE"

        fun startGuard(context: Context) {
            runCatching {
                val intent = Intent(context, HybridSyncService::class.java)
                ContextCompat.startForegroundService(context, intent)
            }
        }

        fun stopGuard(context: Context) {
            runCatching {
                val intent = Intent(context, HybridSyncService::class.java)
                context.stopService(intent)
            }
        }
    }
}
