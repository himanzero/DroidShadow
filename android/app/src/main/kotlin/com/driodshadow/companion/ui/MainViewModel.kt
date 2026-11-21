package com.driodshadow.companion.ui

import android.Manifest
import android.app.Application
import android.content.Context
import android.content.pm.PackageManager
import android.provider.CalendarContract
import android.provider.CallLog
import android.provider.ContactsContract
import android.provider.Telephony
import androidx.core.content.ContextCompat
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.driodshadow.companion.R
import com.driodshadow.companion.data.ContentExtractor
import com.driodshadow.companion.model.CalendarEventRecord
import com.driodshadow.companion.model.CallLogRecord
import com.driodshadow.companion.model.ContactRecord
import com.driodshadow.companion.model.DatasetKind
import com.driodshadow.companion.model.DeviceProfile
import com.driodshadow.companion.model.HealthResp
import com.driodshadow.companion.model.SmsRecord
import com.driodshadow.companion.model.StartSessionReq
import com.driodshadow.companion.net.DriodShadowClient
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json
import java.nio.charset.StandardCharsets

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
    data class Success(val snapshotId: String, val datasetsCount: Int) : SyncResult
    data class Failure(val message: String) : SyncResult
}

data class MainUiState(
    val serverUrl: String = "http://127.0.0.1:8765",
    val token: String = "",
    val checkingHealth: Boolean = false,
    val connectionBanner: ConnectionBanner = ConnectionBanner.Idle,
    val categories: List<CategoryState> = emptyList(),
    val syncing: Boolean = false,
    val progressText: String = "",
    val syncResult: SyncResult = SyncResult.None,
)

class MainViewModel(application: Application) : AndroidViewModel(application) {

    private val prefs = application.getSharedPreferences("driodshadow_prefs", Context.MODE_PRIVATE)
    private val json = Json { encodeDefaults = true }

    private val _uiState = MutableStateFlow(
        MainUiState(
            serverUrl = prefs.getString("server_url", "http://127.0.0.1:8765") ?: "http://127.0.0.1:8765",
            token = prefs.getString("token", "") ?: "",
            categories = listOf(
                CategoryState(DatasetKind.CONTACTS, Manifest.permission.READ_CONTACTS),
                CategoryState(DatasetKind.SMS, Manifest.permission.READ_SMS),
                CategoryState(DatasetKind.CALL_LOGS, Manifest.permission.READ_CALL_LOG),
                CategoryState(DatasetKind.CALENDAR, Manifest.permission.READ_CALENDAR),
            ),
        ),
    )
    val uiState: StateFlow<MainUiState> = _uiState.asStateFlow()

    init {
        refreshPermissionsAndCounts()
    }

    fun updateServerUrl(url: String) {
        prefs.edit().putString("server_url", url).apply()
        _uiState.update { it.copy(serverUrl = url) }
    }

    fun updateToken(token: String) {
        prefs.edit().putString("token", token).apply()
        _uiState.update { it.copy(token = token) }
    }

    fun handleRemoteSyncIntent(serverPort: Int, token: String?) {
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
        _uiState.update { it.copy(categories = refreshed) }
        refreshPermissionsAndCounts()

        val state = _uiState.value
        if (!state.syncing && state.categories.any { it.granted && it.enabled }) {
            syncSelected {}
        }
    }

    fun toggleCategory(kind: DatasetKind, enabled: Boolean) {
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
            _uiState.update { it.copy(categories = updated) }
        }
    }

    fun testConnection() {
        val url = _uiState.value.serverUrl
        val token = _uiState.value.token
        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update { it.copy(checkingHealth = true) }
            val banner = try {
                val health: HealthResp = DriodShadowClient.checkHealth(url, token)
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

    fun syncSelected(onSuccessHaptic: () -> Unit) {
        val ctx = getApplication<Application>()
        val state = _uiState.value
        val selected = state.categories.filter { it.granted && it.enabled }
        if (selected.isEmpty()) {
            _uiState.update {
                it.copy(syncResult = SyncResult.Failure(ctx.getString(R.string.sync_err_no_category)))
            }
            return
        }

        viewModelScope.launch(Dispatchers.IO) {
            _uiState.update {
                it.copy(syncing = true, syncResult = SyncResult.None, progressText = "")
            }

            try {
                val profile = ContentExtractor.buildDeviceProfile()
                val session = DriodShadowClient.startSession(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    req = StartSessionReq(
                        deviceId = "${profile.manufacturer}-${profile.model}".lowercase().replace(' ', '-'),
                        deviceModel = profile.marketName,
                        androidVersion = profile.androidVersion,
                    ),
                )

                val profileBytes = json.encodeToString(DeviceProfile.serializer(), profile)
                    .toByteArray(StandardCharsets.UTF_8)
                DriodShadowClient.uploadStructured(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    sessionId = session.sessionId,
                    kind = "device_info",
                    jsonPayload = profileBytes,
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
                    )
                    uploadedCount++
                }

                _uiState.update {
                    it.copy(progressText = ctx.getString(R.string.sync_progress_committing))
                }
                val snap = DriodShadowClient.commitSession(
                    baseUrl = state.serverUrl,
                    token = state.token,
                    sessionId = session.sessionId,
                    tags = listOf("android-companion", "personal-data"),
                )

                _uiState.update {
                    it.copy(
                        syncing = false,
                        progressText = "",
                        syncResult = SyncResult.Success(snap.id, uploadedCount),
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
}
