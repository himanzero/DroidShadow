package com.droidshadow.companion.data

import android.content.Context
import java.io.File
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

@Serializable
data class ExcludesConfig(
    val excludes: List<String> = ExcludesStore.DEFAULT_EXCLUDES,
    val updated_at: Long = 0L,
)

/**
 * Persists unified scan exclude rules at `/sdcard/Android/data/<pkg>/files/excludes.json`
 * so both the Companion app and PC-side ADB can read/synchronize timestamps cleanly.
 */
object ExcludesStore {

    val DEFAULT_EXCLUDES: List<String> = listOf(
        ".thumbnails",
        "DCIM/.thumbnails",
        "*.tmp",
        ".[Cc]ache",
        "[Cc]ache",
    )

    private const val FILE_NAME = "excludes.json"

    private val json = Json {
        ignoreUnknownKeys = true
        prettyPrint = true
        encodeDefaults = true
    }

    fun configFile(context: Context): File? {
        val dir = context.getExternalFilesDir(null) ?: return null
        return File(dir, FILE_NAME)
    }

    @Synchronized
    fun load(context: Context): ExcludesConfig {
        val file = configFile(context) ?: return ExcludesConfig()
        if (!file.isFile) {
            return ExcludesConfig()
        }
        return runCatching {
            val parsed = json.decodeFromString<ExcludesConfig>(file.readText(Charsets.UTF_8))
            ExcludesConfig(
                excludes = sanitize(parsed.excludes),
                updated_at = parsed.updated_at,
            )
        }.getOrElse {
            ExcludesConfig()
        }
    }

    @Synchronized
    fun save(context: Context, excludes: List<String>, updatedAt: Long): Boolean {
        val file = configFile(context) ?: return false
        return runCatching {
            file.parentFile?.mkdirs()
            val cfg = ExcludesConfig(
                excludes = sanitize(excludes),
                updated_at = updatedAt,
            )
            val tmp = File(file.parentFile, ".excludes.json.tmp")
            tmp.writeText(json.encodeToString(cfg), Charsets.UTF_8)
            if (!tmp.renameTo(file)) {
                file.writeText(json.encodeToString(cfg), Charsets.UTF_8)
                tmp.delete()
            }
            true
        }.getOrDefault(false)
    }

    @Synchronized
    fun saveIfNewer(context: Context, excludes: List<String>, updatedAt: Long): Boolean {
        val file = configFile(context)
        if (file != null && file.isFile) {
            val cur = load(context)
            if (updatedAt <= cur.updated_at) {
                return false
            }
        }
        return save(context, excludes, updatedAt)
    }

    fun sanitize(raw: List<String>): List<String> {
        val seen = LinkedHashSet<String>()
        for (item in raw) {
            var p = item.trim().replace('\\', '/')
            if (p.startsWith("/sdcard/")) {
                p = p.removePrefix("/sdcard/")
            }
            p = p.trim('/')
            if (p.isEmpty() || p.split('/').any { it == ".." }) {
                continue
            }
            seen.add(p)
        }
        return seen.toList()
    }
}
