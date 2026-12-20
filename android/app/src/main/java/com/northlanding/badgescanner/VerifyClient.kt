package com.northlanding.badgescanner

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL

interface VerifyClient {
    suspend fun verify(registrationId: String): VerifyResult
}

/**
 * Calls the badge service. The service runs on Fly.io and scales to zero, so the
 * first request after idle can take many seconds; the timeouts are generous and
 * [warmUp] lets the app wake the machine before the first scan.
 */
class HttpVerifyClient(
    baseUrl: String,
    private val timeoutMs: Int = 30_000,
) : VerifyClient {
    private val base = baseUrl.trimEnd('/')

    /** [registrationId] must already satisfy [isRegistrationId]; it is put in the path as is. */
    override suspend fun verify(registrationId: String): VerifyResult = withContext(Dispatchers.IO) {
        try {
            get("$base/api/verify/$registrationId") { code, body -> parseVerifyResponse(code, body) }
        } catch (e: IOException) {
            VerifyResult.Error
        }
    }

    /** Fire-and-forget request that starts the machine. Failures are irrelevant. */
    suspend fun warmUp() {
        withContext(Dispatchers.IO) {
            try {
                get("$base/healthz") { _, _ -> Unit }
            } catch (e: IOException) {
                // Nothing to do: the first real scan simply waits for the machine.
            }
        }
    }

    private fun <T> get(url: String, handle: (Int, String) -> T): T {
        val connection = URL(url).openConnection() as HttpURLConnection
        try {
            connection.requestMethod = "GET"
            connection.connectTimeout = timeoutMs
            connection.readTimeout = timeoutMs
            connection.setRequestProperty("Accept", "application/json")
            val code = connection.responseCode
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            val body = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
            return handle(code, body)
        } finally {
            connection.disconnect()
        }
    }
}
