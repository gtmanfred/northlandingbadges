package com.northlanding.badgescanner

import org.json.JSONException
import org.json.JSONObject

/** What the server (or the scanner itself) decided about one scanned code. */
sealed interface VerifyResult {
    data class Valid(val name: String) : VerifyResult
    data object Invalid : VerifyResult

    /** The answer is unknown: network failure, timeout, server error or an unreadable reply. */
    data object Error : VerifyResult
}

private val REGISTRATION_ID = Regex("^[0-9a-f]{12}$")

/** A badge QR encodes exactly the 12 lowercase hex character registration ID. */
fun isRegistrationId(raw: String): Boolean = REGISTRATION_ID.matches(raw)

/**
 * Turns the verify endpoint's reply into a result. Anything that is not a clear
 * "valid with a name" or "invalid" is an [VerifyResult.Error], so garbage never
 * paints the screen green.
 */
fun parseVerifyResponse(httpStatus: Int, body: String): VerifyResult {
    if (httpStatus != 200) return VerifyResult.Error
    return try {
        val json = JSONObject(body)
        when (json.optString("status")) {
            "valid" -> {
                val name = json.optString("name").trim()
                if (name.isEmpty()) VerifyResult.Error else VerifyResult.Valid(name)
            }
            "invalid" -> VerifyResult.Invalid
            else -> VerifyResult.Error
        }
    } catch (e: JSONException) {
        VerifyResult.Error
    }
}
