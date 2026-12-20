package com.borderless.android

import com.borderless.android.settings.PreviewTrustedDevicesRepository
import com.borderless.android.settings.TrustedDevicesModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class TrustedDevicesTest {
    @Test fun `this phone leads and another device can be removed but this one cannot`() = runTest {
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val model = TrustedDevicesModel(PreviewTrustedDevicesRepository("Pixel"), scope)
        model.load(); scope.advanceUntilIdle()
        val devices = model.state.value.devices
        assertEquals(3, devices.size); assertTrue(devices.first().isCurrent)
        model.remove(devices.first()); scope.advanceUntilIdle()
        assertEquals(3, model.state.value.devices.size)
        model.remove(devices.last()); scope.advanceUntilIdle()
        assertEquals(2, model.state.value.devices.size)
    }
}
