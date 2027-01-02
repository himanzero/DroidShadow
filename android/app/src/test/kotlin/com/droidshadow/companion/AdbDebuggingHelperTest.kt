package com.droidshadow.companion

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AdbDebuggingHelperTest {

    @Test
    fun neitherUsbNorWirelessPromptsWhenReadable() {
        val status = AdbDebuggingHelper.evaluate(
            usbEnabled = 0,
            wirelessEnabled = 0,
            developerOptionsEnabled = 1,
            sdkInt = 34,
        )
        assertFalse(status.usbDebuggingEnabled)
        assertFalse(status.wirelessDebuggingEnabled)
        assertTrue(status.developerOptionsEnabled)
        assertTrue(status.wirelessDebuggingSupported)
        assertTrue(status.statusReadable)
        assertFalse(status.isAnyAdbEnabled)
        assertTrue(status.shouldPromptBeforeAdbSync)
    }

    @Test
    fun usbDebuggingAloneSatisfiesRequirement() {
        val status = AdbDebuggingHelper.evaluate(
            usbEnabled = 1,
            wirelessEnabled = 0,
            developerOptionsEnabled = 1,
            sdkInt = 34,
        )
        assertTrue(status.usbDebuggingEnabled)
        assertFalse(status.wirelessDebuggingEnabled)
        assertTrue(status.isAnyAdbEnabled)
        assertFalse(status.shouldPromptBeforeAdbSync)
    }

    @Test
    fun wirelessDebuggingAloneSatisfiesRequirementOnAndroid11Plus() {
        val status = AdbDebuggingHelper.evaluate(
            usbEnabled = 0,
            wirelessEnabled = 1,
            developerOptionsEnabled = 1,
            sdkInt = 30,
        )
        assertFalse(status.usbDebuggingEnabled)
        assertTrue(status.wirelessDebuggingEnabled)
        assertTrue(status.wirelessDebuggingSupported)
        assertTrue(status.isAnyAdbEnabled)
        assertFalse(status.shouldPromptBeforeAdbSync)
    }

    @Test
    fun preAndroid11IgnoresWirelessFlagAndPromptsWhenUsbOff() {
        val status = AdbDebuggingHelper.evaluate(
            usbEnabled = 0,
            wirelessEnabled = 1,
            developerOptionsEnabled = 1,
            sdkInt = 29,
        )
        assertFalse(status.wirelessDebuggingSupported)
        assertFalse(status.wirelessDebuggingEnabled)
        assertFalse(status.isAnyAdbEnabled)
        assertTrue(status.shouldPromptBeforeAdbSync)
    }

    @Test
    fun unreadableSettingsDoNotTriggerFalsePositivePrompt() {
        val status = AdbDebuggingHelper.evaluate(
            usbEnabled = null,
            wirelessEnabled = null,
            developerOptionsEnabled = null,
            sdkInt = 34,
        )
        assertFalse(status.statusReadable)
        assertFalse(status.isAnyAdbEnabled)
        assertFalse(status.shouldPromptBeforeAdbSync)
    }

    @Test
    fun candidateDestinationsPreferDeveloperOptionsWhenUnlocked() {
        assertEquals(
            listOf(
                AdbSettingsDestination.DEVELOPER_OPTIONS,
                AdbSettingsDestination.DEVICE_INFO,
                AdbSettingsDestination.GENERAL_SETTINGS,
            ),
            AdbDebuggingHelper.candidateDestinations(developerOptionsEnabled = true),
        )
    }

    @Test
    fun candidateDestinationsPreferDeviceInfoWhenDeveloperOptionsLocked() {
        assertEquals(
            listOf(
                AdbSettingsDestination.DEVICE_INFO,
                AdbSettingsDestination.DEVELOPER_OPTIONS,
                AdbSettingsDestination.GENERAL_SETTINGS,
            ),
            AdbDebuggingHelper.candidateDestinations(developerOptionsEnabled = false),
        )
    }
}
