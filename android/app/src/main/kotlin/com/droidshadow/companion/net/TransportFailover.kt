package com.droidshadow.companion.net

import com.droidshadow.companion.model.SnapshotResp
import com.droidshadow.companion.model.SnapshotSummary
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/**
 * Builds ordered transport URL candidates, executes requests with automatic
 * failover and bounded exponential backoff retry (supporting unpaired `adb reverse`
 * auto-heal), and handles idempotent 409 commit recovery.
 */
object TransportFailover {
    fun buildCandidateUrls(
        loopbackUrl: String?,
        pairedLanUrl: String?,
        fallbackUrl: String,
        preferLan: Boolean,
    ): List<String> {
        val ordered = if (preferLan) {
            listOf(pairedLanUrl, loopbackUrl, fallbackUrl)
        } else {
            listOf(loopbackUrl, pairedLanUrl, fallbackUrl)
        }
        return ordered
            .mapNotNull { it?.trim()?.trimEnd('/')?.takeIf { clean -> clean.isNotEmpty() } }
            .distinct()
    }

    /**
     * Commits a backup session via [router]. If the first attempt fails with a transport
     * error after the server already committed the session and a retry receives HTTP 409,
     * recovers the committed snapshot ID strictly matching [expectedDeviceId] (and distinct
     * from [baselineId] when non-empty).
     */
    suspend fun commitWithConflictRecovery(
        router: TransportRouter,
        expectedDeviceId: String,
        baselineId: String,
        commitCall: suspend (baseUrl: String) -> SnapshotResp,
        listSnapshotsCall: suspend (baseUrl: String) -> List<SnapshotSummary>,
    ): SnapshotResp {
        var attempts = 0
        return try {
            router.execute { targetUrl ->
                attempts++
                commitCall(targetUrl)
            }
        } catch (e: HttpStatusException) {
            if (attempts > 1 && e.statusCode == 409) {
                val snaps = router.execute { targetUrl ->
                    listSnapshotsCall(targetUrl)
                }
                val targetDev = expectedDeviceId.trim()
                val baseId = baselineId.trim()
                val matched = snaps.firstOrNull { snap ->
                    snap.deviceId.trim() == targetDev &&
                        (baseId.isEmpty() || snap.id != baseId)
                } ?: throw e
                SnapshotResp(id = matched.id)
            } else {
                throw e
            }
        }
    }
}

class TransportRouter(
    initialCandidates: List<String>,
    private val isConnectionFailure: (Throwable) -> Boolean = LanDiscovery::isConnectionFailure,
    private val isRediscoverable: (String) -> Boolean = LanDiscovery::isLanHttpsUrl,
    private val rediscoverUrl: suspend (String) -> String? = { null },
    private val backoffDelaysMs: List<Long> = DEFAULT_BACKOFF_DELAYS_MS,
    private val delayFn: suspend (Long) -> Unit = { ms -> delay(ms) },
    private val onRetry: ((attempt: Int, maxAttempts: Int) -> Unit)? = null,
) {
    private val candidates: MutableList<String> = initialCandidates
        .map { it.trim().trimEnd('/') }
        .filter { it.isNotEmpty() }
        .distinct()
        .toMutableList()

    private var activeIndex: Int = 0

    val currentUrl: String
        get() = candidates.getOrElse(activeIndex) { "" }

    suspend fun <T> execute(
        onRetry: ((attempt: Int, maxAttempts: Int) -> Unit)? = this.onRetry,
        block: suspend (baseUrl: String) -> T,
    ): T {
        require(candidates.isNotEmpty()) { "No server URL configured" }
        val maxRetries = backoffDelaysMs.size
        var lastError: Throwable? = null

        for (round in 0..maxRetries) {
            if (round > 0) {
                onRetry?.invoke(round, maxRetries)
                delayFn(backoffDelaysMs[round - 1])
            }

            val order = buildList {
                add(activeIndex)
                for (i in candidates.indices) {
                    if (i != activeIndex) add(i)
                }
            }

            for ((attemptPos, idx) in order.withIndex()) {
                val candidateUrl = candidates[idx]
                try {
                    val result = runWithRediscovery(idx, candidateUrl, block)
                    activeIndex = idx
                    return result
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Throwable) {
                    lastError = e
                    if (!isConnectionFailure(e)) {
                        throw e
                    }
                    val hasMoreInRound = attemptPos < order.lastIndex
                    val hasMoreRounds = round < maxRetries
                    if (!hasMoreInRound && !hasMoreRounds) {
                        throw e
                    }
                }
            }
        }
        throw lastError ?: IllegalStateException("No server URL configured")
    }

    private suspend fun <T> runWithRediscovery(
        index: Int,
        url: String,
        block: suspend (baseUrl: String) -> T,
    ): T {
        return try {
            block(url)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (!isConnectionFailure(e) || !isRediscoverable(url)) {
                throw e
            }
            val discovered = rediscoverUrl(url)?.trim()?.trimEnd('/')
            if (discovered.isNullOrEmpty() || discovered == url) {
                throw e
            }
            candidates[index] = discovered
            block(discovered)
        }
    }

    companion object {
        val DEFAULT_BACKOFF_DELAYS_MS: List<Long> = listOf(2000L, 4000L, 8000L)
    }
}
