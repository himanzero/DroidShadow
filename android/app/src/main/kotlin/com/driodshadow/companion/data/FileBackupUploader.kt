package com.driodshadow.companion.data

import android.Manifest
import android.content.Context
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.os.Build
import android.os.Environment
import androidx.core.content.ContextCompat
import com.driodshadow.companion.model.ChunkPutResp
import com.driodshadow.companion.model.ChunkerConfig
import com.driodshadow.companion.model.ChunksExistsResp
import com.driodshadow.companion.model.FileEntryReq
import com.driodshadow.companion.model.ManifestItem
import com.driodshadow.companion.model.ManifestResp
import com.driodshadow.companion.model.SessionFilesResp
import com.driodshadow.companion.net.DriodShadowClient
import com.driodshadow.companion.net.MTLSStore
import java.io.File

/**
 * Shared incremental file backup orchestrator used by both [com.driodshadow.companion.ui.MainViewModel]
 * and [com.driodshadow.companion.sync.BackgroundSyncWorker].
 */
object FileBackupUploader {

    const val PREF_FILE_BACKUP_ENABLED = "file_backup_enabled"
    const val PREF_FILE_BACKUP_DIRS = "file_backup_dirs"

    private const val FILE_REGISTER_BATCH_SIZE = 50
    private const val CHUNK_EXISTS_BATCH_SIZE = 500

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
            DriodShadowClient.sendManifest(baseUrl, token, sessionId, files, mtlsStore)

        override fun checkChunksExist(hashes: List<String>): ChunksExistsResp =
            DriodShadowClient.checkChunksExist(baseUrl, token, hashes, mtlsStore)

        override fun uploadChunk(hash: String, bytes: ByteArray, offset: Int, length: Int): ChunkPutResp =
            DriodShadowClient.uploadChunk(baseUrl, token, hash, bytes, mtlsStore, offset, length)

        override fun registerSessionFiles(files: List<FileEntryReq>): SessionFilesResp =
            DriodShadowClient.registerSessionFiles(baseUrl, token, sessionId, files, mtlsStore)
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
     * Runs incremental file backup against the DriodShadow HTTP/mTLS server.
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

    internal fun syncFilesWithTransport(
        transport: Transport,
        rootDir: File,
        selectedDirs: List<String>,
        chunkerConfig: ChunkerConfig = ChunkerConfig(),
        excludes: List<String>? = null,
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
            val summary = entry.file.inputStream().buffered().use { input ->
                chunker.splitWithHashes(input)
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
                entry.file.inputStream().buffered().use { input ->
                    chunker.split(input) { buf, len ->
                        val hash = Blake3.hashHex(buf, 0, len)
                        if (missingSet.remove(hash)) {
                            transport.uploadChunk(hash, buf, 0, len)
                            knownServerChunks.add(hash)
                            chunksUploaded++
                            bytesUploaded += len.toLong()
                        }
                    }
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
