package com.driodshadow.companion

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import com.driodshadow.companion.data.ExcludesStore
import kotlinx.serialization.json.Json

/**
 * Receives unified exclude rules pushed from the DriodShadow PC server / Web UI via `adb shell am broadcast`
 * and persists them into `Android/data/<pkg>/files/excludes.json` when newer.
 */
class ExcludesSyncReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != ACTION_SYNC_EXCLUDES) return
        val rawJson = intent.getStringExtra(EXTRA_EXCLUDES_JSON) ?: return
        val updatedAt = intent.getLongExtra(EXTRA_UPDATED_AT, 0L)
        if (updatedAt <= 0L) return

        runCatching {
            val list = Json.decodeFromString<List<String>>(rawJson)
            ExcludesStore.saveIfNewer(context.applicationContext, list, updatedAt)
        }
    }

    companion object {
        const val ACTION_SYNC_EXCLUDES = "com.driodshadow.companion.ACTION_SYNC_EXCLUDES"
        const val EXTRA_EXCLUDES_JSON = "excludes_json"
        const val EXTRA_UPDATED_AT = "updated_at"
    }
}
