package com.droidshadow.companion.data

import java.io.File
import kotlin.io.path.createTempDirectory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AdbPrefsStoreTest {

    @Test
    fun saveLoadAndSaveIfNewerRespectTimestamps() {
        val dir = createTempDirectory("adb-prefs-test").toFile()
        try {
            val file = File(dir, "adb_prefs.json")

            val initial = AdbPrefsStore.loadFromFile(file)
            assertFalse(initial.capture_homescreen)
            assertEquals(0L, initial.updated_at)

            assertTrue(AdbPrefsStore.saveIfNewerToFile(file, true, 1000L))
            val saved = AdbPrefsStore.loadFromFile(file)
            assertTrue(saved.capture_homescreen)
            assertEquals(1000L, saved.updated_at)

            // Equal or older timestamps must not overwrite newer state.
            assertFalse(AdbPrefsStore.saveIfNewerToFile(file, false, 1000L))
            assertFalse(AdbPrefsStore.saveIfNewerToFile(file, false, 999L))
            assertTrue(AdbPrefsStore.loadFromFile(file).capture_homescreen)

            // Newer timestamp overwrites cleanly.
            assertTrue(AdbPrefsStore.saveIfNewerToFile(file, false, 2000L))
            val updated = AdbPrefsStore.loadFromFile(file)
            assertFalse(updated.capture_homescreen)
            assertEquals(2000L, updated.updated_at)
        } finally {
            dir.deleteRecursively()
        }
    }
}
