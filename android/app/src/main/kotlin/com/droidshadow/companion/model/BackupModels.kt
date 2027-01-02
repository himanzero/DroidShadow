package com.droidshadow.companion.model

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
data class ChunkerConfig(
    @SerialName("min_size") val minSize: Int = 512 * 1024,
    @SerialName("avg_size") val avgSize: Int = 1024 * 1024,
    @SerialName("max_size") val maxSize: Int = 4 * 1024 * 1024,
)

@Serializable
data class StartSessionResp(
    @SerialName("session_id") val sessionId: String,
    @SerialName("repo_id") val repoId: String = "",
    @SerialName("baseline_id") val baselineId: String = "",
    val chunker: ChunkerConfig = ChunkerConfig(),
    @SerialName("hash_algorithm") val hashAlgorithm: String = "blake3",
)

@Serializable
data class ManifestItem(
    val path: String,
    val size: Long,
    @SerialName("mtime_ns") val mtimeNs: Long,
    val mode: String = "0644",
)

@Serializable
data class ManifestReq(
    val files: List<ManifestItem>,
)

@Serializable
data class ManifestResp(
    val unchanged: List<String> = emptyList(),
    @SerialName("need_upload") val needUpload: List<String> = emptyList(),
)

@Serializable
data class ChunksExistsReq(
    val hashes: List<String>,
)

@Serializable
data class ChunksExistsResp(
    val missing: List<String> = emptyList(),
)

@Serializable
data class ChunkPutResp(
    val hash: String = "",
    val stored: Boolean = false,
    @SerialName("stored_size") val storedSize: Long = 0,
    @SerialName("raw_size") val rawSize: Long = 0,
)

@Serializable
data class FileEntryReq(
    val path: String,
    val size: Long,
    @SerialName("mtime_ns") val mtimeNs: Long,
    val mode: String = "0644",
    val chunks: List<String>,
    @SerialName("content_hash") val contentHash: String,
)

@Serializable
data class SessionFilesReq(
    val files: List<FileEntryReq>,
)

@Serializable
data class SessionFilesResp(
    val recorded: Int = 0,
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
    @SerialName("device_id") val deviceId: String = "",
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

@Serializable
data class PcAdbBackupStatusResp(
    val state: String = "idle",
    val phase: String = "",
    @SerialName("transport_mode") val transportMode: String = "",
    @SerialName("fallback_reason") val fallbackReason: String = "",
    val current: Int = 0,
    val total: Int = 0,
    val path: String = "",
    val error: String = "",
    val snapshot: SnapshotSummary? = null,
)

@Serializable
data class AdbExcludesResp(
    val serial: String = "",
    val exists: Boolean = false,
    val excludes: List<String> = emptyList(),
    @SerialName("updated_at") val updatedAt: Long = 0L,
    val ok: Boolean = false,
    @SerialName("pushed_to_device") val pushedToDevice: Boolean = false,
)

@Serializable
data class AdbExcludesPutReq(
    val serial: String = "",
    val excludes: List<String>,
    @SerialName("updated_at") val updatedAt: Long = 0L,
)

@Serializable
data class AdbPrefsResp(
    val serial: String = "",
    val exists: Boolean = false,
    @SerialName("capture_homescreen") val captureHomescreen: Boolean = false,
    @SerialName("updated_at") val updatedAt: Long = 0L,
    val ok: Boolean = false,
    @SerialName("pushed_to_device") val pushedToDevice: Boolean = false,
)

@Serializable
data class AdbPrefsPutReq(
    val serial: String = "",
    @SerialName("capture_homescreen") val captureHomescreen: Boolean,
    @SerialName("updated_at") val updatedAt: Long = 0L,
)

@Serializable
data class TriggerPcAdbBackupReq(
    @SerialName("include_companion") val includeCompanion: Boolean = false,
    @SerialName("device_id") val deviceId: String = "",
    val excludes: List<String>? = null,
    @SerialName("capture_homescreen") val captureHomescreen: Boolean? = null,
)

@Serializable
data class AdbDeviceIdentityResp(
    @SerialName("hardware_device_id") val hardwareDeviceId: String = "",
    @SerialName("device_model") val deviceModel: String = "",
)

@Serializable
data class HybridAckReq(
    @SerialName("device_id") val deviceId: String,
    val capabilities: List<String> = listOf("files_non_sandbox", "personal_data"),
)

@Serializable
data class HybridAckResp(
    @SerialName("session_id") val sessionId: String,
    @SerialName("repo_id") val repoId: String = "",
    @SerialName("baseline_id") val baselineId: String = "",
    val chunker: ChunkerConfig = ChunkerConfig(),
    @SerialName("hash_algorithm") val hashAlgorithm: String = "blake3",
    val excludes: List<String> = emptyList(),
)

@Serializable
data class HybridDeclineReq(
    val reason: String,
)

@Serializable
data class HybridCompleteReq(
    val warnings: List<String> = emptyList(),
    @SerialName("skipped_files") val skippedFiles: Int = 0,
)
