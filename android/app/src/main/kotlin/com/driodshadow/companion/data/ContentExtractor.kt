package com.driodshadow.companion.data

import android.content.ContentResolver
import android.database.Cursor
import android.os.Build
import android.provider.CalendarContract
import android.provider.CallLog
import android.provider.ContactsContract
import android.provider.Telephony
import com.driodshadow.companion.model.CalendarEventRecord
import com.driodshadow.companion.model.CallLogRecord
import com.driodshadow.companion.model.ContactRecord
import com.driodshadow.companion.model.DeviceProfile
import com.driodshadow.companion.model.SmsRecord

/**
 * Extracts non-root personal datasets via Android ContentResolver APIs.
 */
object ContentExtractor {

    fun buildDeviceProfile(): DeviceProfile {
        val brand = Build.MANUFACTURER.orEmpty().trim()
        val model = Build.MODEL.orEmpty().trim()
        val market = if (brand.isNotEmpty() && !model.startsWith(brand, ignoreCase = true)) {
            "$brand $model"
        } else {
            model
        }
        return DeviceProfile(
            serial = "android-companion",
            manufacturer = brand,
            model = model,
            marketName = market,
            androidVersion = Build.VERSION.RELEASE.orEmpty(),
            sdkInt = Build.VERSION.SDK_INT.toString(),
            fingerprint = Build.FINGERPRINT.orEmpty(),
        )
    }

    fun extractContacts(resolver: ContentResolver): List<ContactRecord> {
        val names = linkedMapOf<String, String>()
        resolver.query(
            ContactsContract.Contacts.CONTENT_URI,
            arrayOf(
                ContactsContract.Contacts._ID,
                ContactsContract.Contacts.DISPLAY_NAME_PRIMARY,
            ),
            null,
            null,
            ContactsContract.Contacts.DISPLAY_NAME_PRIMARY + " ASC",
        )?.use { c ->
            val idIdx = c.getColumnIndex(ContactsContract.Contacts._ID)
            val nameIdx = c.getColumnIndex(ContactsContract.Contacts.DISPLAY_NAME_PRIMARY)
            while (c.moveToNext()) {
                val id = c.safeString(idIdx)
                if (id.isNotEmpty()) {
                    names[id] = c.safeString(nameIdx)
                }
            }
        }

        if (names.isEmpty()) {
            return emptyList()
        }

        val phones = mutableMapOf<String, LinkedHashSet<String>>()
        resolver.query(
            ContactsContract.CommonDataKinds.Phone.CONTENT_URI,
            arrayOf(
                ContactsContract.CommonDataKinds.Phone.CONTACT_ID,
                ContactsContract.CommonDataKinds.Phone.NUMBER,
            ),
            null,
            null,
            null,
        )?.use { c ->
            val idIdx = c.getColumnIndex(ContactsContract.CommonDataKinds.Phone.CONTACT_ID)
            val numIdx = c.getColumnIndex(ContactsContract.CommonDataKinds.Phone.NUMBER)
            while (c.moveToNext()) {
                val id = c.safeString(idIdx)
                val num = c.safeString(numIdx).trim()
                if (id.isNotEmpty() && num.isNotEmpty()) {
                    phones.getOrPut(id) { linkedSetOf() }.add(num)
                }
            }
        }

        val emails = mutableMapOf<String, LinkedHashSet<String>>()
        resolver.query(
            ContactsContract.CommonDataKinds.Email.CONTENT_URI,
            arrayOf(
                ContactsContract.CommonDataKinds.Email.CONTACT_ID,
                ContactsContract.CommonDataKinds.Email.ADDRESS,
            ),
            null,
            null,
            null,
        )?.use { c ->
            val idIdx = c.getColumnIndex(ContactsContract.CommonDataKinds.Email.CONTACT_ID)
            val addrIdx = c.getColumnIndex(ContactsContract.CommonDataKinds.Email.ADDRESS)
            while (c.moveToNext()) {
                val id = c.safeString(idIdx)
                val addr = c.safeString(addrIdx).trim()
                if (id.isNotEmpty() && addr.isNotEmpty()) {
                    emails.getOrPut(id) { linkedSetOf() }.add(addr)
                }
            }
        }

        val orgs = mutableMapOf<String, String>()
        val titles = mutableMapOf<String, String>()
        val nicknames = mutableMapOf<String, String>()
        val addresses = mutableMapOf<String, LinkedHashSet<String>>()
        val websites = mutableMapOf<String, LinkedHashSet<String>>()
        val events = mutableMapOf<String, LinkedHashSet<String>>()
        val notes = mutableMapOf<String, String>()
        resolver.query(
            ContactsContract.Data.CONTENT_URI,
            arrayOf(
                ContactsContract.Data.CONTACT_ID,
                ContactsContract.Data.MIMETYPE,
                ContactsContract.Data.DATA1,
                ContactsContract.Data.DATA2,
                ContactsContract.Data.DATA4,
            ),
            "${ContactsContract.Data.MIMETYPE} IN (?, ?, ?, ?, ?, ?)",
            arrayOf(
                ContactsContract.CommonDataKinds.Organization.CONTENT_ITEM_TYPE,
                ContactsContract.CommonDataKinds.Note.CONTENT_ITEM_TYPE,
                ContactsContract.CommonDataKinds.Nickname.CONTENT_ITEM_TYPE,
                ContactsContract.CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE,
                ContactsContract.CommonDataKinds.Website.CONTENT_ITEM_TYPE,
                ContactsContract.CommonDataKinds.Event.CONTENT_ITEM_TYPE,
            ),
            null,
        )?.use { c ->
            val idIdx = c.getColumnIndex(ContactsContract.Data.CONTACT_ID)
            val mimeIdx = c.getColumnIndex(ContactsContract.Data.MIMETYPE)
            val data1Idx = c.getColumnIndex(ContactsContract.Data.DATA1)
            val data2Idx = c.getColumnIndex(ContactsContract.Data.DATA2)
            val data4Idx = c.getColumnIndex(ContactsContract.Data.DATA4)
            while (c.moveToNext()) {
                val id = c.safeString(idIdx)
                val mime = c.safeString(mimeIdx)
                val val1 = c.safeString(data1Idx).trim()
                val val4 = c.safeString(data4Idx).trim()
                if (id.isEmpty()) continue
                when (mime) {
                    ContactsContract.CommonDataKinds.Organization.CONTENT_ITEM_TYPE -> {
                        if (val1.isNotEmpty()) orgs.putIfAbsent(id, val1)
                        if (val4.isNotEmpty()) titles.putIfAbsent(id, val4)
                    }
                    ContactsContract.CommonDataKinds.Note.CONTENT_ITEM_TYPE ->
                        if (val1.isNotEmpty()) notes.putIfAbsent(id, val1)
                    ContactsContract.CommonDataKinds.Nickname.CONTENT_ITEM_TYPE ->
                        if (val1.isNotEmpty()) nicknames.putIfAbsent(id, val1)
                    ContactsContract.CommonDataKinds.StructuredPostal.CONTENT_ITEM_TYPE ->
                        if (val1.isNotEmpty()) addresses.getOrPut(id) { linkedSetOf() }.add(val1)
                    ContactsContract.CommonDataKinds.Website.CONTENT_ITEM_TYPE ->
                        if (val1.isNotEmpty()) websites.getOrPut(id) { linkedSetOf() }.add(val1)
                    ContactsContract.CommonDataKinds.Event.CONTENT_ITEM_TYPE -> {
                        if (val1.isNotEmpty()) {
                            val evType = when (c.safeInt(data2Idx)) {
                                ContactsContract.CommonDataKinds.Event.TYPE_BIRTHDAY -> "Birthday"
                                ContactsContract.CommonDataKinds.Event.TYPE_ANNIVERSARY -> "Anniversary"
                                else -> "Event"
                            }
                            events.getOrPut(id) { linkedSetOf() }.add("$evType: $val1")
                        }
                    }
                }
            }
        }

        return names.entries.map { (id, displayName) ->
            ContactRecord(
                id = id,
                displayName = displayName,
                phones = phones[id]?.toList().orEmpty(),
                emails = emails[id]?.toList().orEmpty(),
                organization = orgs[id].orEmpty(),
                title = titles[id].orEmpty(),
                nickname = nicknames[id].orEmpty(),
                addresses = addresses[id]?.toList().orEmpty(),
                websites = websites[id]?.toList().orEmpty(),
                events = events[id]?.toList().orEmpty(),
                note = notes[id].orEmpty(),
            )
        }
    }

    fun extractSms(resolver: ContentResolver): List<SmsRecord> {
        val list = mutableListOf<SmsRecord>()
        resolver.query(
            Telephony.Sms.CONTENT_URI,
            arrayOf(
                Telephony.Sms._ID,
                Telephony.Sms.THREAD_ID,
                Telephony.Sms.ADDRESS,
                Telephony.Sms.BODY,
                Telephony.Sms.DATE,
                Telephony.Sms.TYPE,
                Telephony.Sms.READ,
            ),
            null,
            null,
            Telephony.Sms.DATE + " DESC",
        )?.use { c ->
            val idIdx = c.getColumnIndex(Telephony.Sms._ID)
            val threadIdx = c.getColumnIndex(Telephony.Sms.THREAD_ID)
            val addrIdx = c.getColumnIndex(Telephony.Sms.ADDRESS)
            val bodyIdx = c.getColumnIndex(Telephony.Sms.BODY)
            val dateIdx = c.getColumnIndex(Telephony.Sms.DATE)
            val typeIdx = c.getColumnIndex(Telephony.Sms.TYPE)
            val readIdx = c.getColumnIndex(Telephony.Sms.READ)

            while (c.moveToNext()) {
                val typeInt = c.safeInt(typeIdx)
                val typeLabel = when (typeInt) {
                    Telephony.Sms.MESSAGE_TYPE_INBOX -> "inbox"
                    Telephony.Sms.MESSAGE_TYPE_SENT -> "sent"
                    Telephony.Sms.MESSAGE_TYPE_DRAFT -> "draft"
                    Telephony.Sms.MESSAGE_TYPE_OUTBOX -> "outbox"
                    else -> "other"
                }
                list.add(
                    SmsRecord(
                        id = c.safeString(idIdx),
                        threadId = c.safeLong(threadIdx),
                        address = c.safeString(addrIdx),
                        body = c.safeString(bodyIdx),
                        dateMs = c.safeLong(dateIdx),
                        type = typeLabel,
                        read = c.safeInt(readIdx) == 1,
                    ),
                )
            }
        }
        return list
    }

    fun extractCallLogs(resolver: ContentResolver): List<CallLogRecord> {
        val list = mutableListOf<CallLogRecord>()
        resolver.query(
            CallLog.Calls.CONTENT_URI,
            arrayOf(
                CallLog.Calls._ID,
                CallLog.Calls.NUMBER,
                CallLog.Calls.CACHED_NAME,
                CallLog.Calls.TYPE,
                CallLog.Calls.DATE,
                CallLog.Calls.DURATION,
            ),
            null,
            null,
            CallLog.Calls.DATE + " DESC",
        )?.use { c ->
            val idIdx = c.getColumnIndex(CallLog.Calls._ID)
            val numIdx = c.getColumnIndex(CallLog.Calls.NUMBER)
            val nameIdx = c.getColumnIndex(CallLog.Calls.CACHED_NAME)
            val typeIdx = c.getColumnIndex(CallLog.Calls.TYPE)
            val dateIdx = c.getColumnIndex(CallLog.Calls.DATE)
            val durIdx = c.getColumnIndex(CallLog.Calls.DURATION)

            while (c.moveToNext()) {
                val typeLabel = when (c.safeInt(typeIdx)) {
                    CallLog.Calls.INCOMING_TYPE -> "incoming"
                    CallLog.Calls.OUTGOING_TYPE -> "outgoing"
                    CallLog.Calls.MISSED_TYPE -> "missed"
                    CallLog.Calls.REJECTED_TYPE -> "rejected"
                    CallLog.Calls.BLOCKED_TYPE -> "blocked"
                    CallLog.Calls.VOICEMAIL_TYPE -> "voicemail"
                    else -> "other"
                }
                list.add(
                    CallLogRecord(
                        id = c.safeString(idIdx),
                        number = c.safeString(numIdx),
                        cachedName = c.safeString(nameIdx),
                        type = typeLabel,
                        dateMs = c.safeLong(dateIdx),
                        durationSec = c.safeLong(durIdx),
                    ),
                )
            }
        }
        return list
    }

    fun extractCalendar(resolver: ContentResolver): List<CalendarEventRecord> {
        val list = mutableListOf<CalendarEventRecord>()
        resolver.query(
            CalendarContract.Events.CONTENT_URI,
            arrayOf(
                CalendarContract.Events._ID,
                CalendarContract.Events.CALENDAR_DISPLAY_NAME,
                CalendarContract.Events.TITLE,
                CalendarContract.Events.EVENT_LOCATION,
                CalendarContract.Events.DTSTART,
                CalendarContract.Events.DTEND,
                CalendarContract.Events.ALL_DAY,
                CalendarContract.Events.RRULE,
            ),
            "${CalendarContract.Events.DELETED} = 0",
            null,
            CalendarContract.Events.DTSTART + " DESC",
        )?.use { c ->
            val idIdx = c.getColumnIndex(CalendarContract.Events._ID)
            val calIdx = c.getColumnIndex(CalendarContract.Events.CALENDAR_DISPLAY_NAME)
            val titleIdx = c.getColumnIndex(CalendarContract.Events.TITLE)
            val locIdx = c.getColumnIndex(CalendarContract.Events.EVENT_LOCATION)
            val startIdx = c.getColumnIndex(CalendarContract.Events.DTSTART)
            val endIdx = c.getColumnIndex(CalendarContract.Events.DTEND)
            val allDayIdx = c.getColumnIndex(CalendarContract.Events.ALL_DAY)
            val rruleIdx = c.getColumnIndex(CalendarContract.Events.RRULE)

            while (c.moveToNext()) {
                list.add(
                    CalendarEventRecord(
                        id = c.safeString(idIdx),
                        calendarName = c.safeString(calIdx),
                        title = c.safeString(titleIdx),
                        location = c.safeString(locIdx),
                        startMs = c.safeLong(startIdx),
                        endMs = c.safeLong(endIdx),
                        allDay = c.safeInt(allDayIdx) == 1,
                        rrule = c.safeString(rruleIdx),
                    ),
                )
            }
        }
        return list
    }

    fun countRows(resolver: ContentResolver, uri: android.net.Uri, selection: String? = null): Int {
        return try {
            resolver.query(uri, arrayOf("_id"), selection, null, null)?.use { it.count } ?: 0
        } catch (_: SecurityException) {
            0
        } catch (_: Exception) {
            0
        }
    }

    private fun Cursor.safeString(idx: Int): String =
        if (idx >= 0 && !isNull(idx)) getString(idx).orEmpty() else ""

    private fun Cursor.safeLong(idx: Int): Long =
        if (idx >= 0 && !isNull(idx)) getLong(idx) else 0L

    private fun Cursor.safeInt(idx: Int): Int =
        if (idx >= 0 && !isNull(idx)) getInt(idx) else 0
}
