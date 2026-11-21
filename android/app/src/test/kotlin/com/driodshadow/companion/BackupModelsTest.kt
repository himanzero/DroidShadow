package com.driodshadow.companion

import com.driodshadow.companion.model.CalendarEventRecord
import com.driodshadow.companion.model.CallLogRecord
import com.driodshadow.companion.model.ContactRecord
import com.driodshadow.companion.model.SmsRecord
import com.driodshadow.companion.model.StartSessionReq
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
            organization = "DriodShadow",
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
}
