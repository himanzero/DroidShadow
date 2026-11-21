package com.driodshadow.companion.sync

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import androidx.core.content.ContextCompat
import androidx.work.CoroutineWorker
import androidx.work.WorkerParameters
import com.driodshadow.companion.data.ContentExtractor
import com.driodshadow.companion.model.CalendarEventRecord
import com.driodshadow.companion.model.CallLogRecord
import com.driodshadow.companion.model.ContactRecord
import com.driodshadow.companion.model.DatasetKind
import com.driodshadow.companion.model.DeviceProfile
import com.driodshadow.companion.model.SmsRecord
import com.driodshadow.companion.model.StartSessionReq
import com.driodshadow.companion.net.DriodShadowClient
import com.driodshadow.companion.net.MTLSStore
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import java.nio.charset.StandardCharsets

/**
 * Periodic WorkManager worker that silently syncs personal datasets to the paired
 * DriodShadow PC vault over LAN mTLS (or configured server URL) on unmetered Wi-Fi.
 */
class BackgroundSyncWorker(
    appContext: Context,
    params: WorkerParameters,
) : CoroutineWorker(appContext, params) {

    private val json = Json { encodeDefaults = true }

    override suspend fun doWork(): Result {
        val prefs = applicationContext.getSharedPreferences("driodshadow_prefs", Context.MODE_PRIVATE)
        val mtlsStore = MTLSStore(applicationContext)
        val paired = mtlsStore.state()

        val savedUrl = prefs.getString("server_url", "").orEmpty().trim()
        val targetUrl = when {
            paired.paired && (savedUrl.isEmpty() || savedUrl.startsWith("http://127.0.0.1")) -> paired.serverUrl
            savedUrl.isNotEmpty() -> savedUrl
            paired.paired -> paired.serverUrl
            else -> return Result.success()
        }
        val token = prefs.getString("token", "").orEmpty()

        val categories = listOf(
            DatasetKind.CONTACTS to Manifest.permission.READ_CONTACTS,
            DatasetKind.SMS to Manifest.permission.READ_SMS,
            DatasetKind.CALL_LOGS to Manifest.permission.READ_CALL_LOG,
            DatasetKind.CALENDAR to Manifest.permission.READ_CALENDAR,
        ).filter { (kind, perm) ->
            val enabled = prefs.getBoolean("cat_enabled_${kind.apiKind}", true)
            val granted = ContextCompat.checkSelfPermission(applicationContext, perm) == PackageManager.PERMISSION_GRANTED
            enabled && granted
        }

        if (categories.isEmpty()) {
            recordStatus(prefs, "skipped_no_permissions")
            return Result.success()
        }

        return try {
            val health = DriodShadowClient.checkHealth(targetUrl, token, mtlsStore)
            if (health.vaultState != "unlocked") {
                recordStatus(prefs, "skipped_vault_locked")
                return Result.success()
            }

            val profile = ContentExtractor.buildDeviceProfile()
            val deviceId = paired.deviceId.ifBlank {
                "${profile.manufacturer}-${profile.model}".lowercase().replace(' ', '-')
            }
            val session = DriodShadowClient.startSession(
                baseUrl = targetUrl,
                token = token,
                req = StartSessionReq(
                    deviceId = deviceId,
                    deviceModel = profile.marketName,
                    androidVersion = profile.androidVersion,
                ),
                mtlsStore = mtlsStore,
            )

            val profileBytes = json.encodeToString(DeviceProfile.serializer(), profile)
                .toByteArray(StandardCharsets.UTF_8)
            DriodShadowClient.uploadStructured(
                baseUrl = targetUrl,
                token = token,
                sessionId = session.sessionId,
                kind = "device_info",
                jsonPayload = profileBytes,
                mtlsStore = mtlsStore,
            )

            val resolver = applicationContext.contentResolver
            for ((kind, _) in categories) {
                val payload = when (kind) {
                    DatasetKind.CONTACTS ->
                        json.encodeToString(ListSerializer(ContactRecord.serializer()), ContentExtractor.extractContacts(resolver))
                    DatasetKind.SMS ->
                        json.encodeToString(ListSerializer(SmsRecord.serializer()), ContentExtractor.extractSms(resolver))
                    DatasetKind.CALL_LOGS ->
                        json.encodeToString(ListSerializer(CallLogRecord.serializer()), ContentExtractor.extractCallLogs(resolver))
                    DatasetKind.CALENDAR ->
                        json.encodeToString(ListSerializer(CalendarEventRecord.serializer()), ContentExtractor.extractCalendar(resolver))
                }.toByteArray(StandardCharsets.UTF_8)

                DriodShadowClient.uploadStructured(
                    baseUrl = targetUrl,
                    token = token,
                    sessionId = session.sessionId,
                    kind = kind.apiKind,
                    jsonPayload = payload,
                    mtlsStore = mtlsStore,
                )
            }

            val snap = DriodShadowClient.commitSession(
                baseUrl = targetUrl,
                token = token,
                sessionId = session.sessionId,
                tags = listOf("android-companion", "background-sync"),
                mtlsStore = mtlsStore,
            )
            recordStatus(prefs, "ok:${snap.id}")
            Result.success()
        } catch (e: Exception) {
            recordStatus(prefs, "error:${e.message ?: e.javaClass.simpleName}")
            if (runAttemptCount < 2) Result.retry() else Result.failure()
        }
    }

    private fun recordStatus(prefs: android.content.SharedPreferences, status: String) {
        prefs.edit()
            .putLong("last_bg_sync_ms", System.currentTimeMillis())
            .putString("last_bg_sync_status", status)
            .apply()
    }
}
