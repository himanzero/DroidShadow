package com.droidshadow.companion

import com.droidshadow.companion.model.AdbExcludesPutReq
import com.droidshadow.companion.model.AdbExcludesResp
import com.droidshadow.companion.model.AdbPrefsPutReq
import com.droidshadow.companion.model.AdbPrefsResp
import com.droidshadow.companion.model.CalendarEventRecord
import com.droidshadow.companion.model.CallLogRecord
import com.droidshadow.companion.model.ContactRecord
import com.droidshadow.companion.model.SmsRecord
import com.droidshadow.companion.model.StartSessionReq
import com.droidshadow.companion.model.TriggerPcAdbBackupReq
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BackupModelsTest {

    private val json = Json { encodeDefaults = true }

    @Test
    fun contactRecordSerializesWithExpectedSnakeCaseKeys() {
        val rec = ContactRecord(
            id = "7",
            displayName = "Alice",
            phones = listOf("+8613800138000"),
            emails = listOf("alice@example.com"),
            organization = "DroidShadow",
        )
        val raw = json.encodeToString(ContactRecord.serializer(), rec)
        assertTrue(raw.contains("\"display_name\":\"Alice\""))
        val decoded = json.decodeFromString(ContactRecord.serializer(), raw)
        assertEquals(rec, decoded)
    }

    @Test
    fun smsCallLogAndCalendarRoundTrip() {
        val sms = SmsRecord("1", 2L, "10086", "Hello", 1795183200000L, "inbox", true)
        val call = CallLogRecord("3", "10086", "Carrier", "incoming", 1795183200000L, 45L)
        val event = CalendarEventRecord("9", "Work", "Sync", "Room A", 1000L, 2000L, false, "")
        val req = StartSessionReq("oppo-pgem10", "OPPO Find X6 Pro", "14")

        assertTrue(json.encodeToString(SmsRecord.serializer(), sms).contains("\"date_ms\":1795183200000"))
        assertTrue(json.encodeToString(CallLogRecord.serializer(), call).contains("\"duration_sec\":45"))
        assertTrue(json.encodeToString(CalendarEventRecord.serializer(), event).contains("\"all_day\":false"))
        assertTrue(json.encodeToString(StartSessionReq.serializer(), req).contains("\"device_model\":\"OPPO Find X6 Pro\""))
    }

    @Test
    fun adbExcludesAndTriggerBackupSerializeWithExpectedKeys() {
        val respJson = """{"serial":"abc123","exists":true,"excludes":[".thumbnails","*.tmp"],"updated_at":1795183200000}"""
        val resp = Json { ignoreUnknownKeys = true }.decodeFromString(AdbExcludesResp.serializer(), respJson)
        assertEquals("abc123", resp.serial)
        assertTrue(resp.exists)
        assertEquals(listOf(".thumbnails", "*.tmp"), resp.excludes)
        assertEquals(1795183200000L, resp.updatedAt)

        val putRaw = json.encodeToString(
            AdbExcludesPutReq.serializer(),
            AdbExcludesPutReq(excludes = listOf("DCIM/.thumbnails"), updatedAt = 12345L),
        )
        assertTrue(putRaw.contains("\"updated_at\":12345"))
        assertTrue(putRaw.contains("\"excludes\":[\"DCIM/.thumbnails\"]"))

        val trigRaw = json.encodeToString(
            TriggerPcAdbBackupReq.serializer(),
            TriggerPcAdbBackupReq(
                includeCompanion = false,
                deviceId = "dev-1",
                excludes = listOf("*.tmp"),
                captureHomescreen = true,
            ),
        )
        assertTrue(trigRaw.contains("\"include_companion\":false"))
        assertTrue(trigRaw.contains("\"device_id\":\"dev-1\""))
        assertTrue(trigRaw.contains("\"excludes\":[\"*.tmp\"]"))
        assertTrue(trigRaw.contains("\"capture_homescreen\":true"))

        val prefsRespJson = """{"serial":"abc123","exists":true,"capture_homescreen":true,"updated_at":1795183200001}"""
        val prefsResp = Json { ignoreUnknownKeys = true }.decodeFromString(AdbPrefsResp.serializer(), prefsRespJson)
        assertEquals("abc123", prefsResp.serial)
        assertTrue(prefsResp.exists)
        assertTrue(prefsResp.captureHomescreen)
        assertEquals(1795183200001L, prefsResp.updatedAt)

        val prefsPutRaw = json.encodeToString(
            AdbPrefsPutReq.serializer(),
            AdbPrefsPutReq(captureHomescreen = false, updatedAt = 54321L),
        )
        assertTrue(prefsPutRaw.contains("\"capture_homescreen\":false"))
        assertTrue(prefsPutRaw.contains("\"updated_at\":54321"))
    }
}
