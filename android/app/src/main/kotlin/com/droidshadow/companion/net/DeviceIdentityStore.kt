package com.droidshadow.companion.net

import android.content.Context
import android.content.SharedPreferences
import java.security.SecureRandom
import java.util.Locale

data class DeviceIdentityState(
    val hardwareDeviceId: String = "",
    val hardwareSyncedAt: Long = 0L,
    val hardwareDeviceModel: String = "",
    val fallbackSuffix: String = "",
) {
    val isHardwareBound: Boolean
        get() = hardwareDeviceId.isNotBlank()
}

data class PendingHardwareIdentityConfirmation(
    val incomingDeviceId: String,
    val incomingDeviceModel: String,
    val currentDeviceId: String = "",
    val isMismatch: Boolean = false,
)

/**
 * Persists the PC-verified hardware device_id and per-install random fallback suffix
 * in dedicated local SharedPreferences (excluded from Android cloud backup).
 *
 * Strictly enforces two-tier effective device_id resolution with no legacy fallback:
 *  1. Bound PC-verified hardware_device_id when present.
 *  2. "${slug(manufacturer)}-${slug(model)}-${fallbackSuffix}" (or "android-companion-${fallbackSuffix}").
 */
class DeviceIdentityStore(
    private val prefs: SharedPreferences,
    private val clockMs: () -> Long = { System.currentTimeMillis() },
    private val random: SecureRandom = SecureRandom(),
) {
    constructor(context: Context) : this(
        prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE),
    )

    private val lock = Any()

    fun state(): DeviceIdentityState = synchronized(lock) {
        DeviceIdentityState(
            hardwareDeviceId = prefs.getString(KEY_HARDWARE_DEVICE_ID, "").orEmpty().trim(),
            hardwareSyncedAt = prefs.getLong(KEY_HARDWARE_SYNCED_AT, 0L),
            hardwareDeviceModel = prefs.getString(KEY_HARDWARE_DEVICE_MODEL, "").orEmpty().trim(),
            fallbackSuffix = prefs.getString(KEY_FALLBACK_SUFFIX, "").orEmpty().trim(),
        )
    }

    fun isHardwareBound(): Boolean = state().isHardwareBound

    fun resolveEffectiveDeviceId(manufacturer: String, model: String): String = synchronized(lock) {
        val boundId = prefs.getString(KEY_HARDWARE_DEVICE_ID, "").orEmpty().trim()
        if (boundId.isNotEmpty()) {
            return boundId
        }
        val suffix = getOrCreateFallbackSuffixLocked()
        val prefix = listOf(slug(manufacturer), slug(model))
            .filter { it.isNotEmpty() }
            .joinToString("-")
            .ifEmpty { FALLBACK_PREFIX }
        return "$prefix-$suffix"
    }

    fun bindHardwareId(id: String, model: String = ""): Boolean = synchronized(lock) {
        val cleanedId = id.trim()
        if (cleanedId.isEmpty()) {
            return false
        }
        val cleanedModel = model.trim()
        prefs.edit()
            .putString(KEY_HARDWARE_DEVICE_ID, cleanedId)
            .putString(KEY_HARDWARE_DEVICE_MODEL, cleanedModel)
            .putLong(KEY_HARDWARE_SYNCED_AT, clockMs())
            .apply()
        true
    }

    fun clearHardwareId() = synchronized(lock) {
        prefs.edit()
            .remove(KEY_HARDWARE_DEVICE_ID)
            .remove(KEY_HARDWARE_DEVICE_MODEL)
            .remove(KEY_HARDWARE_SYNCED_AT)
            .apply()
    }

    private fun getOrCreateFallbackSuffixLocked(): String {
        val existing = prefs.getString(KEY_FALLBACK_SUFFIX, "").orEmpty().trim().lowercase(Locale.ROOT)
        if (HEX_SUFFIX_REGEX.matches(existing)) {
            return existing
        }
        val bytes = ByteArray(3)
        random.nextBytes(bytes)
        val generated = buildString(6) {
            for (b in bytes) {
                append(String.format(Locale.ROOT, "%02x", b.toInt() and 0xFF))
            }
        }
        prefs.edit()
            .putString(KEY_FALLBACK_SUFFIX, generated)
            .apply()
        return generated
    }

    companion object {
        const val PREFS_NAME = "droidshadow_identity"
        const val FALLBACK_PREFIX = "android-companion"

        private const val KEY_HARDWARE_DEVICE_ID = "hardware_device_id"
        private const val KEY_HARDWARE_SYNCED_AT = "hardware_synced_at"
        private const val KEY_HARDWARE_DEVICE_MODEL = "hardware_device_model"
        private const val KEY_FALLBACK_SUFFIX = "fallback_suffix"

        private val NON_SLUG_REGEX = Regex("[^a-z0-9._-]+")
        private val HEX_SUFFIX_REGEX = Regex("^[0-9a-f]{6}$")

        fun slug(raw: String): String =
            raw.trim()
                .lowercase(Locale.ROOT)
                .replace(NON_SLUG_REGEX, "-")
                .trim('-')

        /**
         * Evaluates an incoming PC-verified hardware identity candidate against the currently bound ID.
         * Returns null when the incoming ID is blank or already matches the bound ID.
         */
        fun evaluateCandidate(
            currentHardwareId: String,
            incomingDeviceId: String,
            incomingDeviceModel: String,
        ): PendingHardwareIdentityConfirmation? {
            val incoming = incomingDeviceId.trim()
            if (incoming.isEmpty()) {
                return null
            }
            val current = currentHardwareId.trim()
            val model = incomingDeviceModel.trim()
            if (current.isEmpty()) {
                return PendingHardwareIdentityConfirmation(
                    incomingDeviceId = incoming,
                    incomingDeviceModel = model,
                    currentDeviceId = "",
                    isMismatch = false,
                )
            }
            if (current == incoming) {
                return null
            }
            return PendingHardwareIdentityConfirmation(
                incomingDeviceId = incoming,
                incomingDeviceModel = model,
                currentDeviceId = current,
                isMismatch = true,
            )
        }
    }
}
