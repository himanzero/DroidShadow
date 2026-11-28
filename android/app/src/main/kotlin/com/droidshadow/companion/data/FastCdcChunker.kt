package com.droidshadow.companion.data

import java.io.InputStream
import java.nio.charset.StandardCharsets
import java.security.MessageDigest

/**
 * Deterministic FastCDC content-defined chunker matching `server/internal/chunker/fastcdc.go` byte-for-byte.
 *
 * Uses a single reusable buffer bounded by [maxSize] (default 4 MiB) so large files can be streamed
 * without exhausting Android heap memory.
 */
class FastCdcChunker(
    val minSize: Int = DEFAULT_MIN_SIZE,
    val avgSize: Int = DEFAULT_AVG_SIZE,
    val maxSize: Int = DEFAULT_MAX_SIZE,
) {
    private val maskS: Long
    private val maskL: Long

    init {
        require(minSize >= GEAR_WARMUP_BYTES) {
            "chunker: min_size ($minSize) must be >= $GEAR_WARMUP_BYTES"
        }
        require(minSize < avgSize) {
            "chunker: min_size ($minSize) must be < avg_size ($avgSize)"
        }
        require(avgSize < maxSize) {
            "chunker: avg_size ($avgSize) must be < max_size ($maxSize)"
        }
        require((avgSize and (avgSize - 1)) == 0) {
            "chunker: avg_size ($avgSize) must be a power of 2"
        }

        val avgBits = Integer.numberOfTrailingZeros(avgSize)
        require(avgBits in 6..30) {
            "chunker: avg_size log2 ($avgBits) out of supported range [6, 30]"
        }

        // Normalized chunking uses tighter maskS below AvgSize and looser maskL above AvgSize.
        // Matches Go: maskS := (^uint64(0)) << (64 - (avgBits + 1)), maskL := (^uint64(0)) << (64 - (avgBits - 1)).
        maskS = (-1L) shl (64 - (avgBits + 1))
        maskL = (-1L) shl (64 - (avgBits - 1))
    }

    /**
     * Finds the next chunk boundary offset within `buf[0 until length]` (`1 <= cut <= min(length, maxSize)`).
     * Returns 0 for an empty buffer.
     */
    fun cutPoint(buf: ByteArray, length: Int = buf.size): Int {
        require(length in 0..buf.size) { "Invalid length $length for buffer size ${buf.size}" }
        if (length <= minSize) {
            return length
        }

        val maxLen = minOf(length, maxSize)
        val normalSize = minOf(maxLen, avgSize)

        var fp = 0L
        for (i in (minSize - GEAR_WARMUP_BYTES) until minSize) {
            fp = (fp shl 1) + gearTable[buf[i].toInt() and 0xFF]
        }

        for (i in minSize until normalSize) {
            fp = (fp shl 1) + gearTable[buf[i].toInt() and 0xFF]
            if ((fp and maskS) == 0L) {
                return i + 1
            }
        }

        for (i in normalSize until maxLen) {
            fp = (fp shl 1) + gearTable[buf[i].toInt() and 0xFF]
            if ((fp and maskL) == 0L) {
                return i + 1
            }
        }

        return maxLen
    }

    /**
     * Streams [input] completely and invokes [onChunk] with `(buffer, chunkLen)` for each chunk in order.
     *
     * The `buffer` passed to [onChunk] is reused across invocations and only valid during the callback;
     * callers that need to retain bytes after the callback returns must copy `buffer.copyOf(chunkLen)`.
     */
    fun split(input: InputStream, onChunk: (buf: ByteArray, length: Int) -> Unit) {
        val buf = ByteArray(maxSize)
        var n = 0
        var eof = false

        while (true) {
            while (n < buf.size && !eof) {
                val readN = input.read(buf, n, buf.size - n)
                if (readN < 0) {
                    eof = true
                } else if (readN > 0) {
                    n += readN
                }
            }

            if (n == 0) {
                return
            }

            val cut = cutPoint(buf, n)
            onChunk(buf, cut)

            val remaining = n - cut
            if (remaining > 0) {
                System.arraycopy(buf, cut, buf, 0, remaining)
            }
            n = remaining
        }
    }

    /**
     * Streams [input], computes each chunk's BLAKE3-256 hex digest as well as the whole-stream
     * BLAKE3-256 content hash, and invokes [onChunk] for each chunk.
     */
    fun splitWithHashes(
        input: InputStream,
        onChunk: (hashHex: String, buf: ByteArray, length: Int) -> Unit = { _, _, _ -> },
    ): ChunkStreamSummary {
        val fileHasher = Blake3.newHasher()
        val chunkHashes = ArrayList<String>()
        var totalBytes = 0L

        split(input) { buf, length ->
            fileHasher.update(buf, 0, length)
            val chunkHash = Blake3.hashHex(buf, 0, length)
            chunkHashes.add(chunkHash)
            totalBytes += length
            onChunk(chunkHash, buf, length)
        }

        return ChunkStreamSummary(
            chunks = chunkHashes,
            contentHash = fileHasher.digestHex(),
            totalBytes = totalBytes,
        )
    }

    data class ChunkStreamSummary(
        val chunks: List<String>,
        val contentHash: String,
        val totalBytes: Long,
    )

    companion object {
        const val DEFAULT_MIN_SIZE = 512 * 1024
        const val DEFAULT_AVG_SIZE = 1024 * 1024
        const val DEFAULT_MAX_SIZE = 4 * 1024 * 1024
        // Fixed v1 protocol seed (preserved for backward compatibility with existing vaults).
        const val GEAR_SEED = "driodshadow-fastcdc-gear-v1"
        const val GEAR_WARMUP_BYTES = 64

        internal val gearTable: LongArray = buildGearTable()

        private fun buildGearTable(): LongArray {
            val md = MessageDigest.getInstance("SHA-256")
            return LongArray(256) { i ->
                md.reset()
                val sum = md.digest("$GEAR_SEED:$i".toByteArray(StandardCharsets.UTF_8))
                ((sum[0].toLong() and 0xFFL) shl 56) or
                    ((sum[1].toLong() and 0xFFL) shl 48) or
                    ((sum[2].toLong() and 0xFFL) shl 40) or
                    ((sum[3].toLong() and 0xFFL) shl 32) or
                    ((sum[4].toLong() and 0xFFL) shl 24) or
                    ((sum[5].toLong() and 0xFFL) shl 16) or
                    ((sum[6].toLong() and 0xFFL) shl 8) or
                    (sum[7].toLong() and 0xFFL)
            }
        }
    }
}
