package com.driodshadow.companion.data

import com.driodshadow.companion.model.ManifestItem
import java.io.File
import java.io.IOException

/**
 * Scans selected relative directories under an external storage root (e.g. `/sdcard`)
 * for regular files to back up, excluding hidden entries, Android app data/obb dirs,
 * cache/thumbnail directories, and symlinks.
 */
object FileBackupScanner {

    val DEFAULT_DIRECTORIES: List<String> = listOf("DCIM", "Pictures", "Documents", "Download")

    private val EXCLUDED_DIR_NAMES: Set<String> = setOf(
        "cache",
        "caches",
        "thumbnails",
    )

    private val EXCLUDED_FILE_NAMES: Set<String> = setOf(
        "cache",
    )

    private val EXCLUDED_RELATIVE_PREFIXES: List<String> = listOf(
        "Android/data",
        "Android/obb",
    )

    data class ScannedFile(
        val relativePath: String,
        val file: File,
        val size: Long,
        val mtimeNs: Long,
        val mode: String = DEFAULT_FILE_MODE,
    ) {
        fun toManifestItem(): ManifestItem = ManifestItem(
            path = relativePath,
            size = size,
            mtimeNs = mtimeNs,
            mode = mode,
        )
    }

    const val DEFAULT_FILE_MODE = "0644"

    /**
     * Walks each directory in [relativeDirs] under [rootDir] and returns all eligible regular files
     * sorted deterministically by [ScannedFile.relativePath].
     */
    fun scan(
        rootDir: File,
        relativeDirs: List<String> = DEFAULT_DIRECTORIES,
    ): List<ScannedFile> {
        if (!rootDir.exists() || !rootDir.isDirectory) {
            return emptyList()
        }

        val canonicalRoot = try {
            rootDir.canonicalFile
        } catch (_: IOException) {
            return emptyList()
        }

        val results = ArrayList<ScannedFile>()
        val seenPaths = HashSet<String>()

        for (rawDir in relativeDirs) {
            val cleanRel = sanitizeRelativeDir(rawDir) ?: continue
            if (isExcludedRelativePath(cleanRel)) continue

            val startDir = File(canonicalRoot, cleanRel)
            if (!startDir.exists() || !startDir.isDirectory) continue
            if (isSymlink(startDir)) continue

            walkDirectory(
                canonicalRoot = canonicalRoot,
                currentDir = startDir,
                currentRelPath = cleanRel,
                seenPaths = seenPaths,
                out = results,
            )
        }

        results.sortBy { it.relativePath }
        return results
    }

    /**
     * Scans the entire [rootDir] tree (matching PC-side ADB scan scope) and filters entries
     * using unified Glob/path [excludes] rules.
     */
    fun scanAll(
        rootDir: File,
        excludes: List<String>,
    ): List<ScannedFile> {
        if (!rootDir.exists() || !rootDir.isDirectory) {
            return emptyList()
        }
        val canonicalRoot = runCatching { rootDir.canonicalFile }.getOrElse { return emptyList() }
        val results = ArrayList<ScannedFile>()
        val seenPaths = HashSet<String>()
        walkAll(
            canonicalRoot = canonicalRoot,
            currentDir = canonicalRoot,
            currentRelPath = "",
            excludes = excludes,
            seenPaths = seenPaths,
            out = results,
        )
        results.sortBy { it.relativePath }
        return results
    }

    private fun walkAll(
        canonicalRoot: File,
        currentDir: File,
        currentRelPath: String,
        excludes: List<String>,
        seenPaths: MutableSet<String>,
        out: MutableList<ScannedFile>,
    ) {
        val children = currentDir.listFiles() ?: return
        for (child in children) {
            val name = child.name
            if (name.isEmpty()) continue
            val childRel = if (currentRelPath.isEmpty()) name else "$currentRelPath/$name"
            if (matchesAnyExclude(childRel, excludes)) {
                continue
            }
            if (isExcludedRelativePath(childRel) || isSymlink(child)) {
                continue
            }
            if (child.isDirectory) {
                walkAll(canonicalRoot, child, childRel, excludes, seenPaths, out)
            } else if (child.isFile && child.canRead()) {
                if (!isWithinRoot(canonicalRoot, child)) {
                    continue
                }
                if (seenPaths.add(childRel)) {
                    val mtimeMs = child.lastModified()
                    out.add(
                        ScannedFile(
                            relativePath = childRel,
                            file = child,
                            size = child.length(),
                            mtimeNs = mtimeMs * 1_000_000L,
                            mode = DEFAULT_FILE_MODE,
                        ),
                    )
                }
            }
        }
    }

    /**
     * Matches [relPath] against [excludes] using the same segment/prefix/Glob semantics as
     * Go's `adb.matchesAnyExclude`.
     */
    internal fun matchesAnyExclude(relPath: String, excludes: List<String>): Boolean {
        if (excludes.isEmpty()) return false
        val slash = relPath.lastIndexOf('/')
        val base = if (slash >= 0) relPath.substring(slash + 1) else relPath
        val segments = relPath.split('/')

        for (rawPat in excludes) {
            val pat = rawPat.trim().trim('/')
            if (pat.isEmpty()) continue
            if (globMatch(pat, relPath) || globMatch(pat, base)) {
                return true
            }
            var prefix = ""
            for (seg in segments) {
                if (globMatch(pat, seg)) {
                    return true
                }
                prefix = if (prefix.isEmpty()) seg else "$prefix/$seg"
                if (globMatch(pat, prefix)) {
                    return true
                }
            }
        }
        return false
    }

    internal fun globMatch(pattern: String, target: String): Boolean {
        if (pattern == target) return true
        return matchChunk(pattern, 0, target, 0)
    }

    private fun matchChunk(pat: String, piStart: Int, str: String, siStart: Int): Boolean {
        var pi = piStart
        var si = siStart
        while (pi < pat.length) {
            when (val pc = pat[pi]) {
                '*' -> {
                    while (pi < pat.length && pat[pi] == '*') pi++
                    if (pi == pat.length) {
                        return str.indexOf('/', si) < 0
                    }
                    var k = si
                    while (k <= str.length) {
                        if (matchChunk(pat, pi, str, k)) return true
                        if (k < str.length && str[k] == '/') break
                        k++
                    }
                    return false
                }
                '?' -> {
                    if (si >= str.length || str[si] == '/') return false
                    pi++
                    si++
                }
                '[' -> {
                    if (si >= str.length || str[si] == '/') return false
                    val closeIdx = pat.indexOf(']', pi + 1)
                    if (closeIdx < 0) return false
                    val ch = str[si]
                    var matched = false
                    var negated = false
                    var i = pi + 1
                    if (i < closeIdx && (pat[i] == '^' || pat[i] == '!')) {
                        negated = true
                        i++
                    }
                    while (i < closeIdx) {
                        if (i + 2 < closeIdx && pat[i + 1] == '-') {
                            val lo = pat[i]
                            val hi = pat[i + 2]
                            if (ch in lo..hi) matched = true
                            i += 3
                        } else {
                            if (ch == pat[i]) matched = true
                            i++
                        }
                    }
                    if (negated) matched = !matched
                    if (!matched) return false
                    pi = closeIdx + 1
                    si++
                }
                '\\' -> {
                    pi++
                    if (pi >= pat.length || si >= str.length || pat[pi] != str[si]) return false
                    pi++
                    si++
                }
                else -> {
                    if (si >= str.length || pc != str[si]) return false
                    pi++
                    si++
                }
            }
        }
        return si == str.length
    }

    private fun walkDirectory(
        canonicalRoot: File,
        currentDir: File,
        currentRelPath: String,
        seenPaths: MutableSet<String>,
        out: MutableList<ScannedFile>,
    ) {
        val children = currentDir.listFiles() ?: return
        for (child in children) {
            val name = child.name
            if (name.isEmpty() || name.startsWith(".")) {
                continue
            }

            val childRel = if (currentRelPath.isEmpty()) name else "$currentRelPath/$name"
            if (isExcludedRelativePath(childRel)) {
                continue
            }
            if (isSymlink(child)) {
                continue
            }

            if (child.isDirectory) {
                if (name.lowercase() in EXCLUDED_DIR_NAMES) {
                    continue
                }
                walkDirectory(canonicalRoot, child, childRel, seenPaths, out)
            } else if (child.isFile && child.canRead()) {
                if (name.lowercase() in EXCLUDED_FILE_NAMES) {
                    continue
                }
                if (!isWithinRoot(canonicalRoot, child)) {
                    continue
                }
                if (seenPaths.add(childRel)) {
                    val mtimeMs = child.lastModified()
                    out.add(
                        ScannedFile(
                            relativePath = childRel,
                            file = child,
                            size = child.length(),
                            mtimeNs = mtimeMs * 1_000_000L,
                            mode = DEFAULT_FILE_MODE,
                        ),
                    )
                }
            }
        }
    }

    private fun sanitizeRelativeDir(raw: String): String? {
        val normalized = raw.trim().replace('\\', '/').trim('/')
        if (normalized.isEmpty()) return null
        val segments = normalized.split('/')
        for (seg in segments) {
            if (seg.isEmpty() || seg == "." || seg == ".." || seg.startsWith(".")) {
                return null
            }
            if (seg.lowercase() in EXCLUDED_DIR_NAMES) {
                return null
            }
        }
        return segments.joinToString("/")
    }

    private fun isExcludedRelativePath(relPath: String): Boolean {
        val lower = relPath.lowercase()
        for (prefix in EXCLUDED_RELATIVE_PREFIXES) {
            val lp = prefix.lowercase()
            if (lower == lp || lower.startsWith("$lp/")) {
                return true
            }
        }
        return false
    }

    private fun isSymlink(file: File): Boolean {
        return try {
            val parent = file.parentFile ?: return false
            val canonicalParent = parent.canonicalFile
            val fileInCanonicalParent = File(canonicalParent, file.name)
            fileInCanonicalParent.canonicalPath != fileInCanonicalParent.absolutePath
        } catch (_: IOException) {
            true
        }
    }

    private fun isWithinRoot(canonicalRoot: File, file: File): Boolean {
        return try {
            val rootPath = canonicalRoot.path.trimEnd(File.separatorChar) + File.separatorChar
            file.canonicalPath.startsWith(rootPath)
        } catch (_: IOException) {
            false
        }
    }
}
