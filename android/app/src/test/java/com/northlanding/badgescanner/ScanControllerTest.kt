package com.northlanding.badgescanner

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ScanControllerTest {
    private class FakeClient(
        var result: VerifyResult = VerifyResult.Invalid,
        private val gate: CompletableDeferred<Unit>? = null,
    ) : VerifyClient {
        var calls = 0
        var lastId: String? = null

        override suspend fun verify(registrationId: String): VerifyResult {
            calls++
            lastId = registrationId
            gate?.await()
            return result
        }
    }

    private class ThrowingClient(private val failure: Exception) : VerifyClient {
        override suspend fun verify(registrationId: String): VerifyResult = throw failure
    }

    private val id = "0123456789ab"

    @Test
    fun validBadgeShowsTheNameThenResets() = runTest {
        val client = FakeClient(VerifyResult.Valid("Casey Chains"))
        val controller = ScanController(client, this, resultDisplayMs = 4_000)

        controller.onScanned(id)
        runCurrent()
        assertEquals(ScanState.Valid("Casey Chains"), controller.state.value)

        advanceTimeBy(3_999)
        assertEquals(ScanState.Valid("Casey Chains"), controller.state.value)

        advanceTimeBy(2)
        runCurrent()
        assertEquals(ScanState.Scanning, controller.state.value)
    }

    @Test
    fun invalidBadgeShowsInvalid() = runTest {
        val client = FakeClient(VerifyResult.Invalid)
        val controller = ScanController(client, this)

        controller.onScanned(id)
        runCurrent()
        assertEquals(ScanState.Invalid, controller.state.value)
    }

    @Test
    fun networkFailureShowsErrorNotInvalid() = runTest {
        val client = FakeClient(VerifyResult.Error)
        val controller = ScanController(client, this)

        controller.onScanned(id)
        runCurrent()
        assertEquals(ScanState.Error, controller.state.value)
    }

    @Test
    fun aCodeThatIsNotARegistrationIdIsInvalidWithoutCallingTheServer() = runTest {
        val client = FakeClient(VerifyResult.Valid("Should Not Appear"))
        val controller = ScanController(client, this)

        controller.onScanned("https://www.pdga.com/player/12345")
        runCurrent()

        assertEquals(ScanState.Invalid, controller.state.value)
        assertEquals(0, client.calls)
    }

    @Test
    fun surroundingWhitespaceInTheCodeIsIgnored() = runTest {
        val client = FakeClient(VerifyResult.Valid("Casey Chains"))
        val controller = ScanController(client, this)

        controller.onScanned("  $id\n")
        runCurrent()

        assertEquals(id, client.lastId)
        assertEquals(ScanState.Valid("Casey Chains"), controller.state.value)
    }

    @Test
    fun scansAreIgnoredWhileCheckingAndWhileAResultShows() = runTest {
        val gate = CompletableDeferred<Unit>()
        val client = FakeClient(VerifyResult.Valid("Casey Chains"), gate)
        val controller = ScanController(client, this)

        controller.onScanned(id)
        controller.onScanned(id) // same frame burst while checking
        runCurrent()
        assertEquals(ScanState.Checking, controller.state.value)
        assertEquals(1, client.calls)

        gate.complete(Unit)
        runCurrent()
        controller.onScanned("aaaaaaaaaaaa") // another badge while the result is on screen
        runCurrent()
        assertEquals(1, client.calls)
        assertEquals(ScanState.Valid("Casey Chains"), controller.state.value)
    }

    @Test
    fun tappingResetReturnsToScanningAndAllowsTheNextBadge() = runTest {
        val client = FakeClient(VerifyResult.Valid("Casey Chains"))
        val controller = ScanController(client, this)

        controller.onScanned(id)
        runCurrent()
        controller.reset()
        assertEquals(ScanState.Scanning, controller.state.value)

        controller.onScanned("aaaaaaaaaaaa")
        runCurrent()
        assertEquals(2, client.calls)
    }

    @Test
    fun anUnexpectedExceptionFromTheClientShowsErrorInsteadOfStickingOnChecking() = runTest {
        val controller = ScanController(ThrowingClient(IllegalArgumentException("bad url")), this)

        controller.onScanned(id)
        runCurrent()

        assertEquals(ScanState.Error, controller.state.value)
    }
}
