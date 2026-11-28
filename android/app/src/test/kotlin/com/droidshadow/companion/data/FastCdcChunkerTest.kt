package com.droidshadow.companion.data

import com.droidshadow.companion.model.ChunkPutResp
import com.droidshadow.companion.model.ChunksExistsReq
import com.droidshadow.companion.model.ChunksExistsResp
import com.droidshadow.companion.model.FileEntryReq
import com.droidshadow.companion.model.ManifestItem
import com.droidshadow.companion.model.ManifestReq
import com.droidshadow.companion.model.ManifestResp
import com.droidshadow.companion.model.SessionFilesReq
import com.droidshadow.companion.model.SessionFilesResp
import com.droidshadow.companion.model.StartSessionResp
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream
import java.nio.charset.StandardCharsets
import kotlin.io.path.createTempDirectory

class FastCdcChunkerTest {

    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
    }

    @Test
    fun blake3MatchesOfficialTestVectors() {
        assertEquals(
            "af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262",
            Blake3.hashHex(ByteArray(0)),
        )
        assertEquals(
            "6437b3ac38465133ffb63b75273a8db548c558465d79db03fd359c6cd5bd9d85",
            Blake3.hashHex("abc".toByteArray(StandardCharsets.UTF_8)),
        )
        assertEquals(
            "42214739f095a406f3fc83deb889744ac00df831c10daa55189b5d121c855af7",
            Blake3.hashHex(seqBytes(1024)),
        )
        assertEquals(
            "d00278ae47eb27b34faecf67b4fe263f82d5412916c1ffd97c8cb7fb814b8444",
            Blake3.hashHex(seqBytes(1025)),
        )
        assertEquals(
            "e776b6028c7cd22a4d0ba182a8bf62205d2ef576467e838ed6f2529b85fba24a",
            Blake3.hashHex(seqBytes(2048)),
        )
        assertEquals(
            "68d647e619a930e7b1082f74f334b0c65a315725569bdc123f0ee11881717bfe",
            Blake3.hashHex(seqBytes(65536)),
        )
        assertEquals(
            "5a8ef06db0fc4e6c27f6e4a44e333916934b860d747d8d65f56df4597f0421bf",
            Blake3.hashHex(seqBytes(70000)),
        )
    }

    @Test
    fun blake3StreamingMatchesOneShot() {
        val payload = seqBytes(70000)
        val expected = Blake3.hashHex(payload)

        val hasher = Blake3.newHasher()
        val steps = intArrayOf(1, 3, 7, 63, 64, 65, 1000, 1024, 1337, 4096)
        var pos = 0
        var stepIdx = 0
        while (pos < payload.size) {
            val take = minOf(steps[stepIdx % steps.size], payload.size - pos)
            hasher.update(payload, pos, take)
            pos += take
            stepIdx++
        }
        assertEquals(expected, hasher.digestHex())
        // Calling digestHex again should remain idempotent.
        assertEquals(expected, hasher.digestHex())
    }

    @Test
    fun gearTableMatchesGoReference() {
        assertEquals(0xba5981c322892fd3UL.toLong(), FastCdcChunker.gearTable[0])
        assertEquals(0xd219d8298e69bb90UL.toLong(), FastCdcChunker.gearTable[1])
        assertEquals(0x3447d91f845ef4ddUL.toLong(), FastCdcChunker.gearTable[255])
    }

    @Test
    fun fastCdcValidationRejectsInvalidConfigs() {
        val invalid = listOf(
            Triple(32, 1024, 4096),
            Triple(1024, 1024, 4096),
            Triple(512, 4096, 4096),
            Triple(512, 3000, 8192),
        )
        for ((minS, avgS, maxS) in invalid) {
            try {
                FastCdcChunker(minS, avgS, maxS)
                fail("Expected IllegalArgumentException for ($minS, $avgS, $maxS)")
            } catch (_: IllegalArgumentException) {
                // expected
            }
        }
    }

    @Test
    fun fastCdcSmallConfigMatchesGoByteForByte() {
        val data = xorshiftBytes(65536, 0x123456789ABCDEF0UL)
        val chunker = FastCdcChunker(minSize = 4096, avgSize = 8192, maxSize = 32768)

        val expected = listOf(
            14258 to "7bdc1d55bf5c1b7ed539be0ea545b7ecec9b1903252a28629b44a56e40cac77d",
            15518 to "ab7eea3b50ec62582ef108656770fe8ee0b4b4b97e75d53e51185a3bc55d8be0",
            8736 to "fc3080e7ade3a9fc76c23238753c7816a6be5196e3da778f7b482c70578a7291",
            8390 to "68d0d7300de1f9d1d3735f5a084ffc33065b286705fbaefdc967547b158008f4",
            15732 to "6c655d7e29f8436a29b6edecda218981a22fcd1427143fb13812a7da280f9388",
            2902 to "acd5cbd3137b6aeaca6a7e395861db9a08bf244f4a79c22a274fbbfb688e55ac",
        )

        val actual = ArrayList<Pair<Int, String>>()
        val reassembled = ByteArrayOutputStream()
        val summary = chunker.splitWithHashes(ByteArrayInputStream(data)) { hash, buf, len ->
            actual.add(len to hash)
            reassembled.write(buf, 0, len)
        }

        assertEquals("7bb3a219b9efcb115b4d3fc3a4ef8abd838fa17f9f05b0590e01ba3aeb759ad3", summary.contentHash)
        assertEquals(data.size.toLong(), summary.totalBytes)
        assertEquals(expected, actual)
        assertEquals(expected.map { it.second }, summary.chunks)
        assertTrue(data.contentEquals(reassembled.toByteArray()))

        // Verify streaming invariance with tiny 13-byte reads.
        val chunkedStream = chunker.splitWithHashes(TrickleInputStream(data, 13))
        assertEquals(summary.chunks, chunkedStream.chunks)
        assertEquals(summary.contentHash, chunkedStream.contentHash)
    }

    @Test
    fun fastCdcDefaultConfigMatchesGoByteForByte() {
        val data = xorshiftBytes(5 * 1024 * 1024 + 12345, 0xCAFEBABE12345678UL)
        val chunker = FastCdcChunker()

        val expected = listOf(
            2177755 to "8b038c18b523082b8477383ebfc8322f573294fd7be774ee22e62ec490c33b69",
            1708227 to "a704427e1b0d6d6e05a76051b65a3adb65bb11b575ed26a9bc7718991d8a25db",
            1299930 to "e0d7650bc03c623307dcd2ba7b1a256f63e2f80fe08e6e4c7bc0ad80a8cdb537",
            69313 to "df80cf6724c3ced75fd4ec942ed332af9dd509a52f6efd4d55c45f2b3c45c185",
        )

        val actual = ArrayList<Pair<Int, String>>()
        val summary = chunker.splitWithHashes(ByteArrayInputStream(data)) { hash, _, len ->
            actual.add(len to hash)
        }

        assertEquals("5f1ae770852763e42218a9efe0164ad86b84933da497c59ccc63b237d924be49", summary.contentHash)
        assertEquals(data.size.toLong(), summary.totalBytes)
        assertEquals(expected, actual)
    }

    @Test
    fun fastCdcEmptyAndSmallInputs() {
        val chunker = FastCdcChunker(minSize = 4096, avgSize = 8192, maxSize = 32768)

        val emptySummary = chunker.splitWithHashes(ByteArrayInputStream(ByteArray(0)))
        assertEquals(0, emptySummary.chunks.size)
        assertEquals(0L, emptySummary.totalBytes)
        assertEquals("af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262", emptySummary.contentHash)

        val small = seqBytes(1500)
        val smallSummary = chunker.splitWithHashes(ByteArrayInputStream(small))
        assertEquals(1, smallSummary.chunks.size)
        assertEquals(1500L, smallSummary.totalBytes)
        assertEquals(smallSummary.contentHash, smallSummary.chunks[0])
    }

    @Test
    fun fileBackupScannerFiltersExcludedDirectoriesAndHiddenFiles() {
        val tmpRoot = createTempDirectory("ds_scan_test_").toFile()
        try {
            fun touch(rel: String, content: String = "hello"): File {
                val f = File(tmpRoot, rel)
                f.parentFile?.mkdirs()
                f.writeText(content)
                return f
            }

            touch("DCIM/Camera/IMG_001.jpg", "photo-bytes")
            touch("DCIM/.thumbnails/thumb1.jpg", "ignored")
            touch("DCIM/.nomedia", "")
            touch("Pictures/Cache/temp.png", "ignored")
            touch("Pictures/cache/temp2.png", "ignored")
            touch("Pictures/.cache/temp3.png", "ignored")
            touch("Pictures/.Cache/temp4.png", "ignored")
            touch("Pictures/Vacation/beach.png", "png-data")
            touch("Documents/report.pdf", "pdf-data")
            touch("Documents/cache", "ignored-file")
            touch("Documents/Cache", "ignored-file")
            touch("Documents/.cache", "ignored-file")
            touch("Documents/.Cache", "ignored-file")
            touch("Documents/mycache.txt", "keep-me")
            touch("Download/archive.zip", "zip-data")
            touch("Android/data/com.example/files/secret.txt", "ignored")

            val scanned = FileBackupScanner.scan(
                rootDir = tmpRoot,
                relativeDirs = listOf("DCIM", "Pictures", "Documents", "Download", "Android"),
            )

            assertEquals(
                listOf(
                    "DCIM/Camera/IMG_001.jpg",
                    "Documents/mycache.txt",
                    "Documents/report.pdf",
                    "Download/archive.zip",
                    "Pictures/Vacation/beach.png",
                ),
                scanned.map { it.relativePath },
            )
            val photo = scanned.first { it.relativePath == "DCIM/Camera/IMG_001.jpg" }
            assertEquals("photo-bytes".length.toLong(), photo.size)
            assertTrue(photo.mtimeNs > 0L)
            assertEquals("0644", photo.mode)
            assertEquals(photo.relativePath, photo.toManifestItem().path)
        } finally {
            tmpRoot.deleteRecursively()
        }
    }

    @Test
    fun wireModelsMatchGoServerJsonSchema() {
        val manifestReq = ManifestReq(
            files = listOf(ManifestItem("DCIM/a.jpg", 123L, 1700000000000000000L, "0644")),
        )
        val manifestRaw = json.encodeToString(ManifestReq.serializer(), manifestReq)
        assertTrue(manifestRaw.contains("\"mtime_ns\":1700000000000000000"))

        val manifestResp = json.decodeFromString(
            ManifestResp.serializer(),
            """{"unchanged":["DCIM/old.jpg"],"need_upload":["DCIM/a.jpg"]}""",
        )
        assertEquals(listOf("DCIM/old.jpg"), manifestResp.unchanged)
        assertEquals(listOf("DCIM/a.jpg"), manifestResp.needUpload)

        val existsReq = json.encodeToString(ChunksExistsReq.serializer(), ChunksExistsReq(listOf("abc")))
        assertEquals("""{"hashes":["abc"]}""", existsReq)
        val existsResp = json.decodeFromString(ChunksExistsResp.serializer(), """{"missing":["abc"]}""")
        assertEquals(listOf("abc"), existsResp.missing)

        val putResp = json.decodeFromString(
            ChunkPutResp.serializer(),
            """{"hash":"abc","stored":true,"stored_size":10,"raw_size":20}""",
        )
        assertTrue(putResp.stored)
        assertEquals(10L, putResp.storedSize)
        assertEquals(20L, putResp.rawSize)

        val filesReq = SessionFilesReq(
            files = listOf(
                FileEntryReq(
                    path = "DCIM/a.jpg",
                    size = 123L,
                    mtimeNs = 1700000000000000000L,
                    mode = "0644",
                    chunks = listOf("0".repeat(64)),
                    contentHash = "1".repeat(64),
                ),
            ),
        )
        val filesRaw = json.encodeToString(SessionFilesReq.serializer(), filesReq)
        assertTrue(filesRaw.contains("\"content_hash\":\"${"1".repeat(64)}\""))
        val filesResp = json.decodeFromString(SessionFilesResp.serializer(), """{"recorded":1}""")
        assertEquals(1, filesResp.recorded)

        val startResp = json.decodeFromString(
            StartSessionResp.serializer(),
            """{"session_id":"s1","repo_id":"r1","baseline_id":"b1","chunker":{"min_size":524288,"avg_size":1048576,"max_size":4194304},"hash_algorithm":"blake3"}""",
        )
        assertEquals("s1", startResp.sessionId)
        assertEquals(524288, startResp.chunker.minSize)
        assertEquals("blake3", startResp.hashAlgorithm)
    }

    @Test
    fun fileBackupUploaderDeduplicatesAndRegistersOnlyChangedFiles() {
        val tmpRoot = createTempDirectory("ds_upload_test_").toFile()
        try {
            val sharedPayload = xorshiftBytes(20000, 0x1122334455667788UL)
            val uniquePayload = xorshiftBytes(15000, 0x9988776655443322UL)

            fun writeFile(rel: String, bytes: ByteArray) {
                val f = File(tmpRoot, rel)
                f.parentFile?.mkdirs()
                f.writeBytes(bytes)
            }

            writeFile("DCIM/unchanged.jpg", "same-old".toByteArray())
            writeFile("DCIM/new_a.jpg", sharedPayload)
            writeFile("Pictures/new_b.jpg", sharedPayload) // identical content -> 100% chunk dedup!
            writeFile("Documents/unique.bin", uniquePayload)
            writeFile("Download/empty.txt", ByteArray(0))

            val serverChunks = HashMap<String, ByteArray>()
            val uploadedHashes = ArrayList<String>()
            val registeredFiles = ArrayList<FileEntryReq>()
            val progressEvents = ArrayList<FileBackupUploader.FileSyncProgress>()

            val fakeTransport = object : FileBackupUploader.Transport {
                override fun sendManifest(files: List<ManifestItem>): ManifestResp {
                    val unchanged = files.filter { it.path == "DCIM/unchanged.jpg" }.map { it.path }
                    val needUpload = files.filter { it.path != "DCIM/unchanged.jpg" }.map { it.path }
                    return ManifestResp(unchanged = unchanged, needUpload = needUpload)
                }

                override fun checkChunksExist(hashes: List<String>): ChunksExistsResp {
                    val missing = hashes.filter { it !in serverChunks }
                    return ChunksExistsResp(missing = missing)
                }

                override fun uploadChunk(hash: String, bytes: ByteArray, offset: Int, length: Int): ChunkPutResp {
                    val copy = bytes.copyOfRange(offset, offset + length)
                    assertEquals(hash, Blake3.hashHex(copy))
                    serverChunks[hash] = copy
                    uploadedHashes.add(hash)
                    return ChunkPutResp(hash = hash, stored = true, storedSize = length.toLong(), rawSize = length.toLong())
                }

                override fun registerSessionFiles(files: List<FileEntryReq>): SessionFilesResp {
                    registeredFiles.addAll(files)
                    return SessionFilesResp(recorded = files.size)
                }
            }

            val result = FileBackupUploader.syncFilesWithTransport(
                transport = fakeTransport,
                rootDir = tmpRoot,
                selectedDirs = FileBackupScanner.DEFAULT_DIRECTORIES,
                chunkerConfig = com.droidshadow.companion.model.ChunkerConfig(
                    minSize = 4096,
                    avgSize = 8192,
                    maxSize = 32768,
                ),
            ) { progressEvents.add(it) }

            assertEquals(5, result.totalScanned)
            assertEquals(1, result.unchangedFiles)
            assertEquals(4, result.uploadedFiles)
            assertEquals(uploadedHashes.size, result.chunksUploaded)
            // Every uploaded chunk must be unique (Pictures/new_b.jpg reused DCIM/new_a.jpg chunks).
            assertEquals(uploadedHashes.toSet().size, uploadedHashes.size)
            assertEquals(
                (sharedPayload.size + uniquePayload.size).toLong(),
                result.bytesUploaded,
            )

            assertEquals(4, registeredFiles.size)
            val emptyEntry = registeredFiles.first { it.path == "Download/empty.txt" }
            assertEquals(0L, emptyEntry.size)
            assertTrue(emptyEntry.chunks.isEmpty())
            assertEquals(Blake3.hashHex(ByteArray(0)), emptyEntry.contentHash)

            val newA = registeredFiles.first { it.path == "DCIM/new_a.jpg" }
            val newB = registeredFiles.first { it.path == "Pictures/new_b.jpg" }
            assertEquals(newA.chunks, newB.chunks)
            assertEquals(newA.contentHash, newB.contentHash)
            assertTrue(progressEvents.isNotEmpty())
            assertEquals(4, progressEvents.last().filesDone)
        } finally {
            tmpRoot.deleteRecursively()
        }
    }

    @Test
    fun `FileBackupScanner scanAll includes all top-level dirs and applies glob excludes`() {
        val tmpRoot = createTempDirectory("ds-scan-all-").toFile()
        try {
            fun touch(rel: String, content: String) {
                val f = File(tmpRoot, rel)
                f.parentFile?.mkdirs()
                f.writeText(content)
            }
            touch("DCIM/Camera/a.jpg", "jpg")
            touch("Music/song.mp3", "mp3")
            touch("Movies/clip.mp4", "mp4")
            touch("CustomFolder/note.txt", "txt")
            touch("Download/Temp/junk.dat", "junk")
            touch("Documents/draft.tmp", "tmp")
            touch("Pictures/Cache/thumb.bin", "thumb")
            touch("Android/data/com.example/files/a.txt", "ignored")

            val scanned = FileBackupScanner.scanAll(
                rootDir = tmpRoot,
                excludes = listOf("Download/Temp", "*.tmp", "[Cc]ache", ".[Cc]ache"),
            )
            assertEquals(
                listOf("CustomFolder/note.txt", "DCIM/Camera/a.jpg", "Movies/clip.mp4", "Music/song.mp3"),
                scanned.map { it.relativePath },
            )
        } finally {
            tmpRoot.deleteRecursively()
        }
    }

    private fun seqBytes(n: Int): ByteArray = ByteArray(n) { (it % 251).toByte() }

    private fun xorshiftBytes(n: Int, seed: ULong): ByteArray {
        val out = ByteArray(n)
        var x = seed
        for (i in 0 until n) {
            x = x xor (x shl 13)
            x = x xor (x shr 7)
            x = x xor (x shl 17)
            out[i] = (x and 0xFFUL).toByte()
        }
        return out
    }

    private class TrickleInputStream(
        private val data: ByteArray,
        private val maxStep: Int,
    ) : InputStream() {
        private var pos = 0

        override fun read(): Int = if (pos < data.size) data[pos++].toInt() and 0xFF else -1

        override fun read(b: ByteArray, off: Int, len: Int): Int {
            if (pos >= data.size) return -1
            val take = minOf(len, maxStep, data.size - pos)
            System.arraycopy(data, pos, b, off, take)
            pos += take
            return take
        }
    }
}
