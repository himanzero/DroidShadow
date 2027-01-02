package com.droidshadow.companion.net

import com.droidshadow.companion.data.FileBackupUploader
import com.droidshadow.companion.model.ChunkPutResp
import com.droidshadow.companion.model.ChunksExistsResp
import com.droidshadow.companion.model.FileEntryReq
import com.droidshadow.companion.model.ManifestItem
import com.droidshadow.companion.model.ManifestResp
import com.droidshadow.companion.model.SessionFilesResp
import com.droidshadow.companion.ui.HybridEligibility
import com.droidshadow.companion.ui.HybridEligibilityEvaluator
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import java.nio.file.Files

class HybridSyncTest {

    @Test
    fun eligibilityDeclinesWithPreciseReasons() {
        assertEquals(
            HybridEligibility.Decline("companion_busy"),
            HybridEligibilityEvaluator.evaluate(
                busy = true,
                mtlsPaired = true,
                mtlsServerUrl = "https://192.168.1.5:8766",
                hardwareBound = true,
                boundHardwareId = "HW123",
                incomingHardwareId = "HW123",
                storagePermissionGranted = true,
            ),
        )
        assertEquals(
            HybridEligibility.Decline("not_paired"),
            HybridEligibilityEvaluator.evaluate(
                busy = false,
                mtlsPaired = false,
                mtlsServerUrl = "http://127.0.0.1:8765",
                hardwareBound = true,
                boundHardwareId = "HW123",
                incomingHardwareId = "HW123",
                storagePermissionGranted = true,
            ),
        )
        assertEquals(
            HybridEligibility.Decline("identity_unbound"),
            HybridEligibilityEvaluator.evaluate(
                busy = false,
                mtlsPaired = true,
                mtlsServerUrl = "https://192.168.1.5:8766",
                hardwareBound = false,
                boundHardwareId = "",
                incomingHardwareId = "HW123",
                storagePermissionGranted = true,
            ),
        )
        assertEquals(
            HybridEligibility.Decline("identity_mismatch"),
            HybridEligibilityEvaluator.evaluate(
                busy = false,
                mtlsPaired = true,
                mtlsServerUrl = "https://192.168.1.5:8766",
                hardwareBound = true,
                boundHardwareId = "HW999",
                incomingHardwareId = "HW123",
                storagePermissionGranted = true,
            ),
        )
        assertEquals(
            HybridEligibility.Decline("missing_storage_permission"),
            HybridEligibilityEvaluator.evaluate(
                busy = false,
                mtlsPaired = true,
                mtlsServerUrl = "https://192.168.1.5:8766",
                hardwareBound = true,
                boundHardwareId = "HW123",
                incomingHardwareId = "HW123",
                storagePermissionGranted = false,
            ),
        )
        assertEquals(
            HybridEligibility.Eligible,
            HybridEligibilityEvaluator.evaluate(
                busy = false,
                mtlsPaired = true,
                mtlsServerUrl = "https://192.168.1.5:8766",
                hardwareBound = true,
                boundHardwareId = "HW123",
                incomingHardwareId = "HW123",
                storagePermissionGranted = true,
            ),
        )
    }

    @Test
    fun hybridSessionIdRejectsTraversalAndMalformedInputs() {
        assertTrue(DroidShadowClient.isValidHybridSessionId("0123456789abcdef0123456789abcdef"))
        assertTrue(DroidShadowClient.isValidHybridSessionId("ABCDEF0123456789abcdef0123456789"))

        val invalid = listOf(
            "",
            "short",
            "0123456789abcdef0123456789abcde", // 31 chars
            "0123456789abcdef0123456789abcdef0", // 33 chars
            "0123456789abcdef0123456789abcdeg", // non-hex
            "../../vault/lock#",
            "../../adb/backup/cancel#",
            "0123456789abcdef?foo=bar",
            "0123456789abcdef/../../lock",
            "0123456789abcdef 0123456789abcde",
        )
        for (bad in invalid) {
            assertFalse("Expected invalid hybrid session ID to be rejected: $bad", DroidShadowClient.isValidHybridSessionId(bad))
        }
    }

    @Test
    fun sessionCanceledStatusDetectedAccurately() {
        val canceled = HttpStatusException(409, """{"error":"hybrid session is no longer active","code":"session_canceled"}""", "HTTP 409")
        assertTrue(canceled.isSessionCanceled())

        val otherConflict = HttpStatusException(409, """{"error":"session already committed"}""", "HTTP 409")
        assertFalse(otherConflict.isSessionCanceled())

        val serverErr = HttpStatusException(500, """{"error":"internal"}""", "HTTP 500")
        assertFalse(serverErr.isSessionCanceled())
    }

    @Test
    fun uploaderSkipsVanishedFilesAndAbortsOnSessionCanceled() {
        val tempDir = Files.createTempDirectory("ds-hybrid-test").toFile()
        try {
            val dcim = File(tempDir, "DCIM").apply { mkdirs() }
            val goodFile = File(dcim, "good.txt").apply { writeText("hello hybrid") }
            val vanishedFile = File(dcim, "vanished.txt").apply { writeText("gone soon") }

            val registered = ArrayList<String>()
            val transport = object : FileBackupUploader.Transport {
                override fun sendManifest(files: List<ManifestItem>): ManifestResp {
                    // Simulate vanishedFile disappearing between scan and Pass 1 read.
                    vanishedFile.delete()
                    return ManifestResp(unchanged = emptyList(), needUpload = files.map { it.path })
                }

                override fun checkChunksExist(hashes: List<String>): ChunksExistsResp =
                    ChunksExistsResp(missing = hashes)

                override fun uploadChunk(hash: String, bytes: ByteArray, offset: Int, length: Int): ChunkPutResp =
                    ChunkPutResp(hash = hash, stored = true, storedSize = length.toLong(), rawSize = length.toLong())

                override fun registerSessionFiles(files: List<FileEntryReq>): SessionFilesResp {
                    registered.addAll(files.map { it.path })
                    return SessionFilesResp(recorded = files.size)
                }
            }

            val res = FileBackupUploader.syncFilesWithTransport(
                transport = transport,
                rootDir = tempDir,
                selectedDirs = emptyList(),
                excludes = emptyList(),
                skipReadErrors = true,
            )
            assertEquals(1, res.uploadedFiles)
            assertEquals(1, res.skippedFiles)
            assertEquals(1, res.warnings.size)
            assertTrue(res.warnings[0].contains("DCIM/vanished.txt"))
            assertEquals(listOf("DCIM/good.txt"), registered)

            // Verify 409 session_canceled during chunk upload aborts immediately (not swallowed by skipReadErrors).
            val cancelingTransport = object : FileBackupUploader.Transport {
                override fun sendManifest(files: List<ManifestItem>): ManifestResp =
                    ManifestResp(unchanged = emptyList(), needUpload = files.map { it.path })

                override fun checkChunksExist(hashes: List<String>): ChunksExistsResp =
                    ChunksExistsResp(missing = hashes)

                override fun uploadChunk(hash: String, bytes: ByteArray, offset: Int, length: Int): ChunkPutResp {
                    throw HttpStatusException(409, """{"code":"session_canceled"}""", "HTTP 409")
                }

                override fun registerSessionFiles(files: List<FileEntryReq>): SessionFilesResp =
                    SessionFilesResp(recorded = files.size)
            }

            var caughtCancel = false
            try {
                FileBackupUploader.syncFilesWithTransport(
                    transport = cancelingTransport,
                    rootDir = tempDir,
                    selectedDirs = emptyList(),
                    excludes = emptyList(),
                    skipReadErrors = true,
                )
            } catch (e: HttpStatusException) {
                caughtCancel = e.isSessionCanceled()
            }
            assertTrue("Expected 409 session_canceled to propagate immediately", caughtCancel)
            assertTrue(goodFile.exists())
        } finally {
            tempDir.deleteRecursively()
        }
    }
}
