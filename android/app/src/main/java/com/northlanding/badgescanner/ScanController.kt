package com.northlanding.badgescanner

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

sealed interface ScanState {
    data object Scanning : ScanState
    data object Checking : ScanState
    data class Valid(val name: String) : ScanState
    data object Invalid : ScanState
    data object Error : ScanState
}

/**
 * Turns camera detections into on-screen results.
 *
 * Only one badge is handled at a time: while a check is running or a result is on
 * screen, further detections are ignored, so a steady camera frame cannot fire a
 * request per frame. The result clears itself after [resultDisplayMs] or on [reset].
 */
class ScanController(
    private val client: VerifyClient,
    private val scope: CoroutineScope,
    private val resultDisplayMs: Long = 4_000,
) {
    private val _state = MutableStateFlow<ScanState>(ScanState.Scanning)
    val state: StateFlow<ScanState> = _state.asStateFlow()

    private var resetJob: Job? = null

    /** Safe to call from any thread, on every detected frame. */
    fun onScanned(raw: String) {
        val id = raw.trim()
        if (!isRegistrationId(id)) {
            // Not one of our QR codes (for example an old badge that still links to
            // a PDGA page), so there is nothing to ask the server.
            if (_state.compareAndSet(ScanState.Scanning, ScanState.Invalid)) scheduleReset()
            return
        }
        if (!_state.compareAndSet(ScanState.Scanning, ScanState.Checking)) return

        scope.launch {
            // Whatever the client throws, the state must leave Checking.
            val result = try {
                client.verify(id)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                VerifyResult.Error
            }
            _state.value = when (result) {
                is VerifyResult.Valid -> ScanState.Valid(result.name)
                VerifyResult.Invalid -> ScanState.Invalid
                VerifyResult.Error -> ScanState.Error
            }
            scheduleReset()
        }
    }

    /** Dismisses a result and starts scanning again. Ignored while a check is running. */
    fun reset() {
        if (_state.value == ScanState.Checking) return
        resetJob?.cancel()
        _state.value = ScanState.Scanning
    }

    private fun scheduleReset() {
        resetJob?.cancel()
        resetJob = scope.launch {
            delay(resultDisplayMs)
            _state.value = ScanState.Scanning
        }
    }
}
