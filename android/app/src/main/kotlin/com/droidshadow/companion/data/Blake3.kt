package com.droidshadow.companion.data

/**
 * Dependency-free pure Kotlin implementation of BLAKE3-256 (standard 32-byte output).
 *
 * Follows the official BLAKE3 specification (v1.0) for unkeyed hashing.
 */
object Blake3 {

    const val OUT_LEN = 32
    private const val BLOCK_LEN = 64
    private const val CHUNK_LEN = 1024

    private const val CHUNK_START = 1 shl 0
    private const val CHUNK_END = 1 shl 1
    private const val PARENT = 1 shl 2
    private const val ROOT = 1 shl 3

    private val IV = intArrayOf(
        0x6A09E667,
        0xBB67AE85.toInt(),
        0x3C6EF372,
        0xA54FF53A.toInt(),
        0x510E527F,
        0x9B05688C.toInt(),
        0x1F83D9AB,
        0x5BE0CD19,
    )

    private val MSG_PERMUTATION = intArrayOf(
        2, 6, 3, 10, 7, 0, 4, 13, 1, 11, 12, 5, 9, 14, 15, 8,
    )

    private val HEX_CHARS = "0123456789abcdef".toCharArray()

    /** Returns a new streaming BLAKE3-256 hasher. */
    fun newHasher(): Hasher = Hasher()

    /** Computes the 32-byte BLAKE3-256 digest of `data[offset until offset + length]`. */
    fun hash(data: ByteArray, offset: Int = 0, length: Int = data.size - offset): ByteArray {
        val hasher = Hasher()
        hasher.update(data, offset, length)
        return hasher.digest()
    }

    /** Computes the lowercase 64-character hex BLAKE3-256 digest of `data[offset until offset + length]`. */
    fun hashHex(data: ByteArray, offset: Int = 0, length: Int = data.size - offset): String =
        toHex(hash(data, offset, length))

    /** Formats a byte array as lowercase hex. */
    fun toHex(bytes: ByteArray): String {
        val out = CharArray(bytes.size * 2)
        for (i in bytes.indices) {
            val v = bytes[i].toInt() and 0xFF
            out[i * 2] = HEX_CHARS[v ushr 4]
            out[i * 2 + 1] = HEX_CHARS[v and 0x0F]
        }
        return String(out)
    }

    private fun g(state: IntArray, a: Int, b: Int, c: Int, d: Int, mx: Int, my: Int) {
        state[a] = state[a] + state[b] + mx
        state[d] = (state[d] xor state[a]).rotateRight(16)
        state[c] = state[c] + state[d]
        state[b] = (state[b] xor state[c]).rotateRight(12)
        state[a] = state[a] + state[b] + my
        state[d] = (state[d] xor state[a]).rotateRight(8)
        state[c] = state[c] + state[d]
        state[b] = (state[b] xor state[c]).rotateRight(7)
    }

    private fun round(state: IntArray, m: IntArray) {
        // Mix the columns.
        g(state, 0, 4, 8, 12, m[0], m[1])
        g(state, 1, 5, 9, 13, m[2], m[3])
        g(state, 2, 6, 10, 14, m[4], m[5])
        g(state, 3, 7, 11, 15, m[6], m[7])
        // Mix the diagonals.
        g(state, 0, 5, 10, 15, m[8], m[9])
        g(state, 1, 6, 11, 12, m[10], m[11])
        g(state, 2, 7, 8, 13, m[12], m[13])
        g(state, 3, 4, 9, 14, m[14], m[15])
    }

    private fun permute(m: IntArray, tmp: IntArray) {
        for (i in 0 until 16) {
            tmp[i] = m[MSG_PERMUTATION[i]]
        }
        System.arraycopy(tmp, 0, m, 0, 16)
    }

    private fun compress(
        chainingValue: IntArray,
        blockWords: IntArray,
        counter: Long,
        blockLen: Int,
        flags: Int,
    ): IntArray {
        val state = IntArray(16)
        System.arraycopy(chainingValue, 0, state, 0, 8)
        state[8] = IV[0]
        state[9] = IV[1]
        state[10] = IV[2]
        state[11] = IV[3]
        state[12] = counter.toInt()
        state[13] = (counter ushr 32).toInt()
        state[14] = blockLen
        state[15] = flags

        val m = blockWords.copyOf()
        val tmp = IntArray(16)

        round(state, m) // round 1
        permute(m, tmp)
        round(state, m) // round 2
        permute(m, tmp)
        round(state, m) // round 3
        permute(m, tmp)
        round(state, m) // round 4
        permute(m, tmp)
        round(state, m) // round 5
        permute(m, tmp)
        round(state, m) // round 6
        permute(m, tmp)
        round(state, m) // round 7

        for (i in 0 until 8) {
            state[i] = state[i] xor state[i + 8]
            state[i + 8] = state[i + 8] xor chainingValue[i]
        }
        return state
    }

    private fun first8Words(state: IntArray): IntArray = state.copyOf(8)

    private fun wordsFromLittleEndianBytes(bytes: ByteArray, offset: Int, out: IntArray) {
        for (i in 0 until 16) {
            val idx = offset + i * 4
            out[i] = (bytes[idx].toInt() and 0xFF) or
                ((bytes[idx + 1].toInt() and 0xFF) shl 8) or
                ((bytes[idx + 2].toInt() and 0xFF) shl 16) or
                ((bytes[idx + 3].toInt() and 0xFF) shl 24)
        }
    }

    private fun wordsToLittleEndianBytes(words: IntArray, wordCount: Int): ByteArray {
        val out = ByteArray(wordCount * 4)
        for (i in 0 until wordCount) {
            val w = words[i]
            val idx = i * 4
            out[idx] = w.toByte()
            out[idx + 1] = (w ushr 8).toByte()
            out[idx + 2] = (w ushr 16).toByte()
            out[idx + 3] = (w ushr 24).toByte()
        }
        return out
    }

    private class Output(
        val inputChainingValue: IntArray,
        val blockWords: IntArray,
        val counter: Long,
        val blockLen: Int,
        val flags: Int,
    ) {
        fun chainingValue(): IntArray =
            first8Words(compress(inputChainingValue, blockWords, counter, blockLen, flags))

        fun rootOutputBytes(): ByteArray {
            val words = compress(inputChainingValue, blockWords, 0L, blockLen, flags or ROOT)
            return wordsToLittleEndianBytes(words, 8)
        }
    }

    private fun parentOutput(leftCv: IntArray, rightCv: IntArray, keyWords: IntArray, flags: Int): Output {
        val blockWords = IntArray(16)
        System.arraycopy(leftCv, 0, blockWords, 0, 8)
        System.arraycopy(rightCv, 0, blockWords, 8, 8)
        return Output(
            inputChainingValue = keyWords,
            blockWords = blockWords,
            counter = 0L,
            blockLen = BLOCK_LEN,
            flags = flags or PARENT,
        )
    }

    private fun parentCv(leftCv: IntArray, rightCv: IntArray, keyWords: IntArray, flags: Int): IntArray =
        parentOutput(leftCv, rightCv, keyWords, flags).chainingValue()

    private class ChunkState(
        keyWords: IntArray,
        var chunkCounter: Long,
        val flags: Int,
    ) {
        var chainingValue: IntArray = keyWords.copyOf()
        val block: ByteArray = ByteArray(BLOCK_LEN)
        var blockLen: Int = 0
        var blocksCompressed: Int = 0

        fun len(): Int = BLOCK_LEN * blocksCompressed + blockLen

        private fun startFlag(): Int = if (blocksCompressed == 0) CHUNK_START else 0

        fun update(input: ByteArray, startOffset: Int, length: Int) {
            var pos = startOffset
            var remaining = length
            val blockWords = IntArray(16)
            while (remaining > 0) {
                if (blockLen == BLOCK_LEN) {
                    wordsFromLittleEndianBytes(block, 0, blockWords)
                    chainingValue = first8Words(
                        compress(
                            chainingValue = chainingValue,
                            blockWords = blockWords,
                            counter = chunkCounter,
                            blockLen = BLOCK_LEN,
                            flags = flags or startFlag(),
                        ),
                    )
                    blocksCompressed++
                    block.fill(0)
                    blockLen = 0
                }
                val take = minOf(BLOCK_LEN - blockLen, remaining)
                System.arraycopy(input, pos, block, blockLen, take)
                blockLen += take
                pos += take
                remaining -= take
            }
        }

        fun output(): Output {
            val blockWords = IntArray(16)
            val padded = block.copyOf()
            if (blockLen < BLOCK_LEN) {
                padded.fill(0, blockLen, BLOCK_LEN)
            }
            wordsFromLittleEndianBytes(padded, 0, blockWords)
            return Output(
                inputChainingValue = chainingValue.copyOf(),
                blockWords = blockWords,
                counter = chunkCounter,
                blockLen = blockLen,
                flags = flags or startFlag() or CHUNK_END,
            )
        }
    }

    /**
     * Streaming BLAKE3-256 hasher. Call [update] any number of times and [digest] / [digestHex] to finalize.
     * Calling [digest] does not mutate internal state, so it may be called multiple times safely.
     */
    class Hasher {
        private val keyWords: IntArray = IV.copyOf()
        private val flags: Int = 0
        private var chunkState: ChunkState = ChunkState(keyWords, 0L, flags)
        private val cvStack: Array<IntArray?> = arrayOfNulls(54)
        private var cvStackLen: Int = 0

        private fun pushStack(cv: IntArray) {
            cvStack[cvStackLen++] = cv
        }

        private fun popStack(): IntArray {
            val cv = cvStack[--cvStackLen]!!
            cvStack[cvStackLen] = null
            return cv
        }

        private fun addChunkChainingValue(newCvIn: IntArray, totalChunksIn: Long) {
            var newCv = newCvIn
            var totalChunks = totalChunksIn
            while ((totalChunks and 1L) == 0L) {
                newCv = parentCv(popStack(), newCv, keyWords, flags)
                totalChunks = totalChunks ushr 1
            }
            pushStack(newCv)
        }

        fun update(input: ByteArray, offset: Int = 0, length: Int = input.size - offset) {
            require(offset >= 0 && length >= 0 && offset + length <= input.size) {
                "Invalid range: offset=$offset, length=$length, size=${input.size}"
            }
            var pos = offset
            var remaining = length
            while (remaining > 0) {
                if (chunkState.len() == CHUNK_LEN) {
                    val chunkCv = chunkState.output().chainingValue()
                    val totalChunks = chunkState.chunkCounter + 1L
                    addChunkChainingValue(chunkCv, totalChunks)
                    chunkState = ChunkState(keyWords, totalChunks, flags)
                }
                val want = CHUNK_LEN - chunkState.len()
                val take = minOf(want, remaining)
                chunkState.update(input, pos, take)
                pos += take
                remaining -= take
            }
        }

        fun digest(): ByteArray {
            var output = chunkState.output()
            var parentNodesRemaining = cvStackLen
            while (parentNodesRemaining > 0) {
                parentNodesRemaining--
                output = parentOutput(
                    leftCv = cvStack[parentNodesRemaining]!!,
                    rightCv = output.chainingValue(),
                    keyWords = keyWords,
                    flags = flags,
                )
            }
            return output.rootOutputBytes()
        }

        fun digestHex(): String = toHex(digest())
    }
}
