package com.driodshadow.companion.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class ContactRecord(
    val id: String,
    @SerialName("display_name") val displayName: String,
    val phones: List<String> = emptyList(),
    val emails: List<String> = emptyList(),
    val organization: String = "",
    val title: String = "",
    val nickname: String = "",
    val addresses: List<String> = emptyList(),
    val websites: List<String> = emptyList(),
    val events: List<String> = emptyList(),
    val note: String = "",
)

@Serializable
data class SmsRecord(
    val id: String,
    @SerialName("thread_id") val threadId: Long,
    val address: String,
    val body: String,
    @SerialName("date_ms") val dateMs: Long,
    val type: String,
    val read: Boolean,
)

@Serializable
data class CallLogRecord(
    val id: String,
    val number: String,
    @SerialName("cached_name") val cachedName: String = "",
    val type: String,
    @SerialName("date_ms") val dateMs: Long,
    @SerialName("duration_sec") val durationSec: Long,
)

@Serializable
data class CalendarEventRecord(
    val id: String,
    @SerialName("calendar_name") val calendarName: String = "",
    val title: String,
    val location: String = "",
    @SerialName("start_ms") val startMs: Long,
    @SerialName("end_ms") val endMs: Long,
    @SerialName("all_day") val allDay: Boolean,
    val rrule: String = "",
)

@Serializable
data class DeviceProfile(
    val serial: String,
    val manufacturer: String,
    val model: String,
    @SerialName("market_name") val marketName: String,
    @SerialName("android_version") val androidVersion: String,
    @SerialName("sdk_int") val sdkInt: String,
    val fingerprint: String,
)

@Serializable
data class HealthResp(
    val status: String = "",
    val version: String = "",
    @SerialName("vault_state") val vaultState: String = "",
    val snapshots: Int = 0,
)

@Serializable
data class StartSessionReq(
    @SerialName("device_id") val deviceId: String,
    @SerialName("device_model") val deviceModel: String,
    @SerialName("android_version") val androidVersion: String,
    @SerialName("last_snapshot_id") val lastSnapshotId: String = "",
)

@Serializable
data class StartSessionResp(
    @SerialName("session_id") val sessionId: String,
    @SerialName("repo_id") val repoId: String = "",
)

@Serializable
data class CommitReq(
    val tags: List<String> = emptyList(),
)

@Serializable
data class SnapshotResp(
    val id: String,
)

@Serializable
data class PairExchangeReq(
    @SerialName("pairing_token") val pairingToken: String,
    @SerialName("device_id") val deviceId: String,
    @SerialName("device_name") val deviceName: String,
    @SerialName("public_key_spki_b64") val publicKeySpkiB64: String,
)

@Serializable
data class PairExchangeResp(
    @SerialName("client_cert_pem") val clientCertPem: String,
    @SerialName("ca_cert_pem") val caCertPem: String,
    @SerialName("device_id") val deviceId: String,
    val fingerprint: String = "",
    @SerialName("expires_at") val expiresAt: String = "",
)

enum class DatasetKind(val apiKind: String) {
    CONTACTS("contacts"),
    SMS("sms"),
    CALL_LOGS("call_logs"),
    CALENDAR("calendar"),
}

@Serializable
data class BlobSummary(
    val name: String = "",
    val size: Long = 0,
)

@Serializable
data class SnapshotSummary(
    val id: String,
    @SerialName("device_model") val deviceModel: String = "",
    @SerialName("created_at") val createdAt: String = "",
    val structured: Map<String, BlobSummary> = emptyMap(),
)

@Serializable
data class SnapshotsListResp(
    val snapshots: List<SnapshotSummary> = emptyList(),
)

data class DatasetRestoreStats(
    val kind: DatasetKind,
    val restored: Int = 0,
    val skipped: Int = 0,
    val failed: Int = 0,
    val error: String = "",
)
