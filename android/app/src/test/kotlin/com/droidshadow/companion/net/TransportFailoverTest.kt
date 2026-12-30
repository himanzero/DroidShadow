package com.droidshadow.companion.net

import com.droidshadow.companion.model.SnapshotResp
import com.droidshadow.companion.model.SnapshotSummary
import java.io.EOFException
import java.io.IOException
import java.net.SocketException
import java.net.SocketTimeoutException
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

class TransportFailoverTest {

    @Test
    fun buildCandidateUrlsOrdersLanFirstWhenPreferLan() {
        val urls = TransportFailover.buildCandidateUrls(
            loopbackUrl = "http://127.0.0.1:8765/",
            pairedLanUrl = "https://192.168.5.10:8766/",
            fallbackUrl = "https://192.168.5.10:8766",
            preferLan = true,
        )
        assertEquals(
            listOf("https://192.168.5.10:8766", "http://127.0.0.1:8765"),
            urls,
        )
    }

    @Test
    fun buildCandidateUrlsOrdersLoopbackFirstForUsb() {
        val urls = TransportFailover.buildCandidateUrls(
            loopbackUrl = "http://127.0.0.1:8765",
            pairedLanUrl = "https://192.168.5.10:8766",
            fallbackUrl = "http://127.0.0.1:8765",
            preferLan = false,
        )
        assertEquals(
            listOf("http://127.0.0.1:8765", "https://192.168.5.10:8766"),
            urls,
        )
    }

    @Test
    fun buildCandidateUrlsFallsBackWhenLoopbackOmitted() {
        val urls = TransportFailover.buildCandidateUrls(
            loopbackUrl = null,
            pairedLanUrl = "https://192.168.5.10:8766",
            fallbackUrl = "http://127.0.0.1:8765",
            preferLan = true,
        )
        assertEquals(
            listOf("https://192.168.5.10:8766", "http://127.0.0.1:8765"),
            urls,
        )
    }

    @Test
    fun routerFailsOverFromTimedOutLoopbackToLanAndPinsHealthyTransport() = runBlocking {
        val attempted = mutableListOf<String>()
        val router = TransportRouter(
            initialCandidates = listOf("http://127.0.0.1:8765", "https://192.168.5.10:8766"),
            backoffDelaysMs = listOf(1L, 2L),
            delayFn = {},
        )

        // First call succeeds on loopback (e.g. startSession).
        val first = router.execute { url ->
            attempted.add("start:$url")
            "sess-1"
        }
        assertEquals("sess-1", first)
        assertEquals("http://127.0.0.1:8765", router.currentUrl)

        // Second call (e.g. uploadStructured contacts) times out on loopback -> fails over immediately to LAN mTLS.
        val second = router.execute { url ->
            attempted.add("contacts:$url")
            if (url.startsWith("http://127.0.0.1")) {
                throw SocketTimeoutException("Read timed out")
            }
            "contacts-ok"
        }
        assertEquals("contacts-ok", second)
        assertEquals("https://192.168.5.10:8766", router.currentUrl)

        // Subsequent call (e.g. sms / commit) stays pinned on the healthy LAN mTLS transport.
        val third = router.execute { url ->
            attempted.add("sms:$url")
            "sms-ok"
        }
        assertEquals("sms-ok", third)
        assertEquals(
            listOf(
                "start:http://127.0.0.1:8765",
                "contacts:http://127.0.0.1:8765",
                "contacts:https://192.168.5.10:8766",
                "sms:https://192.168.5.10:8766",
            ),
            attempted,
        )
    }

    @Test
    fun routerRetriesSingleUnpairedLoopbackWithBackoffUntilTunnelRecovers() = runBlocking {
        val delays = mutableListOf<Long>()
        val retryCallbacks = mutableListOf<Pair<Int, Int>>()
        var calls = 0
        val router = TransportRouter(
            initialCandidates = listOf("http://127.0.0.1:8765"),
            backoffDelaysMs = listOf(2000L, 4000L, 8000L),
            delayFn = { ms -> delays.add(ms) },
            onRetry = { attempt, max -> retryCallbacks.add(attempt to max) },
        )

        val result = router.execute { url ->
            calls++
            assertEquals("http://127.0.0.1:8765", url)
            if (calls <= 2) {
                throw SocketTimeoutException("adb reverse stalled")
            }
            "contacts-recovered"
        }
        assertEquals("contacts-recovered", result)
        assertEquals(3, calls)
        assertEquals(listOf(2000L, 4000L), delays)
        assertEquals(listOf(1 to 3, 2 to 3), retryCallbacks)
    }

    @Test
    fun routerRediscoversChangedLanIpBeforeFallingBackToLoopback() = runBlocking {
        val attempted = mutableListOf<String>()
        val router = TransportRouter(
            initialCandidates = listOf("https://192.168.5.10:8766", "http://127.0.0.1:8765"),
            rediscoverUrl = { "https://192.168.5.42:8766" },
            backoffDelaysMs = emptyList(),
        )

        val result = router.execute { url ->
            attempted.add(url)
            if (url == "https://192.168.5.10:8766") {
                throw SocketTimeoutException("connect timed out")
            }
            "ok-new-ip"
        }
        assertEquals("ok-new-ip", result)
        assertEquals("https://192.168.5.42:8766", router.currentUrl)
        assertEquals(
            listOf("https://192.168.5.10:8766", "https://192.168.5.42:8766"),
            attempted,
        )
    }

    @Test
    fun routerFallsBackFromUnreachableLanToLoopbackWhenPreferLan() = runBlocking {
        val attempted = mutableListOf<String>()
        val router = TransportRouter(
            initialCandidates = listOf("https://192.168.5.10:8766", "http://127.0.0.1:8765"),
            rediscoverUrl = { null },
            backoffDelaysMs = emptyList(),
        )

        val result = router.execute { url ->
            attempted.add(url)
            if (url.startsWith("https://")) {
                throw EOFException("unexpected end of stream")
            }
            "ok-loopback"
        }
        assertEquals("ok-loopback", result)
        assertEquals("http://127.0.0.1:8765", router.currentUrl)
        assertEquals(
            listOf("https://192.168.5.10:8766", "http://127.0.0.1:8765"),
            attempted,
        )
    }

    @Test
    fun routerDoesNotFailOverOrRetryOnApplicationHttpError() = runBlocking {
        val attempted = mutableListOf<String>()
        val delays = mutableListOf<Long>()
        val router = TransportRouter(
            initialCandidates = listOf("http://127.0.0.1:8765", "https://192.168.5.10:8766"),
            backoffDelaysMs = listOf(2000L, 4000L),
            delayFn = { delays.add(it) },
        )

        try {
            router.execute { url ->
                attempted.add(url)
                throw HttpStatusException(423, "vault is locked", "HTTP 423: vault is locked")
            }
            fail("expected HttpStatusException to be rethrown")
        } catch (e: HttpStatusException) {
            assertEquals(423, e.statusCode)
        }
        assertEquals(listOf("http://127.0.0.1:8765"), attempted)
        assertTrue(delays.isEmpty())
    }

    @Test
    fun commitWithConflictRecoveryRecoversOnlyOnRetryWithExactDeviceId() = runBlocking {
        val router = TransportRouter(
            initialCandidates = listOf("http://127.0.0.1:8765"),
            backoffDelaysMs = listOf(1L),
            delayFn = {},
        )

        // 1. Attempt 1 drops after server committed; Attempt 2 returns 409 -> recovers matching device snapshot.
        var calls = 0
        val recovered = TransportFailover.commitWithConflictRecovery(
            router = router,
            expectedDeviceId = "c8dd2c1c",
            baselineId = "snap-base",
            commitCall = {
                calls++
                if (calls == 1) throw EOFException("response dropped after commit")
                throw HttpStatusException(409, "session already committed", "HTTP 409: session already committed")
            },
            listSnapshotsCall = {
                listOf(
                    SnapshotSummary(id = "snap-other-phone", deviceId = "OTHER999"),
                    SnapshotSummary(id = "snap-new", deviceId = "c8dd2c1c"),
                    SnapshotSummary(id = "snap-base", deviceId = "c8dd2c1c"),
                )
            },
        )
        assertEquals(SnapshotResp(id = "snap-new"), recovered)

        // 2. Attempt 1 directly returning 409 must NOT swallow the error.
        try {
            TransportFailover.commitWithConflictRecovery(
                router = router,
                expectedDeviceId = "c8dd2c1c",
                baselineId = "snap-base",
                commitCall = {
                    throw HttpStatusException(409, "session already committed", "HTTP 409: session already committed")
                },
                listSnapshotsCall = { fail("must not list snapshots on first-attempt 409"); emptyList() },
            )
            fail("expected 409 to be rethrown on first attempt")
        } catch (e: HttpStatusException) {
            assertEquals(409, e.statusCode)
        }

        // 3. Retry 409 with no matching deviceId snapshot must rethrow 409 (never return another phone's snapshot).
        var calls3 = 0
        try {
            TransportFailover.commitWithConflictRecovery(
                router = router,
                expectedDeviceId = "c8dd2c1c",
                baselineId = "snap-base",
                commitCall = {
                    calls3++
                    if (calls3 == 1) throw SocketTimeoutException("timed out")
                    throw HttpStatusException(409, "session already committed", "HTTP 409: session already committed")
                },
                listSnapshotsCall = {
                    listOf(
                        SnapshotSummary(id = "snap-other-phone", deviceId = "OTHER999"),
                        SnapshotSummary(id = "snap-base", deviceId = "c8dd2c1c"),
                    )
                },
            )
            fail("expected 409 to be rethrown when no new snapshot matches deviceId")
        } catch (e: HttpStatusException) {
            assertEquals(409, e.statusCode)
        }
    }

    @Test
    fun isLoopbackUrlAndConnectionFailureDetection() {
        assertTrue(DroidShadowClient.isLoopbackUrl("http://127.0.0.1:8765/api/v1/sessions/1/structured/contacts"))
        assertTrue(DroidShadowClient.isLoopbackUrl("http://localhost:8765/api/v1/health"))
        assertFalse(DroidShadowClient.isLoopbackUrl("https://192.168.5.10:8766/api/v1/health"))

        assertTrue(LanDiscovery.isConnectionFailure(SocketTimeoutException("Read timed out")))
        assertTrue(LanDiscovery.isConnectionFailure(EOFException("unexpected end of stream")))
        assertTrue(LanDiscovery.isConnectionFailure(SocketException("Connection reset")))
        assertTrue(LanDiscovery.isConnectionFailure(IOException("Broken pipe")))
        assertTrue(LanDiscovery.isConnectionFailure(IOException("Software caused connection abort")))
        assertFalse(LanDiscovery.isConnectionFailure(HttpStatusException(423, "locked", "HTTP 423: vault is locked")))
        assertFalse(LanDiscovery.isConnectionFailure(HttpStatusException(401, "unauth", "HTTP 401: unauthorized")))
    }
}
