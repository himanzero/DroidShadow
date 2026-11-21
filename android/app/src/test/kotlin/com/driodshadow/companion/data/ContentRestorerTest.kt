package com.driodshadow.companion.data

import android.provider.CallLog
import android.provider.ContactsContract
import android.provider.Telephony
import com.driodshadow.companion.model.ContactRecord
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test

class ContentRestorerTest {

    @Test
    fun `contactFingerprint deduplicates identically regardless of phone formatting`() {
        val a = ContactRecord(
            id = "1",
            displayName = "Alice",
            phones = listOf("138-0013-8000", "010-8888-9999"),
            emails = listOf("Alice@Example.com"),
        )
        val b = ContactRecord(
            id = "99",
            displayName = " alice ",
            phones = listOf("01088889999", "138 0013 8000"),
            emails = listOf("alice@example.com"),
        )
        val c = ContactRecord(
            id = "2",
            displayName = "Bob",
            phones = listOf("13800138000"),
        )

        assertEquals(ContentRestorer.contactFingerprint(a), ContentRestorer.contactFingerprint(b))
        assertNotEquals(ContentRestorer.contactFingerprint(a), ContentRestorer.contactFingerprint(c))
    }

    @Test
    fun `parseEventEntry extracts event types cleanly`() {
        assertEquals(
            ContactsContract.CommonDataKinds.Event.TYPE_BIRTHDAY to "1995-05-18",
            ContentRestorer.parseEventEntry("Birthday: 1995-05-18"),
        )
        assertEquals(
            ContactsContract.CommonDataKinds.Event.TYPE_ANNIVERSARY to "2020-10-01",
            ContentRestorer.parseEventEntry("Anniversary: 2020-10-01"),
        )
        assertEquals(
            ContactsContract.CommonDataKinds.Event.TYPE_OTHER to "2026-01-01",
            ContentRestorer.parseEventEntry("Event: 2026-01-01"),
        )
    }

    @Test
    fun `sms and call log type mappings handle all supported labels`() {
        assertEquals(Telephony.Sms.MESSAGE_TYPE_INBOX, ContentRestorer.mapSmsType("inbox"))
        assertEquals(Telephony.Sms.MESSAGE_TYPE_SENT, ContentRestorer.mapSmsType("SENT"))
        assertEquals(Telephony.Sms.MESSAGE_TYPE_DRAFT, ContentRestorer.mapSmsType("draft"))
        assertEquals(Telephony.Sms.MESSAGE_TYPE_OUTBOX, ContentRestorer.mapSmsType("outbox"))
        assertEquals(Telephony.Sms.MESSAGE_TYPE_INBOX, ContentRestorer.mapSmsType("unknown"))

        assertEquals(CallLog.Calls.INCOMING_TYPE, ContentRestorer.mapCallLogType("incoming"))
        assertEquals(CallLog.Calls.OUTGOING_TYPE, ContentRestorer.mapCallLogType("outgoing"))
        assertEquals(CallLog.Calls.MISSED_TYPE, ContentRestorer.mapCallLogType("missed"))
        assertEquals(CallLog.Calls.REJECTED_TYPE, ContentRestorer.mapCallLogType("rejected"))
        assertEquals(CallLog.Calls.BLOCKED_TYPE, ContentRestorer.mapCallLogType("blocked"))
        assertEquals(CallLog.Calls.VOICEMAIL_TYPE, ContentRestorer.mapCallLogType("voicemail"))
    }
}
