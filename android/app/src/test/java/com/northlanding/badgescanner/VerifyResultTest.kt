package com.northlanding.badgescanner

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VerifyResultTest {
    @Test
    fun validResponseCarriesTheName() {
        val result = parseVerifyResponse(200, """{"status":"valid","name":"Casey Chains"}""")
        assertEquals(VerifyResult.Valid("Casey Chains"), result)
    }

    @Test
    fun invalidResponseIsInvalid() {
        assertEquals(VerifyResult.Invalid, parseVerifyResponse(200, """{"status":"invalid"}"""))
    }

    @Test
    fun validWithoutANameIsAnErrorNotGreen() {
        assertEquals(VerifyResult.Error, parseVerifyResponse(200, """{"status":"valid"}"""))
        assertEquals(VerifyResult.Error, parseVerifyResponse(200, """{"status":"valid","name":"  "}"""))
    }

    @Test
    fun unavailableAndServerErrorsAreErrors() {
        assertEquals(VerifyResult.Error, parseVerifyResponse(503, """{"status":"unavailable"}"""))
        assertEquals(VerifyResult.Error, parseVerifyResponse(500, "boom"))
        assertEquals(VerifyResult.Error, parseVerifyResponse(404, ""))
    }

    @Test
    fun unknownStatusAndGarbageAreErrors() {
        assertEquals(VerifyResult.Error, parseVerifyResponse(200, """{"status":"maybe"}"""))
        assertEquals(VerifyResult.Error, parseVerifyResponse(200, "not json"))
        assertEquals(VerifyResult.Error, parseVerifyResponse(200, ""))
    }

    @Test
    fun registrationIdsAreTwelveLowercaseHexCharacters() {
        assertTrue(isRegistrationId("0123456789ab"))
        assertFalse(isRegistrationId("0123456789AB"))
        assertFalse(isRegistrationId("0123456789a"))
        assertFalse(isRegistrationId("0123456789abc"))
        assertFalse(isRegistrationId("https://www.pdga.com/player/12345"))
        assertFalse(isRegistrationId(""))
    }
}
