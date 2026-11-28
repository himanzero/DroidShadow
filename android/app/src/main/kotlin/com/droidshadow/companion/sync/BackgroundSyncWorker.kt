package com.droidshadow.companion.sync

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.Environment
import android.os.SystemClock
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import androidx.work.CoroutineWorker
import androidx.work.ForegroundInfo
import androidx.work.WorkerParameters
import com.droidshadow.companion.R
import com.droidshadow.companion.data.ContentExtractor
import com.droidshadow.companion.data.FileBackupScanner
import com.droidshadow.companion.data.FileBackupUploader
import com.droidshadow.companion.model.CalendarEventRecord
import com.droidshadow.companion.model.CallLogRecord
import com.droidshadow.companion.model.ContactRecord
import com.droidshadow.companion.model.DatasetKind
import com.droidshadow.companion.model.DeviceProfile
import com.droidshadow.companion.model.SmsRecord
import com.droidshadow.companion.model.StartSessionReq
import com.droidshadow.companion.net.DeviceIdentityStore
import com.droidshadow.companion.net.DroidShadowClient
import com.droidshadow.companion.net.MTLSStore
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import java.nio.charset.StandardCharsets

/**
 * Periodic WorkManager worker that syncs personal datasets and optional incremental files
 * to the paired DroidShadow PC vault over LAN mTLS (or configured server URL) on unmetered Wi-Fi.
 */
class BackgroundSyncWorker(
    appContext: Context,
    params: WorkerParameters,
) : CoroutineWorker(appContext, params) {

    private val json = Json { encodeDefaults = true }

    override suspend fun doWork(): Result {
        val prefs = applicationContext.getSharedPreferences("droidshadow_prefs", Context.MODE_PRIVATE)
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

        val selectedDirSet = FileBackupUploader.getSelectedDirs(prefs)
        val orderedDirs = FileBackupScanner.DEFAULT_DIRECTORIES.filter { it in selectedDirSet }
        val doFileBackup = FileBackupUploader.isFileBackupEnabled(prefs) &&
            FileBackupUploader.hasStoragePermission(applicationContext) &&
            orderedDirs.isNotEmpty()

        if (categories.isEmpty() && !doFileBackup) {
            recordStatus(prefs, "skipped_no_permissions")
            return Result.success()
        }

        val notificationManager =
            applicationContext.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        ensureNotificationChannel(notificationManager)

        // Promote to foreground dataSync service so Android / ColorOS does not kill long uploads.
        runCatching {
            setForeground(
                createForegroundInfo(
                    contentText = applicationContext.getString(R.string.notif_sync_starting),
                    progress = 0,
                    max = 0,
                    indeterminate = true,
                ),
            )
        }

        return try {
            val health = DroidShadowClient.checkHealth(targetUrl, token, mtlsStore)
            if (health.vaultState != "unlocked") {
                recordStatus(prefs, "skipped_vault_locked")
                return Result.success()
            }

            val profile = ContentExtractor.buildDeviceProfile()
            val deviceIdentityStore = DeviceIdentityStore(applicationContext)
            val deviceId = deviceIdentityStore.resolveEffectiveDeviceId(
                manufacturer = profile.manufacturer,
                model = profile.model,
            )
            val session = DroidShadowClient.startSession(
                baseUrl = targetUrl,
                token = token,
                req = StartSessionReq(
                    deviceId = deviceId,
                    deviceModel = profile.marketName,
                    androidVersion = profile.androidVersion,
                    lastSnapshotId = "latest",
                ),
                mtlsStore = mtlsStore,
            )

            val profileBytes = json.encodeToString(DeviceProfile.serializer(), profile)
                .toByteArray(StandardCharsets.UTF_8)
            DroidShadowClient.uploadStructured(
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

                DroidShadowClient.uploadStructured(
                    baseUrl = targetUrl,
                    token = token,
                    sessionId = session.sessionId,
                    kind = kind.apiKind,
                    jsonPayload = payload,
                    mtlsStore = mtlsStore,
                )
            }

            if (doFileBackup) {
                var lastNotifMs = 0L
                val excludes = com.droidshadow.companion.data.ExcludesStore.load(applicationContext).excludes
                FileBackupUploader.syncFiles(
                    baseUrl = targetUrl,
                    token = token,
                    sessionId = session.sessionId,
                    mtlsStore = mtlsStore,
                    rootDir = Environment.getExternalStorageDirectory(),
                    selectedDirs = orderedDirs,
                    chunkerConfig = session.chunker,
                    excludes = excludes,
                ) { progress ->
                    val now = SystemClock.elapsedRealtime()
                    if (progress.filesTotal > 0 &&
                        (now - lastNotifMs >= NOTIF_THROTTLE_MS || progress.filesDone == progress.filesTotal)
                    ) {
                        lastNotifMs = now
                        updateNotification(
                            notificationManager = notificationManager,
                            contentText = applicationContext.getString(
                                R.string.notif_sync_files_progress,
                                progress.filesDone,
                                progress.filesTotal,
                                progress.chunksUploaded,
                            ),
                            progress = progress.filesDone,
                            max = progress.filesTotal,
                            indeterminate = false,
                        )
                    }
                }
            }

            updateNotification(
                notificationManager = notificationManager,
                contentText = applicationContext.getString(R.string.notif_sync_committing),
                progress = 0,
                max = 0,
                indeterminate = true,
            )

            val tags = buildList {
                add("android-companion")
                add("background-sync")
                if (categories.isNotEmpty()) add("personal-data")
                if (doFileBackup) add("files")
            }
            val snap = DroidShadowClient.commitSession(
                baseUrl = targetUrl,
                token = token,
                sessionId = session.sessionId,
                tags = tags,
                mtlsStore = mtlsStore,
            )
            recordStatus(prefs, "ok:${snap.id}")
            Result.success()
        } catch (e: Exception) {
            recordStatus(prefs, "error:${e.message ?: e.javaClass.simpleName}")
            if (runAttemptCount < 2) Result.retry() else Result.failure()
        }
    }

    private fun ensureNotificationChannel(manager: NotificationManager) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val channel = NotificationChannel(
                CHANNEL_ID,
                applicationContext.getString(R.string.notif_sync_channel_name),
                NotificationManager.IMPORTANCE_LOW,
            ).apply {
                description = applicationContext.getString(R.string.notif_sync_channel_desc)
            }
            manager.createNotificationChannel(channel)
        }
    }

    private fun buildNotification(
        contentText: String,
        progress: Int,
        max: Int,
        indeterminate: Boolean,
    ) = NotificationCompat.Builder(applicationContext, CHANNEL_ID)
        .setSmallIcon(R.mipmap.ic_launcher)
        .setContentTitle(applicationContext.getString(R.string.notif_sync_title))
        .setContentText(contentText)
        .setOngoing(true)
        .setOnlyAlertOnce(true)
        .setProgress(max, progress, indeterminate)
        .build()

    private fun createForegroundInfo(
        contentText: String,
        progress: Int,
        max: Int,
        indeterminate: Boolean,
    ): ForegroundInfo {
        val notification = buildNotification(contentText, progress, max, indeterminate)
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            ForegroundInfo(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
            )
        } else {
            ForegroundInfo(NOTIFICATION_ID, notification)
        }
    }

    private fun updateNotification(
        notificationManager: NotificationManager,
        contentText: String,
        progress: Int,
        max: Int,
        indeterminate: Boolean,
    ) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(
                applicationContext,
                Manifest.permission.POST_NOTIFICATIONS,
            ) != PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        runCatching {
            notificationManager.notify(
                NOTIFICATION_ID,
                buildNotification(contentText, progress, max, indeterminate),
            )
        }
    }

    private fun recordStatus(prefs: android.content.SharedPreferences, status: String) {
        prefs.edit()
            .putLong("last_bg_sync_ms", System.currentTimeMillis())
            .putString("last_bg_sync_status", status)
            .apply()
    }

    companion object {
        private const val CHANNEL_ID = "droidshadow_sync"
        private const val NOTIFICATION_ID = 4107
        private const val NOTIF_THROTTLE_MS = 500L
    }
}
