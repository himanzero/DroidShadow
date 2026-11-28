package com.droidshadow.companion.net

import android.content.SharedPreferences
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.security.SecureRandom

class DeviceIdentityStoreTest {

    @Test
    fun unboundUsesSlugAndPersistsSixCharHexFallbackSuffix() {
        val prefs = InMemorySharedPreferences()
        val store1 = DeviceIdentityStore(prefs = prefs, clockMs = { 1000L }, random = SecureRandom())

        assertFalse(store1.isHardwareBound())
        val first = store1.resolveEffectiveDeviceId("Samsung", "Galaxy S24 Ultra")
        assertTrue(
            "Expected samsung-galaxy-s24-ultra-<6hex>, got $first",
            Regex("^samsung-galaxy-s24-ultra-[0-9a-f]{6}$").matches(first),
        )

        // New store instance reading the same SharedPreferences must reuse the exact same suffix.
        val store2 = DeviceIdentityStore(prefs = prefs, clockMs = { 2000L }, random = SecureRandom())
        val second = store2.resolveEffectiveDeviceId("Samsung", "Galaxy S24 Ultra")
        assertEquals(first, second)
        assertEquals(first.substringAfterLast('-'), store2.state().fallbackSuffix)
    }

    @Test
    fun emptyManufacturerAndModelUsesAndroidCompanionFallbackPrefix() {
        val prefs = InMemorySharedPreferences()
        val store = DeviceIdentityStore(prefs = prefs)

        val resolved = store.resolveEffectiveDeviceId("   ", "---")
        assertTrue(
            "Expected android-companion-<6hex>, got $resolved",
            Regex("^android-companion-[0-9a-f]{6}$").matches(resolved),
        )
    }

    @Test
    fun bindAndOverwriteHardwareIdTakesPrecedenceOverFallback() {
        val prefs = InMemorySharedPreferences()
        var now = 1_700_000_000_000L
        val store = DeviceIdentityStore(prefs = prefs, clockMs = { now })

        val tempId = store.resolveEffectiveDeviceId("OPPO", "PGEM10")
        val suffix = tempId.substringAfterLast('-')

        assertFalse(store.bindHardwareId("   ", "Ignored"))
        assertFalse(store.isHardwareBound())

        assertTrue(store.bindHardwareId("  R5CX12345AB  ", "  OPPO Find X6 Pro  "))
        assertTrue(store.isHardwareBound())
        assertEquals("R5CX12345AB", store.resolveEffectiveDeviceId("OPPO", "PGEM10"))

        val state = store.state()
        assertEquals("R5CX12345AB", state.hardwareDeviceId)
        assertEquals("OPPO Find X6 Pro", state.hardwareDeviceModel)
        assertEquals(1_700_000_000_000L, state.hardwareSyncedAt)
        assertEquals(suffix, state.fallbackSuffix)

        // Overwrite with a new hardware ID.
        now = 1_700_000_005_000L
        assertTrue(store.bindHardwareId("NEW_SERIAL_99", "Pixel 9"))
        assertEquals("NEW_SERIAL_99", store.resolveEffectiveDeviceId("OPPO", "PGEM10"))
        assertEquals("Pixel 9", store.state().hardwareDeviceModel)
        assertEquals(1_700_000_005_000L, store.state().hardwareSyncedAt)

        // Clearing hardware ID reverts to the same persisted per-install fallback suffix.
        store.clearHardwareId()
        assertFalse(store.isHardwareBound())
        assertEquals("oppo-pgem10-$suffix", store.resolveEffectiveDeviceId("OPPO", "PGEM10"))
    }

    @Test
    fun doesNotFallBackToLegacyDeviceIdKeyAndDifferentiatesSeparateInstalls() {
        val prefsA = InMemorySharedPreferences()
        prefsA.edit().putString("device_id", "legacy-mtls-id").apply()
        val storeA = DeviceIdentityStore(prefs = prefsA)

        val prefsB = InMemorySharedPreferences()
        val storeB = DeviceIdentityStore(prefs = prefsB)

        assertFalse(storeA.isHardwareBound())
        val idA = storeA.resolveEffectiveDeviceId("Google", "Pixel 8")
        val idB = storeB.resolveEffectiveDeviceId("Google", "Pixel 8")

        assertTrue(Regex("^google-pixel-8-[0-9a-f]{6}$").matches(idA))
        assertTrue(Regex("^google-pixel-8-[0-9a-f]{6}$").matches(idB))
        assertFalse("Must never fall back to legacy device_id", idA == "legacy-mtls-id")
    }

    @Test
    fun evaluateCandidateHandlesUnboundMatchAndMismatch() {
        // Blank incoming ID is ignored.
        assertNull(DeviceIdentityStore.evaluateCandidate("", "   ", "Pixel"))

        // Unbound -> confirmation dialog (not mismatch).
        val initial = DeviceIdentityStore.evaluateCandidate("", " SER-001 ", " Pixel 9 ")
        assertNotNull(initial)
        assertEquals("SER-001", initial!!.incomingDeviceId)
        assertEquals("Pixel 9", initial.incomingDeviceModel)
        assertEquals("", initial.currentDeviceId)
        assertFalse(initial.isMismatch)

        // Already bound to exact same ID -> silently ignored.
        assertNull(DeviceIdentityStore.evaluateCandidate("SER-001", " SER-001 ", "Pixel 9"))

        // Already bound to different ID -> mismatch warning dialog.
        val mismatch = DeviceIdentityStore.evaluateCandidate("SER-001", "SER-002", "Pixel 9 Pro")
        assertNotNull(mismatch)
        assertEquals("SER-001", mismatch!!.currentDeviceId)
        assertEquals("SER-002", mismatch.incomingDeviceId)
        assertEquals("Pixel 9 Pro", mismatch.incomingDeviceModel)
        assertTrue(mismatch.isMismatch)
    }

    private class InMemorySharedPreferences : SharedPreferences {
        private val data = linkedMapOf<String, Any?>()

        override fun getAll(): MutableMap<String, *> = data.toMutableMap()

        override fun getString(key: String?, defValue: String?): String? =
            (data[key] as? String) ?: defValue

        @Suppress("UNCHECKED_CAST")
        override fun getStringSet(key: String?, defValues: MutableSet<String>?): MutableSet<String>? =
            (data[key] as? Set<String>)?.toMutableSet() ?: defValues

        override fun getInt(key: String?, defValue: Int): Int =
            (data[key] as? Int) ?: defValue

        override fun getLong(key: String?, defValue: Long): Long =
            (data[key] as? Long) ?: defValue

        override fun getFloat(key: String?, defValue: Float): Float =
            (data[key] as? Float) ?: defValue

        override fun getBoolean(key: String?, defValue: Boolean): Boolean =
            (data[key] as? Boolean) ?: defValue

        override fun contains(key: String?): Boolean = data.containsKey(key)

        override fun edit(): SharedPreferences.Editor = Editor()

        override fun registerOnSharedPreferenceChangeListener(
            listener: SharedPreferences.OnSharedPreferenceChangeListener?,
        ) = Unit

        override fun unregisterOnSharedPreferenceChangeListener(
            listener: SharedPreferences.OnSharedPreferenceChangeListener?,
        ) = Unit

        private inner class Editor : SharedPreferences.Editor {
            private val pending = linkedMapOf<String, Any?>()
            private val removals = linkedSetOf<String>()
            private var clearAll = false

            override fun putString(key: String?, value: String?): SharedPreferences.Editor = apply {
                if (key != null) {
                    removals.remove(key)
                    pending[key] = value
                }
            }

            override fun putStringSet(key: String?, values: MutableSet<String>?): SharedPreferences.Editor = apply {
                if (key != null) {
                    removals.remove(key)
                    pending[key] = values?.toSet()
                }
            }

            override fun putInt(key: String?, value: Int): SharedPreferences.Editor = apply {
                if (key != null) {
                    removals.remove(key)
                    pending[key] = value
                }
            }

            override fun putLong(key: String?, value: Long): SharedPreferences.Editor = apply {
                if (key != null) {
                    removals.remove(key)
                    pending[key] = value
                }
            }

            override fun putFloat(key: String?, value: Float): SharedPreferences.Editor = apply {
                if (key != null) {
                    removals.remove(key)
                    pending[key] = value
                }
            }

            override fun putBoolean(key: String?, value: Boolean): SharedPreferences.Editor = apply {
                if (key != null) {
                    removals.remove(key)
                    pending[key] = value
                }
            }

            override fun remove(key: String?): SharedPreferences.Editor = apply {
                if (key != null) {
                    pending.remove(key)
                    removals.add(key)
                }
            }

            override fun clear(): SharedPreferences.Editor = apply {
                clearAll = true
                pending.clear()
                removals.clear()
            }

            override fun commit(): Boolean {
                apply()
                return true
            }

            override fun apply() {
                if (clearAll) {
                    data.clear()
                }
                for (k in removals) {
                    data.remove(k)
                }
                for ((k, v) in pending) {
                    if (v == null) {
                        data.remove(k)
                    } else {
                        data[k] = v
                    }
                }
            }
        }
    }
}
