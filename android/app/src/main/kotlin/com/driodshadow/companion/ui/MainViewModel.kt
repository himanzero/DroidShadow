package com.driodshadow.companion.ui

import android.Manifest
import android.app.Application
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Environment
import android.provider.CalendarContract
import android.provider.CallLog
import android.provider.ContactsContract
import android.provider.Telephony
import androidx.core.content.ContextCompat
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.driodshadow.companion.R
import com.driodshadow.companion.data.ContentExtractor
import com.driodshadow.companion.data.ContentRestorer
import com.driodshadow.companion.data.FileBackupScanner
import com.driodshadow.companion.data.ExcludesStore
import com.driodshadow.companion.data.FileBackupUploader
import com.driodshadow.companion.model.CalendarEventRecord
import com.driodshadow.companion.model.CallLogRecord
import com.driodshadow.companion.model.ContactRecord
import com.driodshadow.companion.model.DatasetKind
import com.driodshadow.companion.model.DatasetRestoreStats
import com.driodshadow.companion.model.DeviceProfile
import com.driodshadow.companion.model.HealthResp
import com.driodshadow.companion.model.PairExchangeReq
import com.driodshadow.companion.model.SmsRecord
import com.driodshadow.companion.model.SnapshotSummary
import com.driodshadow.companion.model.StartSessionReq
import com.driodshadow.companion.net.DriodShadowClient
import com.driodshadow.companion.net.MTLSStore
import com.driodshadow.companion.sms.DefaultSmsHelper
import com.driodshadow.companion.sync.SyncScheduler
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import java.nio.charset.StandardCharsets
import java.text.DateFormat
import java.util.Date

data class CategoryState(
    val kind: DatasetKind,
    val permission: String,
    val granted: Boolean = false,
    val enabled: Boolean = true,
    val count: Int = 0,
)

sealed interface ConnectionBanner {
    data object Idle : ConnectionBanner
    data class Unlocked(val version: String, val snapshots: Int) : ConnectionBanner
    data class Locked(val version: String) : ConnectionBanner
    data class Error(val message: String) : ConnectionBanner
}

sealed interface SyncResult {
    data object None : SyncResult
    data class Success(
        val snapshotId: String,
        val datasetsCount: Int,
        val filesUploaded: Int = 0,
        val filesUnchanged: Int = 0,
        val fileBackupIncluded: Boolean = false,
    ) : SyncResult
    data class Failure(val message: String) : SyncResult
}

data class MainUiState(
    val serverUrl: String = "http://127.0.0.1:8765",
    val token: String = "",
    val checkingHealth: Boolean = false,
    val connectionBanner: ConnectionBanner = ConnectionBanner.Idle,
    val categories: List<CategoryState> = emptyList(),
    val fileBackupEnabled: Boolean = false,
    val storagePermissionGranted: Boolean = false,
    val selectedBackupDirs: Set<String> = FileBackupScanner.DEFAULT_DIRECTORIES.toSet(),
    val excludePatterns: List<String> = ExcludesStore.DEFAULT_EXCLUDES,
    val syncing: Boolean = false,
    val progressText: String = "",
    val syncResult: SyncResult = SyncResult.None,
    val mtlsPaired: Boolean = false,
    val mtlsDeviceId: String = "",
    val mtlsCaFingerprint: String = "",
    val mtlsServerUrl: String = "",
    val pcAdbRunning: Boolean = false,
    val pcAdbStatusText: String = "",
    val pcAdbError: String = "",
    val pcAdbSuccessId: String = "",
    val pairingInProgress: Boolean = false,
    val pairingMessage: String = "",
    val pairingError: String = "",
    val bgSyncEnabled: Boolean = false,
    val bgIntervalHours: Long = 12L,
    val bgRequireCharging: Boolean = true,
    val lastBgSyncSummary: String = "",
    val vaultSnapshots: List<SnapshotSummary> = emptyList(),
    val selectedRestoreSnapshotId: String = "",
    val restoreKinds: Set<DatasetKind> = emptySet(),
    val loadingSnapshots: Boolean = false,
    val restoring: Boolean = false,
    val restoreProgressText: String = "",
    val restoreStats: List<DatasetRestoreStats> = emptyList(),
    val restoreError: String = "",
    val writeContactsGranted: Boolean = false,
    val writeCallLogGranted: Boolean = false,
    val writeCalendarGranted: Boolean = false,
    val isDefaultSmsApp: Boolean = false,
    val smsRestoreCompletedBanner: Boolean = false,
    val restoreFilterId: String = "",
    val restoreFilterSelectedCount: Int = 0,
    val appLocaleTag: String = "",
)

class MainViewModel(application: Application) : AndroidViewModel(application) {

    private val prefs = application.getSharedPreferences("driodshadow_prefs", Context.MODE_PRIVATE)
    private val mtlsStore = MTLSStore(application)
    private val json = Json {
        encodeDefaults = true
        ignoreUnknownKeys = true
    }

    private val _uiState = MutableStateFlow(buildInitialState())
    val uiState: StateFlow<MainUiState> = _uiState.asStateFlow()

    init {
        refreshPermissionsAndCounts()
        refreshWritePermissions()
    }

    private fun buildInitialState(): MainUiState {
        val ctx = getApplication<Application>()
        val mtls = mtlsStore.state()
        val savedUrl = prefs.getString("server_url", null)?.trim().orEmpty()
        val initialUrl = when {
            savedUrl.isNotEmpty() && !(savedUrl == "http://127.0.0.1:8765" && mtls.paired && mtls.serverUrl.isNotBlank()) -> savedUrl
            mtls.paired && mtls.serverUrl.isNotBlank() -> mtls.serverUrl
            else -> "http://127.0.0.1:8765"
        }
        return MainUiState(
            serverUrl = initialUrl,
            token = prefs.getString("token", "") ?: "",
            categories = listOf(
                CategoryState(
                    kind = DatasetKind.CONTACTS,
                    permission = Manifest.permission.READ_CONTACTS,
                    enabled = prefs.getBoolean("cat_enabled_contacts", true),
                ),
                CategoryState(
                    kind = DatasetKind.SMS,
                    permission = Manifest.permission.READ_SMS,
                    enabled = prefs.getBoolean("cat_enabled_sms", true),
                ),
                CategoryState(
                    kind = DatasetKind.CALL_LOGS,
                    permission = Manifest.permission.READ_CALL_LOG,
                    enabled = prefs.getBoolean("cat_enabled_call_logs", true),
                ),
                CategoryState(
                    kind = DatasetKind.CALENDAR,
                    permission = Manifest.permission.READ_CALENDAR,
                    enabled = prefs.getBoolean("cat_enabled_calendar", true),
                ),
            ),
            fileBackupEnabled = FileBackupUploader.isFileBackupEnabled(prefs),
            storagePermissionGranted = FileBackupUploader.hasStoragePermission(ctx),
            selectedBackupDirs = FileBackupUploader.getSelectedDirs(prefs),
            excludePatterns = ExcludesStore.load(ctx).excludes,
            mtlsPaired = mtls.paired,
            mtlsDeviceId = mtls.deviceId,
            mtlsCaFingerprint = mtls.caFingerprint,
            mtlsServerUrl = mtls.serverUrl,
            bgSyncEnabled = prefs.getBoolean("bg_sync_enabled", false),
            bgIntervalHours = prefs.getLong("bg_interval_hours", 12L),
            bgRequireCharging = prefs.getBoolean("bg_require_charging", true),
            lastBgSyncSummary = formatBgSummary(),
            appLocaleTag = prefs.getString("app_locale_tag", "").orEmpty(),
        )
    }

    private fun formatBgSummary(): String {
        val ts = prefs.getLong("last_bg_sync_ms", 0L)
        val status = prefs.getString("last_bg_sync_status", "").orEmpty()
        if (ts <= 0L || status.isBlank()) {
            return ""
        }
        val formattedTime = DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT)
            .format(Date(ts))
        return "$formattedTime ($status)"
    }

    fun updateServerUrl(url: String) {
        prefs.edit().putString("server_url", url).apply()
        _uiState.update { it.copy(serverUrl = url) }
    }

    fun updateToken(token: String) {
        prefs.edit().putString("token", token).apply()
        _uiState.update { it.copy(token = token) }
    }

    fun updateAppLocale(tag: String) {
        prefs.edit().putString("app_locale_tag", tag).commit()
        _uiState.update { it.copy(appLocaleTag = tag) }
    }

    fun pairWithUri(rawUri: String, onSuccessHaptic: () -> Unit = {}) {
        val ctx = getApplication<Application>()
        val trimmed = rawUri.trim()
        val parsed = runCatching { Uri.parse(trimmed) }.getOrNull()
        val serverUrl = parsed?.getQueryParameter("url").orEmpty().trim().trimEnd('/')
        val fp = parsed?.getQueryParameter("fp").orEmpty().trim().lowercase()
        val pairingToken = parsed?.getQueryParameter("token").orEmpty().trim()

        if (parsed == null || parsed.scheme != "driodshadow" || parsed.host != "pair" ||
            serverUrl.isEmpty() || fp.length != 64 || pairingToken.isEmpty()
        ) {
            _uiState.update {
                it.copy(
                    pairingError = ctx.getString(R.string.mtls_pair_invalid_uri),
                    pairingMessage = "",
                )
            }
            return
        }

        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(pairingInProgress = true, pairingError = "", pairingMessage = "")
            }
            try {
                val kp = MTLSStore.generateKeyPairAndSPKI()
                val profile = ContentExtractor.buildDeviceProfile()
                val devId = "${profile.manufacturer}-${profile.model}"
                    .lowercase()
                    .replace(Regex("[^a-z0-9._-]+"), "-")
                    .trim('-')
                    .ifEmpty { "android-companion" }

                val resp = DriodShadowClient.exchangePairing(
                    serverUrl = serverUrl,
                    caFingerprint = fp,
                    req = PairExchangeReq(
                        pairingToken = pairingToken,
                        deviceId = devId,
                        deviceName = profile.marketName.ifBlank { profile.model },
                        publicKeySpkiB64 = kp.publicKeySpkiB64,
                    ),
                )

                mtlsStore.savePairing(
                    privateKeyPkcs8 = kp.privateKeyPkcs8,
                    clientCertPem = resp.clientCertPem,
                    caCertPem = resp.caCertPem,
                    serverUrl = serverUrl,
                    caFingerprint = fp,
                    deviceId = resp.deviceId,
                    expiresAt = resp.expiresAt,
                )
                prefs.edit().putString("server_url", serverUrl).apply()

                _uiState.update {
                    it.copy(
                        serverUrl = serverUrl,
                        mtlsPaired = true,
                        mtlsDeviceId = resp.deviceId,
                        mtlsCaFingerprint = fp,
                        mtlsServerUrl = serverUrl,
                        pairingInProgress = false,
                        pairingMessage = ctx.getString(R.string.mtls_pair_success, resp.deviceId),
                        pairingError = "",
                    )
                }
                onSuccessHaptic()
                testConnection()
            } catch (e: Exception) {
                _uiState.update {
                    it.copy(
                        pairingInProgress = false,
                        pairingMessage = "",
                        pairingError = ctx.getString(
                            R.string.mtls_pair_failed,
                            e.message ?: e.javaClass.simpleName,
                        ),
                    )
                }
            }
        }
    }

    fun unpairMtls() {
        mtlsStore.clear()
        _uiState.update {
            it.copy(
                mtlsPaired = false,
                mtlsDeviceId = "",
                mtlsCaFingerprint = "",
                pairingMessage = "",
                pairingError = "",
            )
        }
    }

    fun updateBackgroundSync(enabled: Boolean, intervalHours: Long, requireCharging: Boolean) {
        val ctx = getApplication<Application>()
        val safeHours = intervalHours.coerceAtLeast(1L)
        prefs.edit()
            .putBoolean("bg_sync_enabled", enabled)
            .putLong("bg_interval_hours", safeHours)
            .putBoolean("bg_require_charging", requireCharging)
            .apply()
        SyncScheduler.applySchedule(ctx, enabled, safeHours, requireCharging)
        _uiState.update {
            it.copy(
                bgSyncEnabled = enabled,
                bgIntervalHours = safeHours,
                bgRequireCharging = requireCharging,
            )
        }
    }

    fun handleRemoteSyncIntent(serverPort: Int, token: String?, structuredOnly: Boolean = false) {
        if (serverPort in 1..65535) {
            updateServerUrl("http://127.0.0.1:$serverPort")
        }
        if (!token.isNullOrEmpty()) {
            updateToken(token)
        }
        val ctx = getApplication<Application>()
        val refreshed = _uiState.value.categories.map { cat ->
            val granted = ContextCompat.checkSelfPermission(ctx, cat.permission) == PackageManager.PERMISSION_GRANTED
            cat.copy(granted = granted)
        }
        val storageGranted = FileBackupUploader.hasStoragePermission(ctx)
        val latestExcludes = ExcludesStore.load(ctx).excludes
        _uiState.update {
            it.copy(
                categories = refreshed,
                storagePermissionGranted = storageGranted,
                excludePatterns = latestExcludes,
            )
        }
        refreshPermissionsAndCounts()

        val state = _uiState.value
        val hasCategories = state.categories.any { it.granted && it.enabled }
        val hasFiles = !structuredOnly && state.fileBackupEnabled && storageGranted
        if (!state.syncing && (hasCategories || hasFiles)) {
            syncSelected(structuredOnly = structuredOnly) {}
        }
    }

    fun addExcludePattern(raw: String) {
        val cleaned = ExcludesStore.sanitize(listOf(raw)).firstOrNull() ?: return
        val current = _uiState.value.excludePatterns
        if (cleaned in current) return
        val next = current + cleaned
        ExcludesStore.save(getApplication(), next, System.currentTimeMillis())
        _uiState.update { it.copy(excludePatterns = next) }
    }

    fun removeExcludePattern(pattern: String) {
        val next = _uiState.value.excludePatterns.filterNot { it == pattern }
        ExcludesStore.save(getApplication(), next, System.currentTimeMillis())
        _uiState.update { it.copy(excludePatterns = next) }
    }

    fun resetDefaultExcludes() {
        val next = ExcludesStore.DEFAULT_EXCLUDES
        ExcludesStore.save(getApplication(), next, System.currentTimeMillis())
        _uiState.update { it.copy(excludePatterns = next) }
    }

    fun clearAllExcludes() {
        ExcludesStore.save(getApplication(), emptyList(), System.currentTimeMillis())
        _uiState.update { it.copy(excludePatterns = emptyList()) }
    }

    fun triggerPcAdbBackup(onSuccessHaptic: () -> Unit = {}) {
        val state = _uiState.value
        if (state.pcAdbRunning) return
        val ctx = getApplication<Application>()
        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(
                    pcAdbRunning = true,
                    pcAdbStatusText = ctx.getString(R.string.pc_adb_starting),
                    pcAdbError = "",
                    pcAdbSuccessId = "",
                )
            }
            try {
                var status = DriodShadowClient.triggerPcAdbBackup(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    mtlsStore = mtlsStore,
                )
                while (status.state == "running") {
                    val text = when {
                        status.phase == "pull" && status.total > 0 ->
                            ctx.getString(R.string.pc_adb_progress_pull, status.current, status.total)
                        status.phase == "apps" ->
                            ctx.getString(R.string.pc_adb_progress_apps)
                        status.phase == "commit" ->
                            ctx.getString(R.string.pc_adb_progress_commit)
                        else ->
                            ctx.getString(R.string.pc_adb_progress_scan)
                    }
                    _uiState.update { it.copy(pcAdbStatusText = text) }
                    kotlinx.coroutines.delay(1200)
                    status = DriodShadowClient.fetchPcAdbBackupStatus(
                        baseUrl = state.serverUrl,
                        token = state.token,
                        mtlsStore = mtlsStore,
                    )
                }
                if (status.state == "succeeded") {
                    val snapId = status.snapshot?.id.orEmpty()
                    _uiState.update {
                        it.copy(
                            pcAdbRunning = false,
                            pcAdbStatusText = "",
                            pcAdbSuccessId = snapId,
                            pcAdbError = "",
                        )
                    }
                    onSuccessHaptic()
                } else {
                    _uiState.update {
                        it.copy(
                            pcAdbRunning = false,
                            pcAdbStatusText = "",
                            pcAdbError = status.error.ifBlank { status.state },
                        )
                    }
                }
            } catch (e: Exception) {
                _uiState.update {
                    it.copy(
                        pcAdbRunning = false,
                        pcAdbStatusText = "",
                        pcAdbError = e.message ?: e.javaClass.simpleName,
                    )
                }
            }
        }
    }

    fun toggleFileBackup(enabled: Boolean) {
        FileBackupUploader.setFileBackupEnabled(prefs, enabled)
        _uiState.update { it.copy(fileBackupEnabled = enabled) }
    }

    fun toggleBackupDir(dir: String) {
        _uiState.update { state ->
            val next = if (dir in state.selectedBackupDirs) {
                state.selectedBackupDirs - dir
            } else {
                state.selectedBackupDirs + dir
            }
            FileBackupUploader.setSelectedDirs(prefs, next)
            state.copy(selectedBackupDirs = next)
        }
    }

    fun toggleCategory(kind: DatasetKind, enabled: Boolean) {
        prefs.edit().putBoolean("cat_enabled_${kind.apiKind}", enabled).apply()
        _uiState.update { state ->
            state.copy(
                categories = state.categories.map { cat ->
                    if (cat.kind == kind) cat.copy(enabled = enabled) else cat
                },
            )
        }
    }

    fun missingPermissions(): Array<String> =
        _uiState.value.categories.filter { !it.granted }.map { it.permission }.toTypedArray()

    fun refreshPermissionsAndCounts() {
        val ctx = getApplication<Application>()
        viewModelScope.launch(Dispatchers.IO) {
            val resolver = ctx.contentResolver
            val updated = _uiState.value.categories.map { cat ->
                val granted = ContextCompat.checkSelfPermission(ctx, cat.permission) == PackageManager.PERMISSION_GRANTED
                val count = if (!granted) {
                    0
                } else {
                    when (cat.kind) {
                        DatasetKind.CONTACTS -> ContentExtractor.countRows(resolver, ContactsContract.Contacts.CONTENT_URI)
                        DatasetKind.SMS -> ContentExtractor.countRows(resolver, Telephony.Sms.CONTENT_URI)
                        DatasetKind.CALL_LOGS -> ContentExtractor.countRows(resolver, CallLog.Calls.CONTENT_URI)
                        DatasetKind.CALENDAR -> ContentExtractor.countRows(
                            resolver,
                            CalendarContract.Events.CONTENT_URI,
                            "${CalendarContract.Events.DELETED} = 0",
                        )
                    }
                }
                cat.copy(granted = granted, count = count)
            }
            val storageGranted = FileBackupUploader.hasStoragePermission(ctx)
            _uiState.update {
                it.copy(
                    categories = updated,
                    storagePermissionGranted = storageGranted,
                    lastBgSyncSummary = formatBgSummary(),
                )
            }
        }
    }

    fun testConnection() {
        val url = _uiState.value.serverUrl
        val token = _uiState.value.token
        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update { it.copy(checkingHealth = true) }
            val banner = try {
                val health: HealthResp = DriodShadowClient.checkHealth(url, token, mtlsStore)
                if (health.vaultState == "unlocked" || health.vaultState.isEmpty()) {
                    ConnectionBanner.Unlocked(health.version, health.snapshots)
                } else {
                    ConnectionBanner.Locked(health.version)
                }
            } catch (e: Exception) {
                ConnectionBanner.Error(e.message ?: e.javaClass.simpleName)
            }
            _uiState.update { it.copy(checkingHealth = false, connectionBanner = banner) }
        }
    }

    fun syncSelected(structuredOnly: Boolean = false, onSuccessHaptic: () -> Unit) {
        val ctx = getApplication<Application>()
        val state = _uiState.value
        val selected = state.categories.filter { it.granted && it.enabled }
        val storageGranted = FileBackupUploader.hasStoragePermission(ctx)
        val orderedDirs = FileBackupScanner.DEFAULT_DIRECTORIES.filter { it in state.selectedBackupDirs }
        val doFileBackup = !structuredOnly && state.fileBackupEnabled && storageGranted

        if (selected.isEmpty() && !doFileBackup) {
            _uiState.update {
                it.copy(
                    storagePermissionGranted = storageGranted,
                    syncResult = SyncResult.Failure(ctx.getString(R.string.sync_err_no_category)),
                )
            }
            return
        }

        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(
                    syncing = true,
                    storagePermissionGranted = storageGranted,
                    syncResult = SyncResult.None,
                    progressText = "",
                )
            }

            try {
                val profile = ContentExtractor.buildDeviceProfile()
                val devId = state.mtlsDeviceId.ifBlank {
                    "${profile.manufacturer}-${profile.model}".lowercase().replace(' ', '-')
                }
                val session = DriodShadowClient.startSession(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    req = StartSessionReq(
                        deviceId = devId,
                        deviceModel = profile.marketName,
                        androidVersion = profile.androidVersion,
                        lastSnapshotId = "latest",
                    ),
                    mtlsStore = mtlsStore,
                )

                val profileBytes = json.encodeToString(DeviceProfile.serializer(), profile)
                    .toByteArray(StandardCharsets.UTF_8)
                DriodShadowClient.uploadStructured(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    sessionId = session.sessionId,
                    kind = "device_info",
                    jsonPayload = profileBytes,
                    mtlsStore = mtlsStore,
                )

                val resolver = ctx.contentResolver
                var uploadedCount = 0

                for (cat in selected) {
                    val label = labelFor(ctx, cat.kind)
                    _uiState.update {
                        it.copy(progressText = ctx.getString(R.string.sync_progress_reading, label))
                    }

                    val (bytes, rowCount) = when (cat.kind) {
                        DatasetKind.CONTACTS -> {
                            val list = ContentExtractor.extractContacts(resolver)
                            json.encodeToString(ListSerializer(ContactRecord.serializer()), list)
                                .toByteArray(StandardCharsets.UTF_8) to list.size
                        }
                        DatasetKind.SMS -> {
                            val list = ContentExtractor.extractSms(resolver)
                            json.encodeToString(ListSerializer(SmsRecord.serializer()), list)
                                .toByteArray(StandardCharsets.UTF_8) to list.size
                        }
                        DatasetKind.CALL_LOGS -> {
                            val list = ContentExtractor.extractCallLogs(resolver)
                            json.encodeToString(ListSerializer(CallLogRecord.serializer()), list)
                                .toByteArray(StandardCharsets.UTF_8) to list.size
                        }
                        DatasetKind.CALENDAR -> {
                            val list = ContentExtractor.extractCalendar(resolver)
                            json.encodeToString(ListSerializer(CalendarEventRecord.serializer()), list)
                                .toByteArray(StandardCharsets.UTF_8) to list.size
                        }
                    }

                    _uiState.update {
                        it.copy(progressText = ctx.getString(R.string.sync_progress_uploading, label, rowCount))
                    }
                    DriodShadowClient.uploadStructured(
                        baseUrl = state.serverUrl,
                        token = state.token,
                        sessionId = session.sessionId,
                        kind = cat.kind.apiKind,
                        jsonPayload = bytes,
                        mtlsStore = mtlsStore,
                    )
                    uploadedCount++
                }

                var fileResult: FileBackupUploader.FileSyncResult? = null
                if (doFileBackup) {
                    _uiState.update {
                        it.copy(progressText = ctx.getString(R.string.sync_progress_scanning_files))
                    }
                    val excludes = ExcludesStore.load(ctx).excludes
                    fileResult = FileBackupUploader.syncFiles(
                        baseUrl = state.serverUrl,
                        token = state.token,
                        sessionId = session.sessionId,
                        mtlsStore = mtlsStore,
                        rootDir = Environment.getExternalStorageDirectory(),
                        selectedDirs = orderedDirs,
                        chunkerConfig = session.chunker,
                        excludes = excludes,
                    ) { progress ->
                        if (progress.filesTotal > 0) {
                            _uiState.update {
                                it.copy(
                                    progressText = ctx.getString(
                                        R.string.sync_progress_files,
                                        progress.filesDone,
                                        progress.filesTotal,
                                        progress.chunksUploaded,
                                    ),
                                )
                            }
                        }
                    }
                }

                _uiState.update {
                    it.copy(progressText = ctx.getString(R.string.sync_progress_committing))
                }
                val tags = buildList {
                    add("android-companion")
                    if (selected.isNotEmpty()) add("personal-data")
                    if (doFileBackup) add("files")
                }
                val snap = DriodShadowClient.commitSession(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    sessionId = session.sessionId,
                    tags = tags,
                    mtlsStore = mtlsStore,
                )

                _uiState.update {
                    it.copy(
                        syncing = false,
                        progressText = "",
                        syncResult = SyncResult.Success(
                            snapshotId = snap.id,
                            datasetsCount = uploadedCount,
                            filesUploaded = fileResult?.uploadedFiles ?: 0,
                            filesUnchanged = fileResult?.unchangedFiles ?: 0,
                            fileBackupIncluded = doFileBackup,
                        ),
                    )
                }
                refreshPermissionsAndCounts()
                onSuccessHaptic()
            } catch (e: Exception) {
                _uiState.update {
                    it.copy(
                        syncing = false,
                        progressText = "",
                        syncResult = SyncResult.Failure(
                            ctx.getString(R.string.sync_err_failed, e.message ?: e.javaClass.simpleName),
                        ),
                    )
                }
            }
        }
    }

    private fun labelFor(ctx: Context, kind: DatasetKind): String =
        when (kind) {
            DatasetKind.CONTACTS -> ctx.getString(R.string.cat_contacts)
            DatasetKind.SMS -> ctx.getString(R.string.cat_sms)
            DatasetKind.CALL_LOGS -> ctx.getString(R.string.cat_call_logs)
            DatasetKind.CALENDAR -> ctx.getString(R.string.cat_calendar)
        }

    fun refreshWritePermissions() {
        val ctx = getApplication<Application>()
        val writeContacts =
            ContextCompat.checkSelfPermission(ctx, Manifest.permission.WRITE_CONTACTS) ==
                PackageManager.PERMISSION_GRANTED
        val writeCallLog =
            ContextCompat.checkSelfPermission(ctx, Manifest.permission.WRITE_CALL_LOG) ==
                PackageManager.PERMISSION_GRANTED
        val writeCalendar =
            ContextCompat.checkSelfPermission(ctx, Manifest.permission.WRITE_CALENDAR) ==
                PackageManager.PERMISSION_GRANTED
        val defaultSms = DefaultSmsHelper.isDefaultSmsApp(ctx)

        _uiState.update {
            it.copy(
                writeContactsGranted = writeContacts,
                writeCallLogGranted = writeCallLog,
                writeCalendarGranted = writeCalendar,
                isDefaultSmsApp = defaultSms,
            )
        }
    }

    fun missingWritePermissions(): Array<String> {
        val state = _uiState.value
        val list = mutableListOf<String>()
        if (!state.writeContactsGranted) list.add(Manifest.permission.WRITE_CONTACTS)
        if (!state.writeCallLogGranted) list.add(Manifest.permission.WRITE_CALL_LOG)
        if (!state.writeCalendarGranted) list.add(Manifest.permission.WRITE_CALENDAR)
        return list.toTypedArray()
    }

    fun handleRemoteRestoreIntent(
        serverPort: Int,
        token: String?,
        snapshotId: String?,
        kindsCsv: String?,
        filterId: String? = null,
        selectedCount: Int = 0,
    ) {
        if (serverPort in 1..65535) {
            updateServerUrl("http://127.0.0.1:$serverPort")
        }
        if (!token.isNullOrEmpty()) {
            updateToken(token)
        }
        refreshWritePermissions()
        val parsedKinds = kindsCsv
            ?.split(',')
            ?.map { it.trim() }
            ?.mapNotNull { raw -> DatasetKind.entries.firstOrNull { it.apiKind == raw } }
            ?.toSet()
            ?.takeIf { it.isNotEmpty() }
        loadVaultSnapshots(
            preferredSnapshotId = snapshotId,
            preferredKinds = parsedKinds,
            filterId = filterId.orEmpty().trim(),
            filterSelectedCount = selectedCount,
        )
    }

    fun clearRestoreFilter() {
        _uiState.update {
            it.copy(restoreFilterId = "", restoreFilterSelectedCount = 0)
        }
    }

    fun loadVaultSnapshots(
        preferredSnapshotId: String? = null,
        preferredKinds: Set<DatasetKind>? = null,
        filterId: String = "",
        filterSelectedCount: Int = 0,
    ) {
        val ctx = getApplication<Application>()
        val state = _uiState.value
        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(
                    loadingSnapshots = true,
                    restoreError = "",
                    restoreStats = emptyList(),
                    smsRestoreCompletedBanner = false,
                    restoreFilterId = filterId,
                    restoreFilterSelectedCount = if (filterId.isNotBlank()) filterSelectedCount else 0,
                )
            }
            try {
                val all = DriodShadowClient.listSnapshots(state.serverUrl, state.token, mtlsStore)
                val personalKeys = DatasetKind.entries.map { it.apiKind }.toSet()
                val personalSnaps = all.filter { snap ->
                    snap.structured.keys.any { it in personalKeys }
                }

                val targetId = when {
                    !preferredSnapshotId.isNullOrBlank() && personalSnaps.any { it.id == preferredSnapshotId } ->
                        preferredSnapshotId
                    state.selectedRestoreSnapshotId.isNotBlank() &&
                        personalSnaps.any { it.id == state.selectedRestoreSnapshotId } ->
                        state.selectedRestoreSnapshotId
                    else -> personalSnaps.firstOrNull()?.id.orEmpty()
                }
                val chosen = personalSnaps.firstOrNull { it.id == targetId }
                val available = if (chosen == null) {
                    emptySet()
                } else {
                    DatasetKind.entries.filter { it.apiKind in chosen.structured.keys }.toSet()
                }
                val initialKinds = if (preferredKinds != null) {
                    val intersected = available.intersect(preferredKinds)
                    if (intersected.isNotEmpty()) intersected else available
                } else {
                    available
                }

                _uiState.update {
                    it.copy(
                        loadingSnapshots = false,
                        vaultSnapshots = personalSnaps,
                        selectedRestoreSnapshotId = targetId,
                        restoreKinds = initialKinds,
                    )
                }
            } catch (e: Exception) {
                _uiState.update {
                    it.copy(
                        loadingSnapshots = false,
                        restoreError = ctx.getString(
                            R.string.restore_err_failed,
                            e.message ?: e.javaClass.simpleName,
                        ),
                    )
                }
            }
        }
    }

    fun selectRestoreSnapshot(snapshotId: String) {
        val chosen = _uiState.value.vaultSnapshots.firstOrNull { it.id == snapshotId }
        val available = if (chosen == null) {
            emptySet()
        } else {
            DatasetKind.entries.filter { it.apiKind in chosen.structured.keys }.toSet()
        }
        _uiState.update {
            it.copy(
                selectedRestoreSnapshotId = snapshotId,
                restoreKinds = available,
                restoreStats = emptyList(),
                restoreError = "",
                smsRestoreCompletedBanner = false,
                restoreFilterId = "",
                restoreFilterSelectedCount = 0,
            )
        }
    }

    fun toggleRestoreKind(kind: DatasetKind) {
        _uiState.update { state ->
            val next = if (kind in state.restoreKinds) {
                state.restoreKinds - kind
            } else {
                state.restoreKinds + kind
            }
            state.copy(restoreKinds = next)
        }
    }

    fun restoreSelectedPersonalData(onSuccessHaptic: () -> Unit = {}) {
        val ctx = getApplication<Application>()
        refreshWritePermissions()
        val state = _uiState.value
        if (state.restoring) return

        val snap = state.vaultSnapshots.firstOrNull { it.id == state.selectedRestoreSnapshotId }
        val selectedKinds = DatasetKind.entries.filter {
            it in state.restoreKinds && snap?.structured?.containsKey(it.apiKind) == true
        }
        if (snap == null || selectedKinds.isEmpty()) {
            _uiState.update {
                it.copy(restoreError = ctx.getString(R.string.restore_err_no_selection))
            }
            return
        }

        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(
                    restoring = true,
                    restoreProgressText = "",
                    restoreStats = emptyList(),
                    restoreError = "",
                    smsRestoreCompletedBanner = false,
                )
            }

            try {
                val resolver = ctx.contentResolver
                val results = mutableListOf<DatasetRestoreStats>()
                var smsRestored = false

                for (kind in selectedKinds) {
                    val label = labelFor(ctx, kind)
                    _uiState.update {
                        it.copy(restoreProgressText = ctx.getString(R.string.restore_progress_item, label))
                    }

                    val rawJson = DriodShadowClient.fetchStructuredJson(
                        baseUrl = state.serverUrl,
                        token = state.token,
                        snapshotId = snap.id,
                        kind = kind.apiKind,
                        mtlsStore = mtlsStore,
                        filterId = state.restoreFilterId,
                    )

                    val stat = when (kind) {
                        DatasetKind.CONTACTS -> {
                            val records = json.decodeFromString(
                                ListSerializer(ContactRecord.serializer()),
                                rawJson,
                            )
                            ContentRestorer.restoreContacts(resolver, records)
                        }
                        DatasetKind.CALL_LOGS -> {
                            val records = json.decodeFromString(
                                ListSerializer(CallLogRecord.serializer()),
                                rawJson,
                            )
                            ContentRestorer.restoreCallLogs(resolver, records)
                        }
                        DatasetKind.CALENDAR -> {
                            val records = json.decodeFromString(
                                ListSerializer(CalendarEventRecord.serializer()),
                                rawJson,
                            )
                            ContentRestorer.restoreCalendar(resolver, records)
                        }
                        DatasetKind.SMS -> {
                            val records = json.decodeFromString(
                                ListSerializer(SmsRecord.serializer()),
                                rawJson,
                            )
                            val smsStat = ContentRestorer.restoreSms(ctx, resolver, records)
                            if (smsStat.restored > 0 && DefaultSmsHelper.isDefaultSmsApp(ctx)) {
                                smsRestored = true
                            }
                            smsStat
                        }
                    }
                    results.add(stat)
                }

                refreshWritePermissions()
                refreshPermissionsAndCounts()
                _uiState.update {
                    it.copy(
                        restoring = false,
                        restoreProgressText = "",
                        restoreStats = results,
                        smsRestoreCompletedBanner = smsRestored,
                    )
                }
                onSuccessHaptic()
            } catch (e: Exception) {
                _uiState.update {
                    it.copy(
                        restoring = false,
                        restoreProgressText = "",
                        restoreError = ctx.getString(
                            R.string.restore_err_failed,
                            e.message ?: e.javaClass.simpleName,
                        ),
                    )
                }
            }
        }
    }
}
