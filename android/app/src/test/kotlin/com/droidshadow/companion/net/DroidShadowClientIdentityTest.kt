package com.droidshadow.companion.net

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DroidShadowClientIdentityTest {

    @Test
    fun parseAdbDeviceIdentityResponseHandlesSuccess() {
        val result = DroidShadowClient.parseAdbDeviceIdentityResponse(
            statusCode = 200,
            body = """{"hardware_device_id":"  R5CX98765  ","device_model":"  Galaxy S24  "}""",
        )
        assertTrue(result is AdbDeviceIdentityResult.Success)
        val ok = result as AdbDeviceIdentityResult.Success
        assertEquals("R5CX98765", ok.hardwareDeviceId)
        assertEquals("Galaxy S24", ok.deviceModel)
    }

    @Test
    fun parseAdbDeviceIdentityResponseHandlesEmptyIdAndInvalidJson() {
        val emptyId = DroidShadowClient.parseAdbDeviceIdentityResponse(
            statusCode = 200,
            body = """{"hardware_device_id":"   ","device_model":"Pixel 9"}""",
        )
        assertTrue(emptyId is AdbDeviceIdentityResult.Error)
        assertEquals(200, (emptyId as AdbDeviceIdentityResult.Error).statusCode)

        val badJson = DroidShadowClient.parseAdbDeviceIdentityResponse(
            statusCode = 200,
            body = """not-json""",
        )
        assertTrue(badJson is AdbDeviceIdentityResult.Error)
        assertEquals(200, (badJson as AdbDeviceIdentityResult.Error).statusCode)
    }

    @Test
    fun parseAdbDeviceIdentityResponseHandles404And409AndOtherErrors() {
        assertEquals(
            AdbDeviceIdentityResult.NoDevice,
            DroidShadowClient.parseAdbDeviceIdentityResponse(404, """{"code":"no_adb_device"}"""),
        )
        assertEquals(
            AdbDeviceIdentityResult.MultipleDevices,
            DroidShadowClient.parseAdbDeviceIdentityResponse(409, """{"code":"multiple_adb_devices"}"""),
        )
        val err = DroidShadowClient.parseAdbDeviceIdentityResponse(503, "", "Service Unavailable")
        assertTrue(err is AdbDeviceIdentityResult.Error)
        val e = err as AdbDeviceIdentityResult.Error
        assertEquals(503, e.statusCode)
        assertTrue(e.message.contains("503"))
    }
}
