package com.droidshadow.companion.net

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import java.io.EOFException
import java.io.IOException
import java.net.ConnectException
import java.net.Inet4Address
import java.net.InetAddress
import java.net.NoRouteToHostException
import java.net.SocketException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.nio.charset.StandardCharsets
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Discovers the paired DroidShadow desktop server on the local network via mDNS/DNS-SD
 * (`_droidshadow._tcp.`) and verifies its identity against the pinned CA fingerprint.
 */
object LanDiscovery {
    private const val SERVICE_TYPE = "_droidshadow._tcp."
    private const val DEFAULT_TIMEOUT_MS = 3000L

    fun isLanHttpsUrl(url: String): Boolean {
        val trimmed = url.trim().lowercase()
        if (!trimmed.startsWith("https://")) return false
        val hostPart = trimmed.removePrefix("https://").substringBefore('/').substringBefore(':')
        return hostPart.isNotEmpty() && hostPart != "127.0.0.1" && hostPart != "localhost"
    }

    fun isConnectionFailure(err: Throwable): Boolean {
        var cur: Throwable? = err
        while (cur != null) {
            if (cur is ConnectException ||
                cur is SocketTimeoutException ||
                cur is SocketException ||
                cur is EOFException ||
                cur is UnknownHostException ||
                cur is NoRouteToHostException
            ) {
                return true
            }
            if (cur is IOException) {
                val msg = cur.message?.lowercase().orEmpty()
                if (msg.contains("failed to connect") ||
                    msg.contains("connection refused") ||
                    msg.contains("timed out") ||
                    msg.contains("unreachable") ||
                    msg.contains("no route to host") ||
                    msg.contains("broken pipe") ||
                    msg.contains("connection reset") ||
                    msg.contains("unexpected end of stream") ||
                    msg.contains("connection abort") ||
                    msg.contains("software caused connection abort")
                ) {
                    return true
                }
            }
            cur = cur.cause
        }
        return false
    }

    /**
     * Searches the LAN for an advertised DroidShadow server whose TXT `ca_fp` matches
     * [expectedCaFingerprint]. Returns the `https://<ip>:<port>` URL or null if not found.
     */
    suspend fun discoverBoundServer(
        context: Context,
        expectedCaFingerprint: String,
        timeoutMs: Long = DEFAULT_TIMEOUT_MS,
    ): String? = withContext(Dispatchers.IO) {
        val targetFp = expectedCaFingerprint.trim().lowercase()
        if (targetFp.isEmpty()) return@withContext null

        val appCtx = context.applicationContext
        val nsd = appCtx.getSystemService(Context.NSD_SERVICE) as? NsdManager ?: return@withContext null
        val wifiMgr = appCtx.getSystemService(Context.WIFI_SERVICE) as? WifiManager
        val multicastLock = runCatching {
            wifiMgr?.createMulticastLock("droidshadow_mdns")?.apply {
                setReferenceCounted(false)
                acquire()
            }
        }.getOrNull()

        val result = CompletableDeferred<String?>()
        val stopped = AtomicBoolean(false)
        val pendingResolve = ConcurrentLinkedQueue<NsdServiceInfo>()
        val resolving = AtomicBoolean(false)

        fun tryResolveNext() {
            if (result.isCompleted || stopped.get()) return
            if (!resolving.compareAndSet(false, true)) return

            val next = pendingResolve.poll()
            if (next == null) {
                resolving.set(false)
                return
            }

            @Suppress("DEPRECATION")
            val resolveListener = object : NsdManager.ResolveListener {
                override fun onResolveFailed(serviceInfo: NsdServiceInfo?, errorCode: Int) {
                    resolving.set(false)
                    tryResolveNext()
                }

                override fun onServiceResolved(serviceInfo: NsdServiceInfo?) {
                    try {
                        if (serviceInfo != null) {
                            val matchedUrl = matchService(serviceInfo, targetFp)
                            if (matchedUrl != null) {
                                result.complete(matchedUrl)
                                return
                            }
                        }
                    } finally {
                        resolving.set(false)
                    }
                    tryResolveNext()
                }
            }

            try {
                @Suppress("DEPRECATION")
                nsd.resolveService(next, resolveListener)
            } catch (_: Throwable) {
                resolving.set(false)
                tryResolveNext()
            }
        }

        val discoveryListener = object : NsdManager.DiscoveryListener {
            override fun onStartDiscoveryFailed(serviceType: String?, errorCode: Int) {
                result.complete(null)
            }

            override fun onStopDiscoveryFailed(serviceType: String?, errorCode: Int) = Unit

            override fun onDiscoveryStarted(serviceType: String?) = Unit

            override fun onDiscoveryStopped(serviceType: String?) = Unit

            override fun onServiceFound(serviceInfo: NsdServiceInfo?) {
                if (serviceInfo == null || result.isCompleted || stopped.get()) return
                pendingResolve.offer(serviceInfo)
                tryResolveNext()
            }

            override fun onServiceLost(serviceInfo: NsdServiceInfo?) = Unit
        }

        try {
            nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, discoveryListener)
            withTimeoutOrNull(timeoutMs) {
                result.await()
            }
        } catch (_: Throwable) {
            null
        } finally {
            stopped.set(true)
            runCatching { nsd.stopServiceDiscovery(discoveryListener) }
            runCatching {
                if (multicastLock?.isHeld == true) {
                    multicastLock.release()
                }
            }
        }
    }

    internal fun matchService(serviceInfo: NsdServiceInfo, targetFp: String): String? {
        val rawFp = serviceInfo.attributes["ca_fp"] ?: return null
        val fp = String(rawFp, StandardCharsets.UTF_8).trim().lowercase()
        if (fp != targetFp) return null

        val port = serviceInfo.port
        if (port !in 1..65535) return null

        val hostAddress = pickHostAddress(serviceInfo) ?: return null
        return "https://$hostAddress:$port"
    }

    private fun pickHostAddress(serviceInfo: NsdServiceInfo): String? {
        val candidates = buildList<InetAddress> {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                addAll(serviceInfo.hostAddresses)
            }
            @Suppress("DEPRECATION")
            serviceInfo.host?.let { add(it) }
        }
        val ipv4 = candidates.firstOrNull { it is Inet4Address && !it.isLoopbackAddress }
        val chosen = ipv4 ?: candidates.firstOrNull { !it.isLoopbackAddress } ?: return null
        val raw = chosen.hostAddress?.substringBefore('%')?.trim().orEmpty()
        if (raw.isEmpty()) return null
        return if (raw.contains(':')) "[$raw]" else raw
    }
}
