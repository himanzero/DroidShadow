package com.droidshadow.companion

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.ContentResolver
import android.content.Context
import android.content.Intent
import android.os.Build
import android.provider.Settings

/**
 * Snapshot of on-device ADB debugging toggles read from [Settings.Global].
 */
data class AdbDebuggingStatus(
    val usbDebuggingEnabled: Boolean,
    val wirelessDebuggingEnabled: Boolean,
    val developerOptionsEnabled: Boolean,
    val wirelessDebuggingSupported: Boolean,
    val statusReadable: Boolean = true,
) {
    val isAnyAdbEnabled: Boolean
        get() = usbDebuggingEnabled || (wirelessDebuggingSupported && wirelessDebuggingEnabled)

    /**
     * Prompt only when at least one ADB toggle could be read and neither USB nor Wireless
     * Debugging is currently enabled.
     */
    val shouldPromptBeforeAdbSync: Boolean
        get() = statusReadable && !isAnyAdbEnabled
}

enum class AdbSettingsDestination(val action: String) {
    DEVELOPER_OPTIONS(Settings.ACTION_APPLICATION_DEVELOPMENT_SETTINGS),
    DEVICE_INFO(Settings.ACTION_DEVICE_INFO_SETTINGS),
    GENERAL_SETTINGS(Settings.ACTION_SETTINGS),
}

/**
 * Inspects local USB / Wireless Debugging toggles and launches Developer Options
 * (falling back to About Phone when Developer Options are not yet enabled).
 */
object AdbDebuggingHelper {

    internal const val SETTING_ADB_WIFI_ENABLED = "adb_wifi_enabled"
    internal const val ANDROID_R_API = Build.VERSION_CODES.R

    fun inspect(context: Context): AdbDebuggingStatus {
        val resolver = context.contentResolver
        val sdkInt = Build.VERSION.SDK_INT
        val usb = readGlobalInt(resolver, Settings.Global.ADB_ENABLED)
        val wireless = if (sdkInt >= ANDROID_R_API) {
            readGlobalInt(resolver, SETTING_ADB_WIFI_ENABLED)
        } else {
            null
        }
        val devOptions = readGlobalInt(resolver, Settings.Global.DEVELOPMENT_SETTINGS_ENABLED)
        return evaluate(
            usbEnabled = usb,
            wirelessEnabled = wireless,
            developerOptionsEnabled = devOptions,
            sdkInt = sdkInt,
        )
    }

    internal fun evaluate(
        usbEnabled: Int?,
        wirelessEnabled: Int?,
        developerOptionsEnabled: Int?,
        sdkInt: Int,
    ): AdbDebuggingStatus {
        val wirelessSupported = sdkInt >= ANDROID_R_API
        val usbOn = usbEnabled == 1
        val wirelessOn = wirelessSupported && wirelessEnabled == 1
        val devOn = developerOptionsEnabled == 1
        val readable = usbEnabled != null || (wirelessSupported && wirelessEnabled != null)
        return AdbDebuggingStatus(
            usbDebuggingEnabled = usbOn,
            wirelessDebuggingEnabled = wirelessOn,
            developerOptionsEnabled = devOn,
            wirelessDebuggingSupported = wirelessSupported,
            statusReadable = readable,
        )
    }

    internal fun candidateDestinations(developerOptionsEnabled: Boolean): List<AdbSettingsDestination> {
        return if (developerOptionsEnabled) {
            listOf(
                AdbSettingsDestination.DEVELOPER_OPTIONS,
                AdbSettingsDestination.DEVICE_INFO,
                AdbSettingsDestination.GENERAL_SETTINGS,
            )
        } else {
            listOf(
                AdbSettingsDestination.DEVICE_INFO,
                AdbSettingsDestination.DEVELOPER_OPTIONS,
                AdbSettingsDestination.GENERAL_SETTINGS,
            )
        }
    }

    /**
     * Opens the best available Android Settings screen for enabling ADB debugging.
     * Returns the destination launched, or null if all candidate intents failed.
     */
    fun openAdbDebuggingSettings(
        context: Context,
        status: AdbDebuggingStatus = inspect(context),
    ): AdbSettingsDestination? {
        val needsNewTask = context !is Activity
        for (destination in candidateDestinations(status.developerOptionsEnabled)) {
            val intent = Intent(destination.action).apply {
                if (needsNewTask) {
                    addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                }
            }
            try {
                context.startActivity(intent)
                return destination
            } catch (_: ActivityNotFoundException) {
                // Fall back to the next candidate on customized OEM ROMs.
            } catch (_: SecurityException) {
                // Some OEM builds gate deep settings activities; fall back safely.
            }
        }
        return null
    }

    private fun readGlobalInt(resolver: ContentResolver, key: String): Int? {
        return try {
            Settings.Global.getInt(resolver, key, 0)
        } catch (_: Throwable) {
            null
        }
    }
}
