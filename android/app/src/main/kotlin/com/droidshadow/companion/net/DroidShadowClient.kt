package com.droidshadow.companion.net

import com.droidshadow.companion.model.AdbExcludesPutReq
import com.droidshadow.companion.model.AdbExcludesResp
import com.droidshadow.companion.model.ChunkPutResp
import com.droidshadow.companion.model.ChunksExistsReq
import com.droidshadow.companion.model.ChunksExistsResp
import com.droidshadow.companion.model.CommitReq
import com.droidshadow.companion.model.FileEntryReq
import com.droidshadow.companion.model.HealthResp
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

    fun triggerPcAdbBackup(
        baseUrl: String,
        token: String,
        mtlsStore: MTLSStore? = null,
        excludes: List<String>? = null,
    ): PcAdbBackupStatusResp {
        val mtls = mtlsConfigIfNeeded(baseUrl, mtlsStore)
        val devId = mtlsStore?.state()?.deviceId?.trim().orEmpty()
        val payload = json.encodeToString(
            TriggerPcAdbBackupReq.serializer(),
            TriggerPcAdbBackupReq(
                includeCompanion = false,
                deviceId = devId,
                excludes = excludes,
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

    private fun normalizeBase(raw: String): String =
        raw.trim().trimEnd('/')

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
            if (token.isNotBlank()) {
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
            if (code !in 200..299) {
                throw IOException("HTTP $code: ${text.ifBlank { conn.responseMessage.orEmpty() }}")
            }
            return text
        } finally {
            conn.disconnect()
        }
    }
}
