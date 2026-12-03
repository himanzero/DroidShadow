package com.droidshadow.companion.net

import android.content.Context
import android.util.Base64
import java.io.ByteArrayInputStream
import java.io.File
import java.nio.charset.StandardCharsets
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import java.security.spec.ECGenParameterSpec
import java.security.spec.PKCS8EncodedKeySpec
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager

data class GeneratedKeyPair(
    val privateKeyPkcs8: ByteArray,
    val publicKeySpkiB64: String,
)

data class MTLSConfig(
    val sslSocketFactory: SSLSocketFactory,
    val hostnameVerifier: HostnameVerifier,
)

data class PairedState(
    val paired: Boolean,
    val serverUrl: String = "",
    val caFingerprint: String = "",
    val deviceId: String = "",
    val expiresAt: String = "",
)

/**
 * Manages the Android companion's on-device ECDSA P-256 identity, signed client certificate,
 * and pinned server CA certificate for zero-trust LAN mTLS sync.
 */
class MTLSStore(context: Context) {

    private val appCtx = context.applicationContext
    private val dir = File(appCtx.filesDir, "mtls")
    private val keyFile = File(dir, "client_key.der")
    private val certFile = File(dir, "client_cert.pem")
    private val caFile = File(dir, "ca_cert.pem")
    private val prefs = appCtx.getSharedPreferences("droidshadow_mtls", Context.MODE_PRIVATE)
    private val configLock = Any()

    @Volatile
    private var cachedConfig: MTLSConfig? = null

    fun state(): PairedState {
        val hasFiles = keyFile.isFile && certFile.isFile && caFile.isFile
        if (!hasFiles) {
            return PairedState(paired = false)
        }
        return PairedState(
            paired = true,
            serverUrl = prefs.getString("server_url", "").orEmpty(),
            caFingerprint = prefs.getString("ca_fingerprint", "").orEmpty(),
            deviceId = prefs.getString("device_id", "").orEmpty(),
            expiresAt = prefs.getString("expires_at", "").orEmpty(),
        )
    }

    fun isPaired(): Boolean = state().paired

    fun savePairing(
        privateKeyPkcs8: ByteArray,
        clientCertPem: String,
        caCertPem: String,
        serverUrl: String,
        caFingerprint: String,
        deviceId: String,
        expiresAt: String,
    ) {
        synchronized(configLock) {
            if (!dir.exists()) {
                dir.mkdirs()
            }
            keyFile.writeBytes(privateKeyPkcs8)
            certFile.writeText(clientCertPem, StandardCharsets.UTF_8)
            caFile.writeText(caCertPem, StandardCharsets.UTF_8)
            prefs.edit()
                .putString("server_url", serverUrl.trim().trimEnd('/'))
                .putString("ca_fingerprint", caFingerprint.trim().lowercase())
                .putString("device_id", deviceId)
                .putString("expires_at", expiresAt)
                .apply()
            cachedConfig = null
        }
    }

    fun updateServerUrl(serverUrl: String) {
        val clean = serverUrl.trim().trimEnd('/')
        if (clean.isEmpty()) return
        synchronized(configLock) {
            if (!isPaired()) return
            prefs.edit().putString("server_url", clean).apply()
        }
    }

    fun clear() {
        synchronized(configLock) {
            keyFile.delete()
            certFile.delete()
            caFile.delete()
            prefs.edit().clear().apply()
            cachedConfig = null
        }
    }

    fun buildMTLSConfig(): MTLSConfig? {
        cachedConfig?.let { return it }
        synchronized(configLock) {
            cachedConfig?.let { return it }
            if (!isPaired()) return null
            val cf = CertificateFactory.getInstance("X.509")

            val caCert = caFile.inputStream().use { cf.generateCertificate(it) as X509Certificate }
            val clientCert = certFile.inputStream().use { cf.generateCertificate(it) as X509Certificate }
            val privKeyBytes = keyFile.readBytes()
            val privKey = KeyFactory.getInstance("EC").generatePrivate(PKCS8EncodedKeySpec(privKeyBytes))

            val trustStore = KeyStore.getInstance(KeyStore.getDefaultType()).apply {
                load(null, null)
                setCertificateEntry("droidshadow-ca", caCert)
            }
            val tmf = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).apply {
                init(trustStore)
            }

            val keyStore = KeyStore.getInstance("PKCS12").apply {
                load(null, null)
                setKeyEntry("companion", privKey, CharArray(0), arrayOf(clientCert, caCert))
            }
            val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply {
                init(keyStore, CharArray(0))
            }

            val sslCtx = SSLContext.getInstance("TLS").apply {
                init(kmf.keyManagers, tmf.trustManagers, SecureRandom())
            }
            val defaultVerifier = HttpsURLConnection.getDefaultHostnameVerifier()
            val verifier = HostnameVerifier { hostname, session ->
                defaultVerifier.verify(hostname, session)
            }
            val cfg = MTLSConfig(sslSocketFactory = sslCtx.socketFactory, hostnameVerifier = verifier)
            cachedConfig = cfg
            return cfg
        }
    }

    companion object {
        fun generateKeyPairAndSPKI(): GeneratedKeyPair {
            val kpg = KeyPairGenerator.getInstance("EC").apply {
                initialize(ECGenParameterSpec("secp256r1"), SecureRandom())
            }
            val kp = kpg.generateKeyPair()
            val spkiB64 = Base64.encodeToString(kp.public.encoded, Base64.NO_WRAP)
            return GeneratedKeyPair(
                privateKeyPkcs8 = kp.private.encoded,
                publicKeySpkiB64 = spkiB64,
            )
        }

        fun buildPairingSSLContext(expectedCAFingerprintHex: String): Pair<SSLContext, HostnameVerifier> {
            val targetBytes = hexToBytes(expectedCAFingerprintHex.trim().lowercase())
            val tm = object : X509TrustManager {
                override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                    throw CertificateException("Client auth not supported here")
                }

                override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
                    if (chain.isNullOrEmpty()) {
                        throw CertificateException("Empty server certificate chain")
                    }
                    val md = MessageDigest.getInstance("SHA-256")
                    var pinnedCert: X509Certificate? = null
                    for (cert in chain) {
                        cert.checkValidity()
                        val digest = md.digest(cert.encoded)
                        if (MessageDigest.isEqual(digest, targetBytes)) {
                            pinnedCert = cert
                        }
                    }
                    if (pinnedCert == null) {
                        throw CertificateException("Server CA fingerprint mismatch")
                    }
                    // Verify leaf cert is signed by the pinned CA (or is the pinned cert itself).
                    if (chain[0] != pinnedCert) {
                        chain[0].verify(pinnedCert.publicKey)
                    }
                }

                override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
            }

            val ctx = SSLContext.getInstance("TLS").apply {
                init(null, arrayOf(tm), SecureRandom())
            }
            val defaultVerifier = HttpsURLConnection.getDefaultHostnameVerifier()
            val verifier = HostnameVerifier { hostname, session ->
                defaultVerifier.verify(hostname, session)
            }
            return ctx to verifier
        }

        private fun hexToBytes(hex: String): ByteArray {
            require(hex.length == 64 && hex.length % 2 == 0) { "Invalid SHA-256 hex fingerprint" }
            return ByteArray(32) { i ->
                hex.substring(i * 2, i * 2 + 2).toInt(16).toByte()
            }
        }
    }
}
