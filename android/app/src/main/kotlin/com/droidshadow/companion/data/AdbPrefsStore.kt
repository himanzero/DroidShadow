package com.droidshadow.companion.data

import android.content.Context
import java.io.File
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

@Serializable
data class AdbPrefsConfig(
    val capture_homescreen: Boolean = false,
    val updated_at: Long = 0L,
)

/**
 * Persists unified ADB backup preferences at `/sdcard/Android/data/<pkg>/files/adb_prefs.json`
 * so both the Companion app and PC-side ADB can read/synchronize timestamps cleanly.
 */
object AdbPrefsStore {

    private const val FILE_NAME = "adb_prefs.json"

    private val json = Json {
        ignoreUnknownKeys = true
        prettyPrint = true
        encodeDefaults = true
    }

    private val _updates = MutableStateFlow<AdbPrefsConfig?>(null)
    val updates: StateFlow<AdbPrefsConfig?> = _updates.asStateFlow()

    fun configFile(context: Context): File? {
        val dir = context.getExternalFilesDir(null) ?: return null
        return File(dir, FILE_NAME)
    }

    @Synchronized
    fun load(context: Context): AdbPrefsConfig {
        val file = configFile(context) ?: return AdbPrefsConfig()
        return loadFromFile(file)
    }

    @Synchronized
    fun save(context: Context, captureHomescreen: Boolean, updatedAt: Long): Boolean {
        val file = configFile(context) ?: return false
        val ok = saveToFile(file, captureHomescreen, updatedAt)
        if (ok) {
            _updates.value = AdbPrefsConfig(
                capture_homescreen = captureHomescreen,
                updated_at = updatedAt,
            )
        }
        return ok
    }

    @Synchronized
    fun saveIfNewer(context: Context, captureHomescreen: Boolean, updatedAt: Long): Boolean {
        val file = configFile(context) ?: return false
        if (file.isFile) {
            val cur = loadFromFile(file)
            if (updatedAt <= cur.updated_at) {
                return false
            }
        }
        return save(context, captureHomescreen, updatedAt)
    }

    internal fun loadFromFile(file: File): AdbPrefsConfig {
        if (!file.isFile) {
            return AdbPrefsConfig()
        }
        return runCatching {
            json.decodeFromString<AdbPrefsConfig>(file.readText(Charsets.UTF_8))
        }.getOrElse {
            AdbPrefsConfig()
        }
    }

    internal fun saveToFile(file: File, captureHomescreen: Boolean, updatedAt: Long): Boolean {
        return runCatching {
            file.parentFile?.mkdirs()
            val cfg = AdbPrefsConfig(
                capture_homescreen = captureHomescreen,
                updated_at = updatedAt,
            )
            val encoded = json.encodeToString(cfg)
            val tmp = File(file.parentFile, ".adb_prefs.json.tmp")
            tmp.writeText(encoded, Charsets.UTF_8)
            if (!tmp.renameTo(file)) {
                file.writeText(encoded, Charsets.UTF_8)
                tmp.delete()
            }
            true
        }.getOrDefault(false)
    }

    internal fun saveIfNewerToFile(file: File, captureHomescreen: Boolean, updatedAt: Long): Boolean {
        if (file.isFile) {
            val cur = loadFromFile(file)
            if (updatedAt <= cur.updated_at) {
                return false
            }
        }
        return saveToFile(file, captureHomescreen, updatedAt)
    }
}
