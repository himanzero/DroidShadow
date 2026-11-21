package com.driodshadow.companion.net

import com.driodshadow.companion.model.CommitReq
import com.driodshadow.companion.model.HealthResp
import com.driodshadow.companion.model.SnapshotResp
import com.driodshadow.companion.model.StartSessionReq
import com.driodshadow.companion.model.StartSessionResp
import kotlinx.serialization.json.Json
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.nio.charset.StandardCharsets

/**
 * Lightweight HTTP v1 client talking to the DriodShadow Go server.
 */
object DriodShadowClient {

    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
    }

    fun checkHealth(baseUrl: String, token: String): HealthResp {
        val raw = request(
            method = "GET",
            url = normalizeBase(baseUrl) + "/api/v1/health",
            token = token,
            bodyBytes = null,
            contentType = null,
        )
        return json.decodeFromString(HealthResp.serializer(), raw)
    }

    fun startSession(baseUrl: String, token: String, req: StartSessionReq): StartSessionResp {
        val payload = json.encodeToString(StartSessionReq.serializer(), req)
        val raw = request(
            method = "POST",
            url = normalizeBase(baseUrl) + "/api/v1/sessions/start",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
        )
        return json.decodeFromString(StartSessionResp.serializer(), raw)
    }

    fun uploadStructured(
        baseUrl: String,
        token: String,
        sessionId: String,
        kind: String,
        jsonPayload: ByteArray,
    ) {
        request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/structured/$kind",
            token = token,
            bodyBytes = jsonPayload,
            contentType = "application/json",
        )
    }

    fun commitSession(
        baseUrl: String,
        token: String,
        sessionId: String,
        tags: List<String>,
    ): SnapshotResp {
        val payload = json.encodeToString(CommitReq.serializer(), CommitReq(tags = tags))
        val raw = request(
            method = "POST",
            url = "${normalizeBase(baseUrl)}/api/v1/sessions/$sessionId/commit",
            token = token,
            bodyBytes = payload.toByteArray(StandardCharsets.UTF_8),
            contentType = "application/json",
        )
        return json.decodeFromString(SnapshotResp.serializer(), raw)
    }

    private fun normalizeBase(raw: String): String =
        raw.trim().trimEnd('/')

    private fun request(
        method: String,
        url: String,
        token: String,
        bodyBytes: ByteArray?,
        contentType: String?,
    ): String {
        val conn = (URL(url).openConnection() as HttpURLConnection).apply {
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
