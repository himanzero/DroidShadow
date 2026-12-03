package com.droidshadow.companion

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.droidshadow.companion.data.AdbPrefsStore

/**
 * Receives unified ADB backup preferences pushed from the DroidShadow PC server / Web UI via
 * `adb shell am broadcast` and persists them into `Android/data/<pkg>/files/adb_prefs.json` when newer.
 */
class AdbPrefsSyncReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != ACTION_SYNC_ADB_PREFS) return
        if (!intent.hasExtra(EXTRA_CAPTURE_HOMESCREEN)) return
        val captureHomescreen = intent.getBooleanExtra(EXTRA_CAPTURE_HOMESCREEN, false)
        val updatedAt = intent.getLongExtra(EXTRA_UPDATED_AT, 0L)
        if (updatedAt <= 0L) return

        runCatching {
            AdbPrefsStore.saveIfNewer(context.applicationContext, captureHomescreen, updatedAt)
        }
    }

    companion object {
        const val ACTION_SYNC_ADB_PREFS = "com.droidshadow.companion.ACTION_SYNC_ADB_PREFS"
        const val EXTRA_CAPTURE_HOMESCREEN = "capture_homescreen"
        const val EXTRA_UPDATED_AT = "updated_at"
    }
}
