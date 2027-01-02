package com.droidshadow.companion.ui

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
import com.droidshadow.companion.R
import com.droidshadow.companion.data.AdbPrefsStore
import com.droidshadow.companion.data.ContentExtractor
import com.droidshadow.companion.data.ContentRestorer
import com.droidshadow.companion.data.FileBackupScanner
import com.droidshadow.companion.data.ExcludesStore
import com.droidshadow.companion.data.FileBackupUploader
import com.droidshadow.companion.model.CalendarEventRecord
import com.droidshadow.companion.model.CallLogRecord
import com.droidshadow.companion.model.ContactRecord
import com.droidshadow.companion.model.DatasetKind
import com.droidshadow.companion.model.DatasetRestoreStats
import com.droidshadow.companion.model.DeviceProfile
import com.droidshadow.companion.model.HealthResp
import com.droidshadow.companion.model.HybridAckReq
import com.droidshadow.companion.model.HybridCompleteReq
import com.droidshadow.companion.model.PairExchangeReq
import com.droidshadow.companion.model.SmsRecord
import com.droidshadow.companion.model.SnapshotSummary
import com.droidshadow.companion.model.StartSessionReq
import com.droidshadow.companion.net.AdbDeviceIdentityResult
import com.droidshadow.companion.net.DeviceIdentityStore
import com.droidshadow.companion.net.DroidShadowClient
import com.droidshadow.companion.net.HttpStatusException
import com.droidshadow.companion.net.LanDiscovery
import com.droidshadow.companion.net.MTLSStore
import com.droidshadow.companion.net.PendingHardwareIdentityConfirmation
import com.droidshadow.companion.net.TransportFailover
import com.droidshadow.companion.net.TransportRouter
import com.droidshadow.companion.sms.DefaultSmsHelper
import com.droidshadow.companion.sync.HybridSyncService
import com.droidshadow.companion.sync.SyncScheduler
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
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
    data class HybridHandedOff(
        val datasetsCount: Int,
        val filesUploaded: Int,
        val filesUnchanged: Int,
    ) : SyncResult
    data class Failure(val message: String) : SyncResult
}

sealed interface HybridEligibility {
    data object Eligible : HybridEligibility
    data class Decline(val reason: String) : HybridEligibility
}

internal object HybridEligibilityEvaluator {
    fun evaluate(
        busy: Boolean,
        mtlsPaired: Boolean,
        mtlsServerUrl: String,
        hardwareBound: Boolean,
        boundHardwareId: String,
        incomingHardwareId: String,
        storagePermissionGranted: Boolean,
    ): HybridEligibility {
        if (busy) return HybridEligibility.Decline("companion_busy")
        if (!mtlsPaired || !LanDiscovery.isLanHttpsUrl(mtlsServerUrl)) {
            return HybridEligibility.Decline("not_paired")
        }
        if (!hardwareBound || boundHardwareId.isBlank()) {
            return HybridEligibility.Decline("identity_unbound")
        }
        val expected = incomingHardwareId.trim()
        if (expected.isNotEmpty() && boundHardwareId.trim() != expected) {
            return HybridEligibility.Decline("identity_mismatch")
        }
        if (!storagePermissionGranted) {
            return HybridEligibility.Decline("missing_storage_permission")
        }
        return HybridEligibility.Eligible
    }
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
    val captureHomescreen: Boolean = false,
    val syncing: Boolean = false,
    val progressText: String = "",
    val syncResult: SyncResult = SyncResult.None,
    val mtlsPaired: Boolean = false,
    val mtlsDeviceId: String = "",
    val mtlsCaFingerprint: String = "",
    val mtlsServerUrl: String = "",
    val effectiveDeviceId: String = "",
    val hardwareDeviceBound: Boolean = false,
    val hardwareDeviceModel: String = "",
    val hardwareSyncedAt: Long = 0L,
    val identitySyncing: Boolean = false,
    val identitySyncMessage: String = "",
    val identitySyncError: String = "",
    val pendingHardwareConfirmation: PendingHardwareIdentityConfirmation? = null,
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

    private val prefs = application.getSharedPreferences("droidshadow_prefs", Context.MODE_PRIVATE)
    private val mtlsStore = MTLSStore(application)
    private val deviceIdentityStore = DeviceIdentityStore(application)
    private val json = Json {
        encodeDefaults = true
        ignoreUnknownKeys = true
    }

    private val _uiState = MutableStateFlow(buildInitialState())
    val uiState: StateFlow<MainUiState> = _uiState.asStateFlow()

    @Volatile
    private var restoreOverrideBaseUrl: String? = null

    @Volatile
    private var restoreOverrideToken: String? = null

    @Volatile
    private var restorePreferLan: Boolean = false

    private var pcAdbPollJob: Job? = null

    init {
        refreshPermissionsAndCounts()
        refreshWritePermissions()
        refreshBoundLanUrlIfNeeded()
        viewModelScope.launch {
            AdbPrefsStore.updates.collect { updated ->
                if (updated != null) {
                    _uiState.update { it.copy(captureHomescreen = updated.capture_homescreen) }
                }
            }
        }
    }

    private fun buildInitialState(): MainUiState {
        val ctx = getApplication<Application>()
        val mtls = mtlsStore.state()
        val profile = ContentExtractor.buildDeviceProfile()
        val identity = deviceIdentityStore.state()
        val effectiveDevId = deviceIdentityStore.resolveEffectiveDeviceId(
            manufacturer = profile.manufacturer,
            model = profile.model,
        )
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
            captureHomescreen = AdbPrefsStore.load(ctx).capture_homescreen,
            mtlsPaired = mtls.paired,
            mtlsDeviceId = mtls.deviceId,
            mtlsCaFingerprint = mtls.caFingerprint,
            mtlsServerUrl = mtls.serverUrl,
            effectiveDeviceId = effectiveDevId,
            hardwareDeviceBound = identity.isHardwareBound,
            hardwareDeviceModel = identity.hardwareDeviceModel,
            hardwareSyncedAt = identity.hardwareSyncedAt,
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
        restoreOverrideBaseUrl = null
        restoreOverrideToken = null
        restorePreferLan = false
        prefs.edit().putString("server_url", url).apply()
        _uiState.update { it.copy(serverUrl = url) }
    }

    fun refreshBoundLanUrlIfNeeded() {
        val currentUrl = _uiState.value.serverUrl
        val mtls = mtlsStore.state()
        if (!mtls.paired || mtls.caFingerprint.isBlank() || !LanDiscovery.isLanHttpsUrl(currentUrl)) {
            return
        }
        val ctx = getApplication<Application>()
        viewModelScope.launch(Dispatchers.IO) {
            val discovered = LanDiscovery.discoverBoundServer(ctx, mtls.caFingerprint)
            if (discovered != null && discovered != _uiState.value.serverUrl) {
                applyDiscoveredLanUrl(discovered)
            }
        }
    }

    private fun applyDiscoveredLanUrl(discoveredUrl: String) {
        val clean = discoveredUrl.trim().trimEnd('/')
        if (clean.isEmpty()) return
        prefs.edit().putString("server_url", clean).apply()
        mtlsStore.updateServerUrl(clean)
        _uiState.update { it.copy(serverUrl = clean, mtlsServerUrl = clean) }
    }

    private suspend fun <T> withLanAutoRediscovery(
        baseUrl: String,
        block: suspend (String) -> T,
    ): T {
        return try {
            block(baseUrl)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            val mtls = mtlsStore.state()
            val canRediscover = mtls.paired &&
                mtls.caFingerprint.isNotBlank() &&
                LanDiscovery.isLanHttpsUrl(baseUrl) &&
                LanDiscovery.isConnectionFailure(e)
            if (!canRediscover) {
                throw e
            }
            val discovered = LanDiscovery.discoverBoundServer(getApplication(), mtls.caFingerprint)
            if (discovered == null || discovered == baseUrl) {
                throw e
            }
            applyDiscoveredLanUrl(discovered)
            block(discovered)
        }
    }

    private fun createTransportRouter(
        overrideBaseUrl: String?,
        preferLan: Boolean,
        onRetry: ((attempt: Int, maxAttempts: Int) -> Unit)? = null,
    ): TransportRouter {
        val mtls = mtlsStore.state()
        val pairedLanUrl = if (mtls.paired && LanDiscovery.isLanHttpsUrl(mtls.serverUrl)) {
            mtls.serverUrl
        } else {
            null
        }
        val candidates = TransportFailover.buildCandidateUrls(
            loopbackUrl = overrideBaseUrl,
            pairedLanUrl = pairedLanUrl,
            fallbackUrl = _uiState.value.serverUrl,
            preferLan = preferLan,
        )
        return TransportRouter(
            initialCandidates = candidates,
            onRetry = onRetry,
            rediscoverUrl = { currentUrl ->
                val curMtls = mtlsStore.state()
                if (!curMtls.paired || curMtls.caFingerprint.isBlank() || !LanDiscovery.isLanHttpsUrl(currentUrl)) {
                    null
                } else {
                    val discovered = LanDiscovery.discoverBoundServer(getApplication(), curMtls.caFingerprint)
                    if (discovered != null && discovered != currentUrl) {
                        applyDiscoveredLanUrl(discovered)
                    }
                    discovered
                }
            },
        )
    }

    fun updateToken(token: String) {
        restoreOverrideBaseUrl = null
        restoreOverrideToken = null
        restorePreferLan = false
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

        if (parsed == null || parsed.scheme != "droidshadow" || parsed.host != "pair" ||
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
                val devId = deviceIdentityStore.resolveEffectiveDeviceId(
                    manufacturer = profile.manufacturer,
                    model = profile.model,
                )

                val resp = DroidShadowClient.exchangePairing(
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
                restoreOverrideBaseUrl = null
                restoreOverrideToken = null
                restorePreferLan = false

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
        restoreOverrideBaseUrl = null
        restoreOverrideToken = null
        restorePreferLan = false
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

    fun onCandidateHardwareIdentity(hardwareDeviceId: String, deviceModel: String) {
        val currentBoundId = deviceIdentityStore.state().hardwareDeviceId
        val pending = DeviceIdentityStore.evaluateCandidate(
            currentHardwareId = currentBoundId,
            incomingDeviceId = hardwareDeviceId,
            incomingDeviceModel = deviceModel,
        ) ?: return
        _uiState.update { it.copy(pendingHardwareConfirmation = pending) }
    }

    fun confirmHardwareIdentityBinding(onSuccessHaptic: () -> Unit = {}) {
        val pending = _uiState.value.pendingHardwareConfirmation ?: return
        val ctx = getApplication<Application>()
        if (deviceIdentityStore.bindHardwareId(pending.incomingDeviceId, pending.incomingDeviceModel)) {
            val profile = ContentExtractor.buildDeviceProfile()
            val identity = deviceIdentityStore.state()
            val effectiveDevId = deviceIdentityStore.resolveEffectiveDeviceId(
                manufacturer = profile.manufacturer,
                model = profile.model,
            )
            _uiState.update {
                it.copy(
                    effectiveDeviceId = effectiveDevId,
                    hardwareDeviceBound = identity.isHardwareBound,
                    hardwareDeviceModel = identity.hardwareDeviceModel,
                    hardwareSyncedAt = identity.hardwareSyncedAt,
                    pendingHardwareConfirmation = null,
                    identitySyncMessage = ctx.getString(R.string.identity_sync_bound_success, effectiveDevId),
                    identitySyncError = "",
                )
            }
            onSuccessHaptic()
        } else {
            _uiState.update { it.copy(pendingHardwareConfirmation = null) }
        }
    }

    fun dismissHardwareIdentityConfirmation() {
        _uiState.update { it.copy(pendingHardwareConfirmation = null) }
    }

    fun syncHardwareIdentityFromPc() {
        val state = _uiState.value
        if (state.identitySyncing) return
        val ctx = getApplication<Application>()
        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(
                    identitySyncing = true,
                    identitySyncMessage = "",
                    identitySyncError = "",
                )
            }
            try {
                when (val result = DroidShadowClient.fetchAdbDeviceIdentity(state.serverUrl, state.token, mtlsStore)) {
                    is AdbDeviceIdentityResult.Success -> {
                        val currentBoundId = deviceIdentityStore.state().hardwareDeviceId
                        val pending = DeviceIdentityStore.evaluateCandidate(
                            currentHardwareId = currentBoundId,
                            incomingDeviceId = result.hardwareDeviceId,
                            incomingDeviceModel = result.deviceModel,
                        )
                        if (pending == null) {
                            _uiState.update {
                                it.copy(
                                    identitySyncing = false,
                                    identitySyncMessage = ctx.getString(
                                        R.string.identity_sync_already_bound,
                                        result.hardwareDeviceId,
                                    ),
                                    identitySyncError = "",
                                )
                            }
                        } else {
                            _uiState.update {
                                it.copy(
                                    identitySyncing = false,
                                    pendingHardwareConfirmation = pending,
                                )
                            }
                        }
                    }
                    AdbDeviceIdentityResult.NoDevice -> {
                        _uiState.update {
                            it.copy(
                                identitySyncing = false,
                                identitySyncError = ctx.getString(R.string.identity_sync_err_no_device),
                            )
                        }
                    }
                    AdbDeviceIdentityResult.MultipleDevices -> {
                        _uiState.update {
                            it.copy(
                                identitySyncing = false,
                                identitySyncError = ctx.getString(R.string.identity_sync_err_multiple_devices),
                            )
                        }
                    }
                    is AdbDeviceIdentityResult.Error -> {
                        _uiState.update {
                            it.copy(
                                identitySyncing = false,
                                identitySyncError = ctx.getString(R.string.identity_sync_err_failed, result.message),
                            )
                        }
                    }
                }
            } catch (e: Exception) {
                _uiState.update {
                    it.copy(
                        identitySyncing = false,
                        identitySyncError = ctx.getString(
                            R.string.identity_sync_err_failed,
                            e.message ?: e.javaClass.simpleName,
                        ),
                    )
                }
            }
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

    private fun createMtlsOnlyTransportRouter(
        onRetry: ((attempt: Int, maxAttempts: Int) -> Unit)? = null,
        backoffDelaysMs: List<Long> = TransportRouter.DEFAULT_BACKOFF_DELAYS_MS,
    ): TransportRouter? {
        val mtls = mtlsStore.state()
        if (!mtls.paired || !LanDiscovery.isLanHttpsUrl(mtls.serverUrl)) {
            return null
        }
        return TransportRouter(
            initialCandidates = listOf(mtls.serverUrl),
            backoffDelaysMs = backoffDelaysMs,
            onRetry = onRetry,
            rediscoverUrl = { currentUrl ->
                val curMtls = mtlsStore.state()
                if (!curMtls.paired || curMtls.caFingerprint.isBlank() || !LanDiscovery.isLanHttpsUrl(currentUrl)) {
                    null
                } else {
                    val discovered = LanDiscovery.discoverBoundServer(getApplication(), curMtls.caFingerprint)
                    if (discovered != null && discovered != currentUrl) {
                        applyDiscoveredLanUrl(discovered)
                    }
                    discovered
                }
            },
        )
    }

    fun handleHybridSyncIntent(
        hybridSessionId: String,
        incomingHardwareDeviceId: String,
        onSuccessHaptic: () -> Unit = {},
    ) {
        val cleanSessionId = hybridSessionId.trim()
        if (!DroidShadowClient.isValidHybridSessionId(cleanSessionId)) return

        val ctx = getApplication<Application>()
        val refreshed = _uiState.value.categories.map { cat ->
            val granted = ContextCompat.checkSelfPermission(ctx, cat.permission) == PackageManager.PERMISSION_GRANTED
            cat.copy(granted = granted)
        }
        val storageGranted = FileBackupUploader.hasStoragePermission(ctx)
        _uiState.update {
            it.copy(
                categories = refreshed,
                storagePermissionGranted = storageGranted,
            )
        }

        val state = _uiState.value
        val mtls = mtlsStore.state()
        val identity = deviceIdentityStore.state()
        val eligibility = HybridEligibilityEvaluator.evaluate(
            busy = state.syncing || state.restoring,
            mtlsPaired = mtls.paired,
            mtlsServerUrl = mtls.serverUrl,
            hardwareBound = identity.isHardwareBound,
            boundHardwareId = identity.hardwareDeviceId,
            incomingHardwareId = incomingHardwareDeviceId,
            storagePermissionGranted = storageGranted,
        )

        if (eligibility is HybridEligibility.Decline) {
            val declineRouter = createMtlsOnlyTransportRouter(backoffDelaysMs = emptyList())
            if (declineRouter != null) {
                viewModelScope.launch(Dispatchers.IO) {
                    runCatching {
                        declineRouter.execute { targetUrl ->
                            DroidShadowClient.hybridDecline(
                                baseUrl = targetUrl,
                                sessionId = cleanSessionId,
                                reason = eligibility.reason,
                                mtlsStore = mtlsStore,
                            )
                        }
                    }
                }
            }
            return
        }

        val router = createMtlsOnlyTransportRouter(
            onRetry = { attempt, maxAttempts ->
                _uiState.update {
                    it.copy(
                        progressText = ctx.getString(
                            R.string.sync_progress_reconnecting,
                            attempt,
                            maxAttempts,
                        ),
                    )
                }
            },
        ) ?: return

        val boundHwId = identity.hardwareDeviceId.trim()
        val selected = refreshed.filter { it.granted && it.enabled }

        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(
                    syncing = true,
                    syncResult = SyncResult.None,
                    progressText = ctx.getString(R.string.sync_progress_hybrid_mtls),
                )
            }
            HybridSyncService.startGuard(ctx)
            try {
                val ack = router.execute { targetUrl ->
                    DroidShadowClient.hybridAck(
                        baseUrl = targetUrl,
                        sessionId = cleanSessionId,
                        req = HybridAckReq(
                            deviceId = boundHwId,
                            capabilities = listOf("files_non_sandbox", "personal_data"),
                        ),
                        mtlsStore = mtlsStore,
                    )
                }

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
                    router.execute { targetUrl ->
                        DroidShadowClient.uploadStructured(
                            baseUrl = targetUrl,
                            token = "",
                            sessionId = ack.sessionId,
                            kind = cat.kind.apiKind,
                            jsonPayload = bytes,
                            mtlsStore = mtlsStore,
                        )
                    }
                    uploadedCount++
                }

                _uiState.update {
                    it.copy(progressText = ctx.getString(R.string.sync_progress_scanning_files))
                }
                val fileResult = FileBackupUploader.syncFilesWithRouter(
                    router = router,
                    token = "",
                    sessionId = ack.sessionId,
                    mtlsStore = mtlsStore,
                    rootDir = Environment.getExternalStorageDirectory(),
                    selectedDirs = emptyList(),
                    chunkerConfig = ack.chunker,
                    excludes = ack.excludes,
                    skipReadErrors = true,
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

                router.execute { targetUrl ->
                    DroidShadowClient.hybridComplete(
                        baseUrl = targetUrl,
                        sessionId = ack.sessionId,
                        req = HybridCompleteReq(
                            warnings = fileResult.warnings,
                            skippedFiles = fileResult.skippedFiles,
                        ),
                        mtlsStore = mtlsStore,
                    )
                }

                _uiState.update {
                    it.copy(
                        syncing = false,
                        progressText = "",
                        syncResult = SyncResult.HybridHandedOff(
                            datasetsCount = uploadedCount,
                            filesUploaded = fileResult.uploadedFiles,
                            filesUnchanged = fileResult.unchangedFiles,
                        ),
                    )
                }
                refreshPermissionsAndCounts()
                onSuccessHaptic()
            } catch (e: HttpStatusException) {
                if (e.isSessionCanceled()) {
                    _uiState.update {
                        it.copy(
                            syncing = false,
                            progressText = "",
                            syncResult = SyncResult.Failure(ctx.getString(R.string.sync_hybrid_canceled)),
                        )
                    }
                } else {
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
            } finally {
                HybridSyncService.stopGuard(ctx)
            }
        }
    }

    fun handleRemoteSyncIntent(
        serverPort: Int,
        token: String?,
        structuredOnly: Boolean = false,
        preferLan: Boolean = false,
    ) {
        val overrideUrl = if (serverPort in 1..65535) "http://127.0.0.1:$serverPort" else null
        val overrideToken = token?.takeIf { it.isNotEmpty() }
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
            syncSelected(
                structuredOnly = structuredOnly,
                overrideBaseUrl = overrideUrl,
                overrideToken = overrideToken,
                preferLan = preferLan,
            ) {}
        }
    }

    fun syncExcludesWithServer() {
        val state = _uiState.value
        viewModelScope.launch(Dispatchers.IO) {
            performExcludesSync(state.serverUrl, state.token)
        }
    }

    private fun performExcludesSync(baseUrl: String, token: String): List<String> {
        val ctx = getApplication<Application>()
        val local = ExcludesStore.load(ctx)
        val localExists = ExcludesStore.configFile(ctx)?.isFile == true
        val remote = runCatching {
            DroidShadowClient.fetchAdbExcludes(baseUrl, token, mtlsStore)
        }.getOrNull() ?: return local.excludes

        if (local.updated_at > 0L && (!remote.exists || local.updated_at > remote.updatedAt)) {
            val cleanedLocal = ExcludesStore.sanitize(local.excludes)
            runCatching {
                DroidShadowClient.pushAdbExcludes(
                    baseUrl = baseUrl,
                    token = token,
                    excludes = cleanedLocal,
                    updatedAt = local.updated_at,
                    mtlsStore = mtlsStore,
                )
            }
            _uiState.update { it.copy(excludePatterns = cleanedLocal) }
            return cleanedLocal
        }

        if (remote.exists && (remote.updatedAt > local.updated_at || !localExists)) {
            val cleanedRemote = ExcludesStore.sanitize(remote.excludes)
            ExcludesStore.save(ctx, cleanedRemote, remote.updatedAt)
            _uiState.update { it.copy(excludePatterns = cleanedRemote) }
            return cleanedRemote
        }

        _uiState.update { it.copy(excludePatterns = local.excludes) }
        return local.excludes
    }

    private fun persistAndPushExcludes(next: List<String>) {
        val ctx = getApplication<Application>()
        val updatedAt = System.currentTimeMillis()
        ExcludesStore.save(ctx, next, updatedAt)
        _uiState.update { it.copy(excludePatterns = next) }
        val state = _uiState.value
        viewModelScope.launch(Dispatchers.IO) {
            runCatching {
                DroidShadowClient.pushAdbExcludes(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    excludes = next,
                    updatedAt = updatedAt,
                    mtlsStore = mtlsStore,
                )
            }
        }
    }

    fun addExcludePattern(raw: String) {
        val cleaned = ExcludesStore.sanitize(listOf(raw)).firstOrNull() ?: return
        val current = _uiState.value.excludePatterns
        if (cleaned in current) return
        persistAndPushExcludes(current + cleaned)
    }

    fun removeExcludePattern(pattern: String) {
        val next = _uiState.value.excludePatterns.filterNot { it == pattern }
        persistAndPushExcludes(next)
    }

    fun resetDefaultExcludes() {
        persistAndPushExcludes(ExcludesStore.DEFAULT_EXCLUDES)
    }

    fun clearAllExcludes() {
        persistAndPushExcludes(emptyList())
    }

    fun syncAdbPrefsWithServer() {
        val state = _uiState.value
        viewModelScope.launch(Dispatchers.IO) {
            runCatching {
                withLanAutoRediscovery(state.serverUrl) { targetUrl ->
                    performAdbPrefsSync(targetUrl, state.token)
                }
            }
        }
    }

    private fun performAdbPrefsSync(baseUrl: String, token: String): Boolean {
        val ctx = getApplication<Application>()
        val local = AdbPrefsStore.load(ctx)
        val localExists = AdbPrefsStore.configFile(ctx)?.isFile == true
        val remote = runCatching {
            DroidShadowClient.fetchAdbPrefs(baseUrl, token, mtlsStore)
        }.getOrNull() ?: return local.capture_homescreen

        if (local.updated_at > 0L && (!remote.exists || local.updated_at > remote.updatedAt)) {
            runCatching {
                DroidShadowClient.pushAdbPrefs(
                    baseUrl = baseUrl,
                    token = token,
                    captureHomescreen = local.capture_homescreen,
                    updatedAt = local.updated_at,
                    mtlsStore = mtlsStore,
                )
            }
            _uiState.update { it.copy(captureHomescreen = local.capture_homescreen) }
            return local.capture_homescreen
        }

        if (remote.exists && (remote.updatedAt > local.updated_at || !localExists)) {
            AdbPrefsStore.save(ctx, remote.captureHomescreen, remote.updatedAt)
            _uiState.update { it.copy(captureHomescreen = remote.captureHomescreen) }
            return remote.captureHomescreen
        }

        _uiState.update { it.copy(captureHomescreen = local.capture_homescreen) }
        return local.capture_homescreen
    }

    fun setCaptureHomescreen(enabled: Boolean) {
        val ctx = getApplication<Application>()
        val updatedAt = System.currentTimeMillis()
        AdbPrefsStore.save(ctx, enabled, updatedAt)
        _uiState.update { it.copy(captureHomescreen = enabled) }
        val state = _uiState.value
        viewModelScope.launch(Dispatchers.IO) {
            runCatching {
                withLanAutoRediscovery(state.serverUrl) { targetUrl ->
                    DroidShadowClient.pushAdbPrefs(
                        baseUrl = targetUrl,
                        token = state.token,
                        captureHomescreen = enabled,
                        updatedAt = updatedAt,
                        mtlsStore = mtlsStore,
                    )
                }
            }
        }
    }

    fun triggerPcAdbBackup(onSuccessHaptic: () -> Unit = {}) {
        val state = _uiState.value
        if (state.pcAdbRunning) return
        val ctx = getApplication<Application>()
        pcAdbPollJob?.cancel()
        pcAdbPollJob = viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(
                    pcAdbRunning = true,
                    pcAdbStatusText = ctx.getString(R.string.pc_adb_starting),
                    pcAdbError = "",
                    pcAdbSuccessId = "",
                )
            }
            try {
                val profile = ContentExtractor.buildDeviceProfile()
                val devId = deviceIdentityStore.resolveEffectiveDeviceId(
                    manufacturer = profile.manufacturer,
                    model = profile.model,
                )
                var status = withLanAutoRediscovery(state.serverUrl) { targetUrl ->
                    val excludes = performExcludesSync(targetUrl, state.token)
                    val captureHomescreen = performAdbPrefsSync(targetUrl, state.token)
                    DroidShadowClient.triggerPcAdbBackup(
                        baseUrl = targetUrl,
                        token = state.token,
                        deviceId = devId,
                        mtlsStore = mtlsStore,
                        excludes = excludes,
                        captureHomescreen = captureHomescreen,
                    )
                }
                var consecutiveErrors = 0
                while (status.state == "running") {
                    if (consecutiveErrors == 0) {
                        val text = formatPcAdbProgress(ctx, status)
                        _uiState.update { it.copy(pcAdbStatusText = text) }
                        delay(PC_ADB_POLL_INTERVAL_MS)
                    }
                    try {
                        status = withLanAutoRediscovery(_uiState.value.serverUrl) { targetUrl ->
                            DroidShadowClient.fetchPcAdbBackupStatus(
                                baseUrl = targetUrl,
                                token = state.token,
                                mtlsStore = mtlsStore,
                            )
                        }
                        consecutiveErrors = 0
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        consecutiveErrors++
                        if (consecutiveErrors > PC_ADB_MAX_POLL_FAILURES) {
                            throw e
                        }
                        _uiState.update {
                            it.copy(
                                pcAdbStatusText = ctx.getString(
                                    R.string.pc_adb_reconnecting,
                                    consecutiveErrors,
                                    PC_ADB_MAX_POLL_FAILURES,
                                ),
                            )
                        }
                        val backoffMs = minOf(5000L, 1000L + consecutiveErrors * 1000L)
                        delay(backoffMs)
                    }
                }
                applyPcAdbTerminalStatus(status, onSuccessHaptic)
            } catch (e: CancellationException) {
                throw e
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

    fun refreshPcAdbStatusIfRunning(onSuccessHaptic: () -> Unit = {}) {
        val state = _uiState.value
        if (!state.pcAdbRunning) return
        val ctx = getApplication<Application>()
        viewModelScope.launch(Dispatchers.IO) {
            try {
                val status = DroidShadowClient.fetchPcAdbBackupStatus(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    mtlsStore = mtlsStore,
                )
                if (status.state == "running") {
                    _uiState.update { it.copy(pcAdbStatusText = formatPcAdbProgress(ctx, status)) }
                } else {
                    pcAdbPollJob?.cancel()
                    applyPcAdbTerminalStatus(status, onSuccessHaptic)
                }
            } catch (_: Exception) {
                // Active poll loop handles transient errors and backoff.
            }
        }
    }

    private fun formatPcAdbProgress(ctx: Context, status: com.droidshadow.companion.model.PcAdbBackupStatusResp): String =
        when {
            status.phase == "homescreen" ->
                ctx.getString(R.string.pc_adb_progress_homescreen, maxOf(1, status.current))
            status.phase == "pull" && status.total > 0 ->
                ctx.getString(R.string.pc_adb_progress_pull, status.current, status.total)
            status.phase == "apps" ->
                ctx.getString(R.string.pc_adb_progress_apps)
            status.phase == "commit" ->
                ctx.getString(R.string.pc_adb_progress_commit)
            else ->
                ctx.getString(R.string.pc_adb_progress_scan)
        }

    private fun applyPcAdbTerminalStatus(
        status: com.droidshadow.companion.model.PcAdbBackupStatusResp,
        onSuccessHaptic: () -> Unit,
    ) {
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
                val health: HealthResp = withLanAutoRediscovery(url) { targetUrl ->
                    DroidShadowClient.checkHealth(targetUrl, token, mtlsStore)
                }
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

    fun syncSelected(
        structuredOnly: Boolean = false,
        overrideBaseUrl: String? = null,
        overrideToken: String? = null,
        preferLan: Boolean = false,
        onSuccessHaptic: () -> Unit,
    ) {
        val ctx = getApplication<Application>()
        val state = _uiState.value
        val effectiveToken = overrideToken ?: state.token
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
                val router = createTransportRouter(
                    overrideBaseUrl = overrideBaseUrl,
                    preferLan = preferLan,
                    onRetry = { attempt, maxAttempts ->
                        _uiState.update {
                            it.copy(
                                progressText = ctx.getString(
                                    R.string.sync_progress_reconnecting,
                                    attempt,
                                    maxAttempts,
                                ),
                            )
                        }
                    },
                )
                val profile = ContentExtractor.buildDeviceProfile()
                val devId = deviceIdentityStore.resolveEffectiveDeviceId(
                    manufacturer = profile.manufacturer,
                    model = profile.model,
                )
                val session = router.execute { targetUrl ->
                    DroidShadowClient.startSession(
                        baseUrl = targetUrl,
                        token = effectiveToken,
                        req = StartSessionReq(
                            deviceId = devId,
                            deviceModel = profile.marketName,
                            androidVersion = profile.androidVersion,
                            lastSnapshotId = "latest",
                        ),
                        mtlsStore = mtlsStore,
                    )
                }

                val profileBytes = json.encodeToString(DeviceProfile.serializer(), profile)
                    .toByteArray(StandardCharsets.UTF_8)
                router.execute { targetUrl ->
                    DroidShadowClient.uploadStructured(
                        baseUrl = targetUrl,
                        token = effectiveToken,
                        sessionId = session.sessionId,
                        kind = "device_info",
                        jsonPayload = profileBytes,
                        mtlsStore = mtlsStore,
                    )
                }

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
                    router.execute { targetUrl ->
                        DroidShadowClient.uploadStructured(
                            baseUrl = targetUrl,
                            token = effectiveToken,
                            sessionId = session.sessionId,
                            kind = cat.kind.apiKind,
                            jsonPayload = bytes,
                            mtlsStore = mtlsStore,
                        )
                    }
                    uploadedCount++
                }

                var fileResult: FileBackupUploader.FileSyncResult? = null
                if (doFileBackup) {
                    _uiState.update {
                        it.copy(progressText = ctx.getString(R.string.sync_progress_scanning_files))
                    }
                    val excludes = performExcludesSync(router.currentUrl, effectiveToken)
                    fileResult = FileBackupUploader.syncFiles(
                        baseUrl = router.currentUrl,
                        token = effectiveToken,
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
                val snap = TransportFailover.commitWithConflictRecovery(
                    router = router,
                    expectedDeviceId = devId,
                    baselineId = session.baselineId,
                    commitCall = { targetUrl ->
                        DroidShadowClient.commitSession(
                            baseUrl = targetUrl,
                            token = effectiveToken,
                            sessionId = session.sessionId,
                            tags = tags,
                            mtlsStore = mtlsStore,
                        )
                    },
                    listSnapshotsCall = { targetUrl ->
                        DroidShadowClient.listSnapshots(
                            baseUrl = targetUrl,
                            token = effectiveToken,
                            mtlsStore = mtlsStore,
                        )
                    },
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
        preferLan: Boolean = false,
    ) {
        restoreOverrideBaseUrl = if (serverPort in 1..65535) "http://127.0.0.1:$serverPort" else null
        restoreOverrideToken = token?.takeIf { it.isNotEmpty() }
        restorePreferLan = preferLan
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
            useRemoteOverride = true,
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
        useRemoteOverride: Boolean = false,
    ) {
        if (!useRemoteOverride) {
            restoreOverrideBaseUrl = null
            restoreOverrideToken = null
            restorePreferLan = false
        }
        val ctx = getApplication<Application>()
        val state = _uiState.value
        val effectiveToken = restoreOverrideToken ?: state.token
        val router = createTransportRouter(
            overrideBaseUrl = restoreOverrideBaseUrl,
            preferLan = restorePreferLan,
            onRetry = { attempt, maxAttempts ->
                _uiState.update {
                    it.copy(
                        restoreProgressText = ctx.getString(
                            R.string.sync_progress_reconnecting,
                            attempt,
                            maxAttempts,
                        ),
                    )
                }
            },
        )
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
                val all = router.execute { targetUrl ->
                    DroidShadowClient.listSnapshots(targetUrl, effectiveToken, mtlsStore)
                }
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
                val effectiveToken = restoreOverrideToken ?: state.token
                val router = createTransportRouter(
                    overrideBaseUrl = restoreOverrideBaseUrl,
                    preferLan = restorePreferLan,
                    onRetry = { attempt, maxAttempts ->
                        _uiState.update {
                            it.copy(
                                restoreProgressText = ctx.getString(
                                    R.string.sync_progress_reconnecting,
                                    attempt,
                                    maxAttempts,
                                ),
                            )
                        }
                    },
                )
                val results = mutableListOf<DatasetRestoreStats>()
                var smsRestored = false

                for (kind in selectedKinds) {
                    val label = labelFor(ctx, kind)
                    _uiState.update {
                        it.copy(restoreProgressText = ctx.getString(R.string.restore_progress_item, label))
                    }

                    val rawJson = router.execute { targetUrl ->
                        DroidShadowClient.fetchStructuredJson(
                            baseUrl = targetUrl,
                            token = effectiveToken,
                            snapshotId = snap.id,
                            kind = kind.apiKind,
                            mtlsStore = mtlsStore,
                            filterId = state.restoreFilterId,
                        )
                    }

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

    companion object {
        private const val PC_ADB_POLL_INTERVAL_MS = 2000L
        private const val PC_ADB_MAX_POLL_FAILURES = 10
    }
}
