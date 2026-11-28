package com.droidshadow.companion.data

import android.content.ContentProviderOperation
import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.provider.CalendarContract
import android.provider.CallLog
import android.provider.ContactsContract
import android.provider.Telephony
import com.droidshadow.companion.model.CalendarEventRecord
import com.droidshadow.companion.model.CallLogRecord
import com.droidshadow.companion.model.ContactRecord
import com.droidshadow.companion.model.DatasetKind
import com.droidshadow.companion.model.DatasetRestoreStats
import com.droidshadow.companion.model.SmsRecord
import com.droidshadow.companion.sms.DefaultSmsHelper
import java.util.TimeZone

/**
 * Idempotently restores structured personal datasets into Android ContentProviders.
 */
object ContentRestorer {

    internal fun normalizePhone(raw: String): String =
        raw.filter { it.isDigit() || it == '+' }.ifBlank { raw.trim().lowercase() }

    internal fun contactFingerprint(record: ContactRecord): String {
        val nameKey = record.displayName.trim().lowercase()
        val phoneKeys = record.phones.map(::normalizePhone).filter { it.isNotEmpty() }.sorted()
        val emailKeys = record.emails.map { it.trim().lowercase() }.filter { it.isNotEmpty() }.sorted()
        return "$nameKey|p:${phoneKeys.joinToString(",")}|e:${emailKeys.joinToString(",")}"
    }

    internal fun parseEventEntry(raw: String): Pair<Int, String> {
        val trimmed = raw.trim()
        return when {
            trimmed.startsWith("Birthday:", ignoreCase = true) ->
                ContactsContract.CommonDataKinds.Event.TYPE_BIRTHDAY to
                    trimmed.substringAfter(':').trim()
            trimmed.startsWith("Anniversary:", ignoreCase = true) ->
                ContactsContract.CommonDataKinds.Event.TYPE_ANNIVERSARY to
                    trimmed.substringAfter(':').trim()
            trimmed.startsWith("Event:", ignoreCase = true) ->
                ContactsContract.CommonDataKinds.Event.TYPE_OTHER to
                    trimmed.substringAfter(':').trim()
            else ->
                ContactsContract.CommonDataKinds.Event.TYPE_OTHER to trimmed
        }
    }

    internal fun mapSmsType(type: String): Int = when (type.trim().lowercase()) {
        "inbox" -> Telephony.Sms.MESSAGE_TYPE_INBOX
        "sent" -> Telephony.Sms.MESSAGE_TYPE_SENT
        "draft" -> Telephony.Sms.MESSAGE_TYPE_DRAFT
        "outbox" -> Telephony.Sms.MESSAGE_TYPE_OUTBOX
        else -> Telephony.Sms.MESSAGE_TYPE_INBOX
    }

    internal fun mapCallLogType(type: String): Int = when (type.trim().lowercase()) {
        "incoming" -> CallLog.Calls.INCOMING_TYPE
        "outgoing" -> CallLog.Calls.OUTGOING_TYPE
        "missed" -> CallLog.Calls.MISSED_TYPE
        "rejected" -> CallLog.Calls.REJECTED_TYPE
        "blocked" -> CallLog.Calls.BLOCKED_TYPE
        "voicemail" -> CallLog.Calls.VOICEMAIL_TYPE
        else -> CallLog.Calls.INCOMING_TYPE
    }

    fun restoreContacts(resolver: ContentResolver, records: List<ContactRecord>): DatasetRestoreStats {
        if (records.isEmpty()) {
            return DatasetRestoreStats(DatasetKind.CONTACTS)
        }
        val existingKeys = try {
            ContentExtractor.extractContacts(resolver)
                .mapTo(HashSet(), ::contactFingerprint)
        } catch (se: SecurityException) {
            return DatasetRestoreStats(DatasetKind.CONTACTS, error = se.message ?: "WRITE_CONTACTS denied")
        }

        var restored = 0
        var skipped = 0
        var failed = 0

        for (rec in records) {
            if (rec.displayName.isBlank() && rec.phones.isEmpty() && rec.emails.isEmpty()) {
                skipped++
                continue
            }
            val fp = contactFingerprint(rec)
            if (!existingKeys.add(fp)) {
                skipped++
                continue
            }

            val ops = ArrayList<ContentProviderOperation>()
            ops.add(
                ContentProviderOperation.newInsert(ContactsContract.RawContacts.CONTENT_URI)
                    .withValue(ContactsContract.RawContacts.ACCOUNT_TYPE, null)
                    .withValue(ContactsContract.RawContacts.ACCOUNT_NAME, null)
                    .build(),
            )

            if (rec.displayName.isNotBlank()) {
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.StructuredName.CONTENT_ITEM_TYPE,
                        )
                        .withValue(
                            ContactsContract.CommonDataKinds.StructuredName.DISPLAY_NAME,
                            rec.displayName.trim(),
                        )
                        .build(),
                )
            }

            for (phone in rec.phones) {
                val p = phone.trim()
                if (p.isEmpty()) continue
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.Phone.CONTENT_ITEM_TYPE,
                        )
                        .withValue(ContactsContract.CommonDataKinds.Phone.NUMBER, p)
                        .withValue(
                            ContactsContract.CommonDataKinds.Phone.TYPE,
                            ContactsContract.CommonDataKinds.Phone.TYPE_MOBILE,
                        )
                        .build(),
                )
            }

            for (email in rec.emails) {
                val e = email.trim()
                if (e.isEmpty()) continue
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.Email.CONTENT_ITEM_TYPE,
                        )
                        .withValue(ContactsContract.CommonDataKinds.Email.ADDRESS, e)
                        .withValue(
                            ContactsContract.CommonDataKinds.Email.TYPE,
                            ContactsContract.CommonDataKinds.Email.TYPE_OTHER,
                        )
                        .build(),
                )
            }

            if (rec.organization.isNotBlank() || rec.title.isNotBlank()) {
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.Organization.CONTENT_ITEM_TYPE,
                        )
                        .withValue(
                            ContactsContract.CommonDataKinds.Organization.COMPANY,
                            rec.organization.trim(),
                        )
                        .withValue(
                            ContactsContract.CommonDataKinds.Organization.TITLE,
                            rec.title.trim(),
                        )
                        .withValue(
                            ContactsContract.CommonDataKinds.Organization.TYPE,
                            ContactsContract.CommonDataKinds.Organization.TYPE_WORK,
                        )
                        .build(),
                )
            }

            if (rec.nickname.isNotBlank()) {
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.Nickname.CONTENT_ITEM_TYPE,
                        )
                        .withValue(ContactsContract.CommonDataKinds.Nickname.NAME, rec.nickname.trim())
                        .build(),
                )
            }

            for (addr in rec.addresses) {
                val a = addr.trim()
                if (a.isEmpty()) continue
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE,
                        )
                        .withValue(ContactsContract.CommonDataKinds.StructuredPostal.FORMATTED_ADDRESS, a)
                        .withValue(
                            ContactsContract.CommonDataKinds.StructuredPostal.TYPE,
                            ContactsContract.CommonDataKinds.StructuredPostal.TYPE_HOME,
                        )
                        .build(),
                )
            }

            for (site in rec.websites) {
                val s = site.trim()
                if (s.isEmpty()) continue
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.Website.CONTENT_ITEM_TYPE,
                        )
                        .withValue(ContactsContract.CommonDataKinds.Website.URL, s)
                        .build(),
                )
            }

            for (ev in rec.events) {
                val (evType, startDate) = parseEventEntry(ev)
                if (startDate.isEmpty()) continue
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.Event.CONTENT_ITEM_TYPE,
                        )
                        .withValue(ContactsContract.CommonDataKinds.Event.TYPE, evType)
                        .withValue(ContactsContract.CommonDataKinds.Event.START_DATE, startDate)
                        .build(),
                )
            }

            if (rec.note.isNotBlank()) {
                ops.add(
                    ContentProviderOperation.newInsert(ContactsContract.Data.CONTENT_URI)
                        .withValueBackReference(ContactsContract.Data.RAW_CONTACT_ID, 0)
                        .withValue(
                            ContactsContract.Data.MIMETYPE,
                            ContactsContract.CommonDataKinds.Note.CONTENT_ITEM_TYPE,
                        )
                        .withValue(ContactsContract.CommonDataKinds.Note.NOTE, rec.note.trim())
                        .build(),
                )
            }

            try {
                resolver.applyBatch(ContactsContract.AUTHORITY, ops)
                restored++
            } catch (_: SecurityException) {
                return DatasetRestoreStats(
                    DatasetKind.CONTACTS,
                    restored = restored,
                    skipped = skipped,
                    failed = failed + 1,
                    error = "WRITE_CONTACTS permission required",
                )
            } catch (_: Exception) {
                failed++
            }
        }

        return DatasetRestoreStats(DatasetKind.CONTACTS, restored = restored, skipped = skipped, failed = failed)
    }

    fun restoreCallLogs(resolver: ContentResolver, records: List<CallLogRecord>): DatasetRestoreStats {
        if (records.isEmpty()) {
            return DatasetRestoreStats(DatasetKind.CALL_LOGS)
        }

        val existing = HashSet<String>()
        try {
            resolver.query(
                CallLog.Calls.CONTENT_URI,
                arrayOf(CallLog.Calls.NUMBER, CallLog.Calls.DATE, CallLog.Calls.TYPE),
                null,
                null,
                null,
            )?.use { c ->
                val numIdx = c.getColumnIndex(CallLog.Calls.NUMBER)
                val dateIdx = c.getColumnIndex(CallLog.Calls.DATE)
                val typeIdx = c.getColumnIndex(CallLog.Calls.TYPE)
                while (c.moveToNext()) {
                    val num = if (numIdx >= 0 && !c.isNull(numIdx)) c.getString(numIdx).orEmpty() else ""
                    val dt = if (dateIdx >= 0 && !c.isNull(dateIdx)) c.getLong(dateIdx) else 0L
                    val tp = if (typeIdx >= 0 && !c.isNull(typeIdx)) c.getInt(typeIdx) else 0
                    existing.add("${normalizePhone(num)}|$dt|$tp")
                }
            }
        } catch (se: SecurityException) {
            return DatasetRestoreStats(DatasetKind.CALL_LOGS, error = se.message ?: "WRITE_CALL_LOG denied")
        }

        var restored = 0
        var skipped = 0
        var failed = 0

        for (rec in records) {
            val typeInt = mapCallLogType(rec.type)
            val key = "${normalizePhone(rec.number)}|${rec.dateMs}|$typeInt"
            if (!existing.add(key)) {
                skipped++
                continue
            }

            val cv = ContentValues().apply {
                put(CallLog.Calls.NUMBER, rec.number)
                put(CallLog.Calls.DATE, rec.dateMs)
                put(CallLog.Calls.DURATION, rec.durationSec)
                put(CallLog.Calls.TYPE, typeInt)
                if (rec.cachedName.isNotBlank()) {
                    put(CallLog.Calls.CACHED_NAME, rec.cachedName)
                }
                put(CallLog.Calls.NEW, 0)
            }
            try {
                if (resolver.insert(CallLog.Calls.CONTENT_URI, cv) != null) {
                    restored++
                } else {
                    failed++
                }
            } catch (_: SecurityException) {
                return DatasetRestoreStats(
                    DatasetKind.CALL_LOGS,
                    restored = restored,
                    skipped = skipped,
                    failed = failed + 1,
                    error = "WRITE_CALL_LOG permission required",
                )
            } catch (_: Exception) {
                failed++
            }
        }

        return DatasetRestoreStats(DatasetKind.CALL_LOGS, restored = restored, skipped = skipped, failed = failed)
    }

    fun restoreCalendar(resolver: ContentResolver, records: List<CalendarEventRecord>): DatasetRestoreStats {
        if (records.isEmpty()) {
            return DatasetRestoreStats(DatasetKind.CALENDAR)
        }

        val targetCalendarId = findWritableCalendarId(resolver)
            ?: return DatasetRestoreStats(
                DatasetKind.CALENDAR,
                error = "No writable local/synced calendar found on device (or WRITE_CALENDAR denied)",
            )

        val existing = HashSet<String>()
        try {
            resolver.query(
                CalendarContract.Events.CONTENT_URI,
                arrayOf(CalendarContract.Events.TITLE, CalendarContract.Events.DTSTART, CalendarContract.Events.DTEND),
                "${CalendarContract.Events.DELETED} = 0",
                null,
                null,
            )?.use { c ->
                val titleIdx = c.getColumnIndex(CalendarContract.Events.TITLE)
                val startIdx = c.getColumnIndex(CalendarContract.Events.DTSTART)
                val endIdx = c.getColumnIndex(CalendarContract.Events.DTEND)
                while (c.moveToNext()) {
                    val title = if (titleIdx >= 0 && !c.isNull(titleIdx)) c.getString(titleIdx).orEmpty().trim() else ""
                    val st = if (startIdx >= 0 && !c.isNull(startIdx)) c.getLong(startIdx) else 0L
                    val en = if (endIdx >= 0 && !c.isNull(endIdx)) c.getLong(endIdx) else 0L
                    existing.add("$title|$st|$en")
                }
            }
        } catch (se: SecurityException) {
            return DatasetRestoreStats(DatasetKind.CALENDAR, error = se.message ?: "WRITE_CALENDAR denied")
        }

        val tzId = TimeZone.getDefault().id
        var restored = 0
        var skipped = 0
        var failed = 0

        for (rec in records) {
            val cleanTitle = rec.title.trim()
            val safeEnd = if (rec.endMs > rec.startMs) rec.endMs else rec.startMs + 3_600_000L
            val key = "$cleanTitle|${rec.startMs}|${if (rec.rrule.isNotBlank()) 0L else safeEnd}"
            if (!existing.add(key)) {
                skipped++
                continue
            }

            val cv = ContentValues().apply {
                put(CalendarContract.Events.CALENDAR_ID, targetCalendarId)
                put(CalendarContract.Events.TITLE, cleanTitle.ifEmpty { "(Untitled)" })
                put(CalendarContract.Events.DTSTART, rec.startMs)
                put(CalendarContract.Events.ALL_DAY, if (rec.allDay) 1 else 0)
                put(CalendarContract.Events.EVENT_TIMEZONE, tzId)
                if (rec.location.isNotBlank()) {
                    put(CalendarContract.Events.EVENT_LOCATION, rec.location.trim())
                }
                if (rec.rrule.isNotBlank()) {
                    val durSec = ((safeEnd - rec.startMs).coerceAtLeast(3_600_000L) / 1000L)
                    put(CalendarContract.Events.DURATION, "PT${durSec}S")
                    put(CalendarContract.Events.RRULE, rec.rrule.trim())
                } else {
                    put(CalendarContract.Events.DTEND, safeEnd)
                }
            }

            try {
                if (resolver.insert(CalendarContract.Events.CONTENT_URI, cv) != null) {
                    restored++
                } else {
                    failed++
                }
            } catch (_: SecurityException) {
                return DatasetRestoreStats(
                    DatasetKind.CALENDAR,
                    restored = restored,
                    skipped = skipped,
                    failed = failed + 1,
                    error = "WRITE_CALENDAR permission required",
                )
            } catch (_: Exception) {
                failed++
            }
        }

        return DatasetRestoreStats(DatasetKind.CALENDAR, restored = restored, skipped = skipped, failed = failed)
    }

    private fun findWritableCalendarId(resolver: ContentResolver): Long? {
        return try {
            resolver.query(
                CalendarContract.Calendars.CONTENT_URI,
                arrayOf(CalendarContract.Calendars._ID, CalendarContract.Calendars.CALENDAR_ACCESS_LEVEL, CalendarContract.Calendars.IS_PRIMARY),
                "${CalendarContract.Calendars.CALENDAR_ACCESS_LEVEL} >= ?",
                arrayOf(CalendarContract.Calendars.CAL_ACCESS_CONTRIBUTOR.toString()),
                "${CalendarContract.Calendars.IS_PRIMARY} DESC, ${CalendarContract.Calendars._ID} ASC",
            )?.use { c ->
                val idIdx = c.getColumnIndex(CalendarContract.Calendars._ID)
                if (c.moveToFirst() && idIdx >= 0) c.getLong(idIdx) else null
            }
        } catch (_: Exception) {
            null
        }
    }

    fun restoreSms(context: Context, resolver: ContentResolver, records: List<SmsRecord>): DatasetRestoreStats {
        if (records.isEmpty()) {
            return DatasetRestoreStats(DatasetKind.SMS)
        }
        if (!DefaultSmsHelper.isDefaultSmsApp(context)) {
            return DatasetRestoreStats(
                DatasetKind.SMS,
                error = "Default SMS App role is required to write messages",
            )
        }

        val existing = HashSet<String>()
        try {
            resolver.query(
                Telephony.Sms.CONTENT_URI,
                arrayOf(Telephony.Sms.ADDRESS, Telephony.Sms.DATE, Telephony.Sms.BODY),
                null,
                null,
                null,
            )?.use { c ->
                val addrIdx = c.getColumnIndex(Telephony.Sms.ADDRESS)
                val dateIdx = c.getColumnIndex(Telephony.Sms.DATE)
                val bodyIdx = c.getColumnIndex(Telephony.Sms.BODY)
                while (c.moveToNext()) {
                    val addr = if (addrIdx >= 0 && !c.isNull(addrIdx)) c.getString(addrIdx).orEmpty() else ""
                    val dt = if (dateIdx >= 0 && !c.isNull(dateIdx)) c.getLong(dateIdx) else 0L
                    val body = if (bodyIdx >= 0 && !c.isNull(bodyIdx)) c.getString(bodyIdx).orEmpty() else ""
                    existing.add("${normalizePhone(addr)}|$dt|${body.hashCode()}")
                }
            }
        } catch (se: SecurityException) {
            return DatasetRestoreStats(DatasetKind.SMS, error = se.message ?: "SMS write access denied")
        }

        var restored = 0
        var skipped = 0
        var failed = 0

        for (rec in records) {
            val key = "${normalizePhone(rec.address)}|${rec.dateMs}|${rec.body.hashCode()}"
            if (!existing.add(key)) {
                skipped++
                continue
            }

            val cv = ContentValues().apply {
                put(Telephony.Sms.ADDRESS, rec.address)
                put(Telephony.Sms.BODY, rec.body)
                put(Telephony.Sms.DATE, rec.dateMs)
                put(Telephony.Sms.TYPE, mapSmsType(rec.type))
                put(Telephony.Sms.READ, if (rec.read) 1 else 0)
                put(Telephony.Sms.SEEN, 1)
            }
            try {
                if (resolver.insert(Telephony.Sms.CONTENT_URI, cv) != null) {
                    restored++
                } else {
                    failed++
                }
            } catch (_: Exception) {
                failed++
            }
        }

        return DatasetRestoreStats(DatasetKind.SMS, restored = restored, skipped = skipped, failed = failed)
    }
}
