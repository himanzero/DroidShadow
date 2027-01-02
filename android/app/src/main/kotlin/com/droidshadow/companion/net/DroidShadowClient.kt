package com.droidshadow.companion.net

import com.droidshadow.companion.model.AdbDeviceIdentityResp
import com.droidshadow.companion.model.AdbExcludesPutReq
import com.droidshadow.companion.model.AdbExcludesResp
import com.droidshadow.companion.model.AdbPrefsPutReq
import com.droidshadow.companion.model.AdbPrefsResp
import com.droidshadow.companion.model.ChunkPutResp
import com.droidshadow.companion.model.ChunksExistsReq
import com.droidshadow.companion.model.ChunksExistsResp
import com.droidshadow.companion.model.CommitReq
import com.droidshadow.companion.model.FileEntryReq
import com.droidshadow.companion.model.HealthResp
import com.droidshadow.companion.model.HybridAckReq
import com.droidshadow.companion.model.HybridAckResp
import com.droidshadow.companion.model.HybridCompleteReq
import com.droidshadow.companion.model.HybridDeclineReq
import com.droidshadow.companion.model.ManifestItem
import com.droidshadow.companion.model.ManifestReq
import com.droidshadow.companion.model.ManifestResp
import com.droidshadow.companion.model.PairExchangeReq
import com.droidshadow.companion.model.PairExchangeResp
import com.droidshadow.companion.model.PcAdbBackupStatusResp
import com.droidshadow.companion.model.SessionFilesReq
import com.droidshadow.companion.model.SessionFilesResp
import com.droidshadow.companion.model.SnapshotResp
import com.droidshadow.companion.model.SnapshotSummary
import com.droidshadow.companion.model.SnapshotsListResp
import com.droidshadow.companion.model.StartSessionReq
import com.droidshadow.companion.model.StartSessionResp
import com.droidshadow.companion.model.TriggerPcAdbBackupReq
import kotlinx.serialization.json.Json
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.nio.charset.StandardCharsets
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLSocketFactory

sealed interface AdbDeviceIdentityResult {
    data class Success(val hardwareDeviceId: String, val deviceModel: String) : AdbDeviceIdentityResult
    data object NoDevice : AdbDeviceIdentityResult
    data object MultipleDevices : AdbDeviceIdentityResult
    data class Error(val statusCode: Int, val message: String) : AdbDeviceIdentityResult
}

class HttpStatusException(
    val statusCode: Int,
    val responseBody: String,
    message: String,
) : IOException(message) {
    fun isSessionCanceled(): Boolean =
        statusCode == 409 && (
            responseBody.contains("session_canceled", ignoreCase = true) ||
                responseBody.contains("no longer active", ignoreCase = true)
            )
}

/**
 * Lightweight HTTP/mTLS v1 client talking to the DroidShadow Go server.
 */
object DroidShadowClient {

    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
    }

    fun exchangePairing(
        serverUrl: String,
        caFingerprint: String,
        req: PairExchangeReq,
    ): PairExchangeResp {
        val (sslCtx, verifier) = MTLSStore.buildPairingSSLContext(caFingerprint)
        val payload = json.encodeToString(PairExchangeReq.serializer(), req)
        val raw = request(
            method = "POST",
            url = normalizeBase(serverUrl) + "/api/v1/pair/exchange",
            token = "",
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = sslCtx.socketFactory,
            hostnameVerifier = verifier,
        )
        return json.decodeFromString(PairExchangeResp.serializer(), raw)
    }

    fun checkHealth(baseUrl: String, token: String, mtlsStore: MTLSStore? = null): HealthResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val raw = request(
            method = "GET",
            url = normalizeBase(baseUrl) + "/api/v1/health",
            token = token,
            bodyBytes = null,
            contentType = null,
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(HealthResp.serializer(), raw)
    }

    fun startSession(
        baseUrl: String,
        token: String,
        req: StartSessionReq,
        mtlsStore: MTLSStore? = null,
    ): StartSessionResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(StartSessionReq.serializer(), req)
        val raw = request(
            method = "POST",
            url = normalizeBase(baseUrl) + "/api/v1/sessions/start",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(StartSessionResp.serializer(), raw)
    }

    fun sendManifest(
        baseUrl: String,
        token: String,
        sessionId: String,
        files: List<ManifestItem>,
        mtlsStore: MTLSStore? = null,
    ): ManifestResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(ManifestReq.serializer(), ManifestReq(files = files))
        val raw = request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/manifest",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(ManifestResp.serializer(), raw)
    }

    fun checkChunksExist(
        baseUrl: String,
        token: String,
        hashes: List<String>,
        mtlsStore: MTLSStore? = null,
    ): ChunksExistsResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(ChunksExistsReq.serializer(), ChunksExistsReq(hashes = hashes))
        val raw = request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/chunks/exists",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(ChunksExistsResp.serializer(), raw)
    }

    fun uploadChunk(
        baseUrl: String,
        token: String,
        hash: String,
        bytes: ByteArray,
        mtlsStore: MTLSStore? = null,
        offset: Int = 0,
        length: Int = bytes.size - offset,
    ): ChunkPutResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val normalizedHash = hash.trim().lowercase()
        val raw = request(
            method = "PUT",
            url = "${normalizeBase(baseUrl)}/api/v1/chunks/$normalizedHash",
            token = token,
            bodyBytes = bytes,
            bodyOffset = offset,
            bodyLength = length,
            contentType = "application/octet-stream",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(ChunkPutResp.serializer(), raw)
    }

    fun registerSessionFiles(
        baseUrl: String,
        token: String,
        sessionId: String,
        files: List<FileEntryReq>,
        mtlsStore: MTLSStore? = null,
    ): SessionFilesResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(SessionFilesReq.serializer(), SessionFilesReq(files = files))
        val raw = request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/files",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(SessionFilesResp.serializer(), raw)
    }

    fun uploadStructured(
        baseUrl: String,
        token: String,
        sessionId: String,
        kind: String,
        jsonPayload: ByteArray,
        mtlsStore: MTLSStore? = null,
    ) {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/structured/$kind",
            token = token,
            bodyBytes = jsonPayload,
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
    }

    fun commitSession(
        baseUrl: String,
        token: String,
        sessionId: String,
        tags: List<String>,
        mtlsStore: MTLSStore? = null,
    ): SnapshotResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(CommitReq.serializer(), CommitReq(tags = tags))
        val raw = request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/commit",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(SnapshotResp.serializer(), raw)
    }

    internal val HYBRID_SESSION_ID_REGEX = Regex("^[0-9a-fA-F]{32}$")

    fun isValidHybridSessionId(id: String): Boolean = HYBRID_SESSION_ID_REGEX.matches(id)

    fun hybridAck(
        baseUrl: String,
        sessionId: String,
        req: HybridAckReq,
        mtlsStore: MTLSStore,
    ): HybridAckResp {
        require(isValidHybridSessionId(sessionId)) { "Invalid hybrid session ID" }
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
            ?: throw IOException("mTLS client certificate is required for hybrid sync")
        val payload = json.encodeToString(HybridAckReq.serializer(), req)
        val raw = request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/hybrid/ack",
            token = "",
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls.sslSocketFactory,
            hostnameVerifier = mtls.hostnameVerifier,
        )
        val resp = json.decodeFromString(HybridAckResp.serializer(), raw)
        if (!isValidHybridSessionId(resp.sessionId)) {
            throw IOException("Server returned invalid hybrid session ID")
        }
        return resp
    }

    fun hybridDecline(
        baseUrl: String,
        sessionId: String,
        reason: String,
        mtlsStore: MTLSStore,
    ) {
        require(isValidHybridSessionId(sessionId)) { "Invalid hybrid session ID" }
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
            ?: throw IOException("mTLS client certificate is required for hybrid sync")
        val payload = json.encodeToString(HybridDeclineReq.serializer(), HybridDeclineReq(reason = reason))
        request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/hybrid/decline",
            token = "",
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls.sslSocketFactory,
            hostnameVerifier = mtls.hostnameVerifier,
        )
    }

    fun hybridComplete(
        baseUrl: String,
        sessionId: String,
        req: HybridCompleteReq,
        mtlsStore: MTLSStore,
    ) {
        require(isValidHybridSessionId(sessionId)) { "Invalid hybrid session ID" }
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
            ?: throw IOException("mTLS client certificate is required for hybrid sync")
        val payload = json.encodeToString(HybridCompleteReq.serializer(), req)
        request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/hybrid/complete",
            token = "",
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls.sslSocketFactory,
            hostnameVerifier = mtls.hostnameVerifier,
        )
    }

    fun fetchAdbExcludes(
        baseUrl: String,
        token: String,
        mtlsStore: MTLSStore? = null,
    ): AdbExcludesResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val raw = request(
            method = "GET",
            url = "${normalizeBase(baseUrl)}/api/v1/adb/excludes",
            token = token,
            bodyBytes = null,
            contentType = null,
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(AdbExcludesResp.serializer(), raw)
    }

    fun pushAdbExcludes(
        baseUrl: String,
        token: String,
        excludes: List<String>,
        updatedAt: Long,
        mtlsStore: MTLSStore? = null,
    ): AdbExcludesResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(
            AdbExcludesPutReq.serializer(),
            AdbExcludesPutReq(
                excludes = excludes,
                updatedAt = updatedAt,
            ),
        )
        val raw = request(
            method = "PUT",
            url = "${normalizeBase(baseUrl)}/api/v1/adb/excludes",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(AdbExcludesResp.serializer(), raw)
    }

    fun fetchAdbPrefs(
        baseUrl: String,
        token: String,
        mtlsStore: MTLSStore? = null,
    ): AdbPrefsResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val raw = request(
            method = "GET",
            url = "${normalizeBase(baseUrl)}/api/v1/adb/prefs",
            token = token,
            bodyBytes = null,
            contentType = null,
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(AdbPrefsResp.serializer(), raw)
    }

    fun pushAdbPrefs(
        baseUrl: String,
        token: String,
        captureHomescreen: Boolean,
        updatedAt: Long,
        mtlsStore: MTLSStore? = null,
    ): AdbPrefsResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(
            AdbPrefsPutReq.serializer(),
            AdbPrefsPutReq(
                captureHomescreen = captureHomescreen,
                updatedAt = updatedAt,
            ),
        )
        val raw = request(
            method = "PUT",
            url = "${normalizeBase(baseUrl)}/api/v1/adb/prefs",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(AdbPrefsResp.serializer(), raw)
    }

    fun fetchAdbDeviceIdentity(
        baseUrl: String,
        token: String,
        mtlsStore: MTLSStore? = null,
    ): AdbDeviceIdentityResult {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val resp = requestRaw(
            method = "GET",
            url = "${normalizeBase(baseUrl)}/api/v1/adb/device-identity",
            token = token,
            bodyBytes = null,
            contentType = null,
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return parseAdbDeviceIdentityResponse(resp.statusCode, resp.body, resp.responseMessage)
    }

    internal fun parseAdbDeviceIdentityResponse(
        statusCode: Int,
        body: String,
        responseMessage: String = "",
    ): AdbDeviceIdentityResult = when (statusCode) {
        200 -> {
            try {
                val parsed = json.decodeFromString(AdbDeviceIdentityResp.serializer(), body)
                val hwId = parsed.hardwareDeviceId.trim()
                if (hwId.isEmpty()) {
                    AdbDeviceIdentityResult.Error(statusCode, "Missing hardware_device_id")
                } else {
                    AdbDeviceIdentityResult.Success(
                        hardwareDeviceId = hwId,
                        deviceModel = parsed.deviceModel.trim(),
                    )
                }
            } catch (e: Exception) {
                AdbDeviceIdentityResult.Error(statusCode, e.message ?: "Invalid JSON")
            }
        }
        404 -> AdbDeviceIdentityResult.NoDevice
        409 -> AdbDeviceIdentityResult.MultipleDevices
        else -> AdbDeviceIdentityResult.Error(
            statusCode = statusCode,
            message = "HTTP $statusCode: ${body.ifBlank { responseMessage }}",
        )
    }

    fun triggerPcAdbBackup(
        baseUrl: String,
        token: String,
        deviceId: String,
        mtlsStore: MTLSStore? = null,
        excludes: List<String>? = null,
        captureHomescreen: Boolean? = null,
    ): PcAdbBackupStatusResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val payload = json.encodeToString(
            TriggerPcAdbBackupReq.serializer(),
            TriggerPcAdbBackupReq(
                includeCompanion = false,
                deviceId = deviceId.trim(),
                excludes = excludes,
                captureHomescreen = captureHomescreen,
            ),
        )
        val body = payload.toByteArray(StandardCharsets.UTF_8)
        val raw = request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/adb/backup",
            token = token,
            bodyBytes = body,
            contentType = "application/json",
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(PcAdbBackupStatusResp.serializer(), raw)
    }

    fun fetchPcAdbBackupStatus(
        baseUrl: String,
        token: String,
        mtlsStore: MTLSStore? = null,
    ): PcAdbBackupStatusResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val raw = request(
            method = "GET",
            url = "${normalizeBase(baseUrl)}/api/v1/adb/backup/status",
            token = token,
            bodyBytes = null,
            contentType = null,
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(PcAdbBackupStatusResp.serializer(), raw)
    }

    fun listSnapshots(
        baseUrl: String,
        token: String,
        mtlsStore: MTLSStore? = null,
    ): List<SnapshotSummary> {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val raw = request(
            method = "GET",
            url = normalizeBase(baseUrl) + "/api/v1/snapshots",
            token = token,
            bodyBytes = null,
            contentType = null,
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
        return json.decodeFromString(SnapshotsListResp.serializer(), raw).snapshots
    }

    fun fetchStructuredJson(
        baseUrl: String,
        token: String,
        snapshotId: String,
        kind: String,
        mtlsStore: MTLSStore? = null,
        filterId: String = "",
    ): String {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val qs = if (filterId.isNotBlank()) {
            "?filter_id=${java.net.URLEncoder.encode(filterId.trim(), "UTF-8")}"
        } else {
            ""
        }
        return request(
            method = "GET",
            url = "${normalizeBase(baseUrl)}/api/v1/snapshots/$snapshotId/structured/$kind$qs",
            token = token,
            bodyBytes = null,
            contentType = null,
            sslSocketFactory = mtls?.sslSocketFactory,
            hostnameVerifier = mtls?.hostnameVerifier,
        )
    }

    private fun mtlsConfigIfNeeded(baseUrl: String, mtlsStore: MTLSStore?): MTLSConfig? {
        if (!baseUrl.trim().lowercase().startsWith("https://")) {
            return null
        }
        return mtlsStore?.buildMTLSConfig()
    }

    internal fun isLoopbackUrl(rawUrl: String): Boolean {
        val host = runCatching { URL(rawUrl).host.lowercase() }.getOrElse { "" }
        return host == "127.0.0.1" || host == "localhost" || host == "::1" || host == "[::1]"
    }

    private fun normalizeBase(raw: String): String =
        raw.trim().trimEnd('/')

    private data class RawHttpResponse(
        val statusCode: Int,
        val body: String,
        val responseMessage: String,
    )

    private fun request(
        method: String,
        url: String,
        token: String,
        bodyBytes: ByteArray?,
        contentType: String?,
        sslSocketFactory: SSLSocketFactory? = null,
        hostnameVerifier: HostnameVerifier? = null,
        bodyOffset: Int = 0,
        bodyLength: Int = bodyBytes?.size ?: 0,
    ): String {
        val resp = requestRaw(
            method = method,
            url = url,
            token = token,
            bodyBytes = bodyBytes,
            contentType = contentType,
            sslSocketFactory = sslSocketFactory,
            hostnameVerifier = hostnameVerifier,
            bodyOffset = bodyOffset,
            bodyLength = bodyLength,
        )
        if (resp.statusCode !in 200..299) {
            val detail = resp.body.ifBlank { resp.responseMessage }
            throw HttpStatusException(
                statusCode = resp.statusCode,
                responseBody = resp.body,
                message = "HTTP ${resp.statusCode}: $detail",
            )
        }
        return resp.body
    }

    private fun requestRaw(
        method: String,
        url: String,
        token: String,
        bodyBytes: ByteArray?,
        contentType: String?,
        sslSocketFactory: SSLSocketFactory? = null,
        hostnameVerifier: HostnameVerifier? = null,
        bodyOffset: Int = 0,
        bodyLength: Int = bodyBytes?.size ?: 0,
    ): RawHttpResponse {
        val conn = (URL(url).openConnection() as HttpURLConnection).apply {
            if (this is HttpsURLConnection) {
                if (sslSocketFactory != null) {
                    this.sslSocketFactory = sslSocketFactory
                }
                if (hostnameVerifier != null) {
                    this.hostnameVerifier = hostnameVerifier
                }
            }
            requestMethod = method
            connectTimeout = 8000
            readTimeout = 60000
            if (isLoopbackUrl(url)) {
                // Avoid reusing stale Keep-Alive sockets across adb reverse tunnels.
                setRequestProperty("Connection", "close")
            }
            if (token.isNotBlank() && sslSocketFactory == null) {
                setRequestProperty("Authorization", "Bearer ${token.trim()}")
            }
            if (contentType != null) {
                setRequestProperty("Content-Type", contentType)
            }
            if (bodyBytes != null) {
                doOutput = true
                setFixedLengthStreamingMode(bodyLength)
            }
        }

        try {
            if (bodyBytes != null) {
                conn.outputStream.use { out ->
                    out.write(bodyBytes, bodyOffset, bodyLength)
                }
            }
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.bufferedReader(StandardCharsets.UTF_8)?.use { it.readText() }.orEmpty()
            return RawHttpResponse(
                statusCode = code,
                body = text,
                responseMessage = conn.responseMessage.orEmpty(),
            )
        } finally {
            conn.disconnect()
        }
    }
}
