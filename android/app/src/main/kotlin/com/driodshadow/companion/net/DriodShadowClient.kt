package com.driodshadow.companion.net

import com.driodshadow.companion.model.CommitReq
import com.driodshadow.companion.model.HealthResp
import com.driodshadow.companion.model.PairExchangeReq
import com.driodshadow.companion.model.PairExchangeResp
import com.driodshadow.companion.model.SnapshotResp
import com.driodshadow.companion.model.SnapshotSummary
import com.driodshadow.companion.model.SnapshotsListResp
import com.driodshadow.companion.model.StartSessionReq
import com.driodshadow.companion.model.StartSessionResp
import kotlinx.serialization.json.Json
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.nio.charset.StandardCharsets
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLSocketFactory

/**
 * Lightweight HTTP/mTLS v1 client talking to the DriodShadow Go server.
 */
object DriodShadowClient {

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
            readTimeout = 30000
            if (token.isNotBlank()) {
                setRequestProperty("Authorization", "Bearer ${token.trim()}")
            }
            if (contentType != null) {
                setRequestProperty("Content-Type", contentType)
            }
            if (bodyBytes != null) {
                doOutput = true
                setFixedLengthStreamingMode(bodyBytes.size)
            }
        }

        try {
            if (bodyBytes != null) {
                conn.outputStream.use { out ->
                    out.write(bodyBytes)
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
