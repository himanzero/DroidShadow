package com.droidshadow.companion.data

import android.Manifest
import android.content.Context
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.os.Build
import android.os.Environment
import androidx.core.content.ContextCompat
import com.droidshadow.companion.model.ChunkPutResp
import com.droidshadow.companion.model.ChunkerConfig
import com.droidshadow.companion.model.ChunksExistsResp
import com.droidshadow.companion.model.FileEntryReq
import com.droidshadow.companion.model.ManifestItem
import com.droidshadow.companion.model.ManifestResp
import com.droidshadow.companion.model.SessionFilesResp
import com.droidshadow.companion.net.DroidShadowClient
import com.droidshadow.companion.net.HttpStatusException
import com.droidshadow.companion.net.LanDiscovery
import com.droidshadow.companion.net.MTLSStore
import com.droidshadow.companion.net.TransportRouter
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import java.io.File
import java.io.IOException

/**
 * Shared incremental file backup orchestrator used by both [com.droidshadow.companion.ui.MainViewModel]
 * and [com.droidshadow.companion.sync.BackgroundSyncWorker].
 */
object FileBackupUploader {

    const val PREF_FILE_BACKUP_ENABLED = "file_backup_enabled"
    const val PREF_FILE_BACKUP_DIRS = "file_backup_dirs"

    private const val FILE_REGISTER_BATCH_SIZE = 50
    private const val CHUNK_EXISTS_BATCH_SIZE = 500
    private const val MAX_WARNINGS = 200

    data class FileSyncProgress(
        val filesDone: Int,
        val filesTotal: Int,
        val unchangedFiles: Int,
        val chunksUploaded: Int,
        val bytesUploaded: Long,
        val currentPath: String,
    )

    data class FileSyncResult(
        val totalScanned: Int,
        val unchangedFiles: Int,
        val uploadedFiles: Int,
        val chunksUploaded: Int,
        val bytesUploaded: Long,
        val skippedFiles: Int = 0,
        val warnings: List<String> = emptyList(),
    )

    /**
     * Abstraction over the chunk/manifest HTTP endpoints so incremental upload logic can be
     * unit-tested without live network sockets.
     */
    interface Transport {
        fun sendManifest(files: List<ManifestItem>): ManifestResp
        fun checkChunksExist(hashes: List<String>): ChunksExistsResp
        fun uploadChunk(hash: String, bytes: ByteArray, offset: Int, length: Int): ChunkPutResp
        fun registerSessionFiles(files: List<FileEntryReq>): SessionFilesResp
    }

    private class HttpTransport(
        private val baseUrl: String,
        private val token: String,
        private val sessionId: String,
        private val mtlsStore: MTLSStore?,
    ) : Transport {
        override fun sendManifest(files: List<ManifestItem>): ManifestResp =
            DroidShadowClient.sendManifest(baseUrl, token, sessionId, files, mtlsStore)

        override fun checkChunksExist(hashes: List<String>): ChunksExistsResp =
            DroidShadowClient.checkChunksExist(baseUrl, token, hashes, mtlsStore)

        override fun uploadChunk(hash: String, bytes: ByteArray, offset: Int, length: Int): ChunkPutResp =
            DroidShadowClient.uploadChunk(baseUrl, token, hash, bytes, mtlsStore, offset, length)

        override fun registerSessionFiles(files: List<FileEntryReq>): SessionFilesResp =
            DroidShadowClient.registerSessionFiles(baseUrl, token, sessionId, files, mtlsStore)
    }

    private class RouterTransport(
        private val router: TransportRouter,
        private val token: String,
        private val sessionId: String,
        private val mtlsStore: MTLSStore?,
    ) : Transport {
        override fun sendManifest(files: List<ManifestItem>): ManifestResp = runBlocking {
            router.execute { targetUrl ->
                DroidShadowClient.sendManifest(targetUrl, token, sessionId, files, mtlsStore)
            }
        }

        override fun checkChunksExist(hashes: List<String>): ChunksExistsResp = runBlocking {
            router.execute { targetUrl ->
                DroidShadowClient.checkChunksExist(targetUrl, token, hashes, mtlsStore)
            }
        }

        override fun uploadChunk(hash: String, bytes: ByteArray, offset: Int, length: Int): ChunkPutResp = runBlocking {
            router.execute { targetUrl ->
                DroidShadowClient.uploadChunk(targetUrl, token, hash, bytes, mtlsStore, offset, length)
            }
        }

        override fun registerSessionFiles(files: List<FileEntryReq>): SessionFilesResp = runBlocking {
            router.execute { targetUrl ->
                DroidShadowClient.registerSessionFiles(targetUrl, token, sessionId, files, mtlsStore)
            }
        }
    }

    fun hasStoragePermission(context: Context): Boolean {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            Environment.isExternalStorageManager()
        } else {
            ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.READ_EXTERNAL_STORAGE,
            ) == PackageManager.PERMISSION_GRANTED
        }
    }

    fun isFileBackupEnabled(prefs: SharedPreferences): Boolean =
        prefs.getBoolean(PREF_FILE_BACKUP_ENABLED, false)

    fun setFileBackupEnabled(prefs: SharedPreferences, enabled: Boolean) {
        prefs.edit().putBoolean(PREF_FILE_BACKUP_ENABLED, enabled).apply()
    }

    fun getSelectedDirs(prefs: SharedPreferences): Set<String> {
        val raw = prefs.getString(PREF_FILE_BACKUP_DIRS, null)
            ?: return FileBackupScanner.DEFAULT_DIRECTORIES.toSet()
        if (raw.isBlank()) return emptySet()
        val allowed = FileBackupScanner.DEFAULT_DIRECTORIES.toSet()
        return raw.split(',')
            .map { it.trim() }
            .filter { it in allowed }
            .toSet()
    }

    fun setSelectedDirs(prefs: SharedPreferences, dirs: Set<String>) {
        val ordered = FileBackupScanner.DEFAULT_DIRECTORIES.filter { it in dirs }
        prefs.edit().putString(PREF_FILE_BACKUP_DIRS, ordered.joinToString(",")).apply()
    }

    /**
     * Runs incremental file backup against the DroidShadow HTTP/mTLS server.
     */
    fun syncFiles(
        baseUrl: String,
        token: String,
        sessionId: String,
        mtlsStore: MTLSStore?,
        rootDir: File,
        selectedDirs: List<String>,
        chunkerConfig: ChunkerConfig = ChunkerConfig(),
        excludes: List<String>? = null,
        onProgress: (FileSyncProgress) -> Unit = {},
    ): FileSyncResult {
        val transport = HttpTransport(baseUrl, token, sessionId, mtlsStore)
        return syncFilesWithTransport(
            transport = transport,
            rootDir = rootDir,
            selectedDirs = selectedDirs,
            chunkerConfig = chunkerConfig,
            excludes = excludes,
            onProgress = onProgress,
        )
    }

    /**
     * Runs incremental file backup using a [TransportRouter] (with mDNS rediscovery & bounded
     * retry) and optional per-file local read-error tolerance for Stage 1.6 hybrid sync.
     */
    fun syncFilesWithRouter(
        router: TransportRouter,
        token: String,
        sessionId: String,
        mtlsStore: MTLSStore?,
        rootDir: File,
        selectedDirs: List<String>,
        chunkerConfig: ChunkerConfig = ChunkerConfig(),
        excludes: List<String>? = null,
        skipReadErrors: Boolean = false,
        onProgress: (FileSyncProgress) -> Unit = {},
    ): FileSyncResult {
        val transport = RouterTransport(router, token, sessionId, mtlsStore)
        return syncFilesWithTransport(
            transport = transport,
            rootDir = rootDir,
            selectedDirs = selectedDirs,
            chunkerConfig = chunkerConfig,
            excludes = excludes,
            skipReadErrors = skipReadErrors,
            onProgress = onProgress,
        )
    }

    internal fun syncFilesWithTransport(
        transport: Transport,
        rootDir: File,
        selectedDirs: List<String>,
        chunkerConfig: ChunkerConfig = ChunkerConfig(),
        excludes: List<String>? = null,
        skipReadErrors: Boolean = false,
        onProgress: (FileSyncProgress) -> Unit = {},
    ): FileSyncResult {
        val scanned = if (excludes != null) {
            FileBackupScanner.scanAll(rootDir, excludes)
        } else {
            FileBackupScanner.scan(rootDir, selectedDirs)
        }
        if (scanned.isEmpty()) {
            return FileSyncResult(
                totalScanned = 0,
                unchangedFiles = 0,
                uploadedFiles = 0,
                chunksUploaded = 0,
                bytesUploaded = 0L,
            )
        }

        val manifestResp = transport.sendManifest(scanned.map { it.toManifestItem() })
        val needUploadSet = manifestResp.needUpload.toHashSet()
        val filesToUpload = scanned.filter { it.relativePath in needUploadSet }
        val unchangedCount = manifestResp.unchanged.size

        if (filesToUpload.isEmpty()) {
            onProgress(
                FileSyncProgress(
                    filesDone = 0,
                    filesTotal = 0,
                    unchangedFiles = unchangedCount,
                    chunksUploaded = 0,
                    bytesUploaded = 0L,
                    currentPath = "",
                ),
            )
            return FileSyncResult(
                totalScanned = scanned.size,
                unchangedFiles = unchangedCount,
                uploadedFiles = 0,
                chunksUploaded = 0,
                bytesUploaded = 0L,
            )
        }

        val chunker = buildChunker(chunkerConfig)
        val knownServerChunks = HashSet<String>()
        val pendingEntries = ArrayList<FileEntryReq>(FILE_REGISTER_BATCH_SIZE)

        var filesDone = 0
        var chunksUploaded = 0
        var bytesUploaded = 0L
        var skippedFiles = 0
        val warnings = ArrayList<String>()

        fun recordSkipped(relPath: String, err: Throwable) {
            skippedFiles++
            if (warnings.size < MAX_WARNINGS) {
                warnings.add("skipped $relPath: ${err.message ?: err.javaClass.simpleName}")
            }
        }

        for (entry in filesToUpload) {
            onProgress(
                FileSyncProgress(
                    filesDone = filesDone,
                    filesTotal = filesToUpload.size,
                    unchangedFiles = unchangedCount,
                    chunksUploaded = chunksUploaded,
                    bytesUploaded = bytesUploaded,
                    currentPath = entry.relativePath,
                ),
            )

            // Pass 1: stream file to compute chunk hashes + whole-file content hash.
            val summary = try {
                entry.file.inputStream().buffered().use { input ->
                    chunker.splitWithHashes(input)
                }
            } catch (e: Exception) {
                if (skipReadErrors && (e is IOException || e is SecurityException)) {
                    recordSkipped(entry.relativePath, e)
                    continue
                }
                throw e
            }

            // Determine which unique chunks are not yet known to exist on the server.
            val toQuery = summary.chunks
                .asSequence()
                .distinct()
                .filter { it !in knownServerChunks }
                .toList()

            val missingSet = HashSet<String>()
            if (toQuery.isNotEmpty()) {
                for (batch in toQuery.chunked(CHUNK_EXISTS_BATCH_SIZE)) {
                    val existsResp = transport.checkChunksExist(batch)
                    val batchMissing = existsResp.missing.map { it.lowercase() }.toHashSet()
                    missingSet.addAll(batchMissing)
                    for (h in batch) {
                        if (h !in batchMissing) {
                            knownServerChunks.add(h)
                        }
                    }
                }
            }

            // Pass 2 (only if at least one chunk is missing): stream again and upload missing chunks.
            if (missingSet.isNotEmpty()) {
                var skippedInPass2 = false
                var uploadErr: Throwable? = null
                try {
                    entry.file.inputStream().buffered().use { input ->
                        chunker.split(input) { buf, len ->
                            val hash = Blake3.hashHex(buf, 0, len)
                            if (missingSet.remove(hash)) {
                                try {
                                    transport.uploadChunk(hash, buf, 0, len)
                                } catch (t: Throwable) {
                                    uploadErr = t
                                    throw t
                                }
                                knownServerChunks.add(hash)
                                chunksUploaded++
                                bytesUploaded += len.toLong()
                            }
                        }
                    }
                } catch (e: Throwable) {
                    val networkOrHttp = uploadErr
                    if (networkOrHttp != null || e is HttpStatusException || e is CancellationException || LanDiscovery.isConnectionFailure(e)) {
                        throw (networkOrHttp ?: e)
                    }
                    if (skipReadErrors && (e is IOException || e is SecurityException)) {
                        recordSkipped(entry.relativePath, e)
                        skippedInPass2 = true
                    } else {
                        throw e
                    }
                }
                if (skippedInPass2) {
                    continue
                }
            }

            pendingEntries.add(
                FileEntryReq(
                    path = entry.relativePath,
                    size = summary.totalBytes,
                    mtimeNs = entry.mtimeNs,
                    mode = entry.mode,
                    chunks = summary.chunks,
                    contentHash = summary.contentHash,
                ),
            )

            if (pendingEntries.size >= FILE_REGISTER_BATCH_SIZE) {
                transport.registerSessionFiles(pendingEntries.toList())
                pendingEntries.clear()
            }

            filesDone++
            onProgress(
                FileSyncProgress(
                    filesDone = filesDone,
                    filesTotal = filesToUpload.size,
                    unchangedFiles = unchangedCount,
                    chunksUploaded = chunksUploaded,
                    bytesUploaded = bytesUploaded,
                    currentPath = entry.relativePath,
                ),
            )
        }

        if (pendingEntries.isNotEmpty()) {
            transport.registerSessionFiles(pendingEntries.toList())
            pendingEntries.clear()
        }

        return FileSyncResult(
            totalScanned = scanned.size,
            unchangedFiles = unchangedCount,
            uploadedFiles = filesDone,
            chunksUploaded = chunksUploaded,
            bytesUploaded = bytesUploaded,
            skippedFiles = skippedFiles,
            warnings = warnings,
        )
    }

    private fun buildChunker(cfg: ChunkerConfig): FastCdcChunker {
        return runCatching {
            FastCdcChunker(
                minSize = cfg.minSize,
                avgSize = cfg.avgSize,
                maxSize = cfg.maxSize,
            )
        }.getOrElse {
            FastCdcChunker()
        }
    }
}
