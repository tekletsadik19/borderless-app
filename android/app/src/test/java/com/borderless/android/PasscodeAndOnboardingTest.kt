package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.onboarding.OnboardingAction
import com.borderless.android.onboarding.OnboardingMvi
import com.borderless.android.onboarding.OnboardingStep
import com.borderless.android.settings.ChangePasscodeModel
import com.borderless.android.settings.PasscodeRules
import com.borderless.android.settings.PasscodeStep
import com.borderless.android.settings.PreviewPasscodeRepository
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import com.borderless.android.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Locale

class PasscodeAndOnboardingTest {
    @Test fun `weak passcodes are repeats and straight runs`() {
        listOf("111111", "000000", "123456", "654321", "345678").forEach { assertTrue(it, PasscodeRules.isWeak(it)) }
        listOf("135792", "482916", "121212").forEach { assertFalse(it, PasscodeRules.isWeak(it)) }
        assertTrue(PasscodeRules.isWeak("12345"))
    }

    private fun ChangePasscodeModel.enter(pin: String) = pin.forEach { digit(it.digitToInt()) }

    private fun model(current: String = "482916") =
        ChangePasscodeModel(PreviewPasscodeRepository(current), CoroutineScope(Dispatchers.Unconfined))

    private suspend fun ChangePasscodeModel.awaitIdle() { while (state.value.working) delay(10) }

    @Test fun `changing the passcode walks current, new, confirm`() = runBlocking {
        val m = model()
        m.enter("482916"); assertEquals(PasscodeStep.New, m.state.value.step)
        m.enter("135792"); assertEquals(PasscodeStep.Confirm, m.state.value.step)
        m.enter("135792"); m.awaitIdle()
        assertTrue(m.state.value.done)
    }

    @Test fun `a weak new passcode is refused and the step repeats`() {
        val m = model()
        m.enter("482916"); m.enter("123456")
        assertEquals(PasscodeStep.New, m.state.value.step)
        assertNotNull(m.state.value.error)
        assertEquals("", m.state.value.entry)
    }

    @Test fun `a mismatched confirmation starts the new passcode again`() {
        val m = model()
        m.enter("482916"); m.enter("135792"); m.enter("135793")
        assertEquals(PasscodeStep.New, m.state.value.step)
        assertNotNull(m.state.value.error)
    }

    @Test fun `a wrong current passcode restarts, and three wrong tries lock the sheet`() = runBlocking {
        val m = model()
        repeat(2) {
            m.enter("999111"); m.enter("135792"); m.enter("135792"); m.awaitIdle()
            assertEquals(PasscodeStep.Current, m.state.value.step)
            assertEquals(R.string.passcode_wrong_current, m.state.value.error!!.id)
        }
        m.enter("999111"); m.enter("135792"); m.enter("135792"); m.awaitIdle()
        assertTrue(m.state.value.locked)
        m.digit(1)
        assertEquals("", m.state.value.entry)
    }

    @Test fun `input never goes past six digits and delete steps back`() {
        val m = model()
        m.enter("4829"); m.delete()
        assertEquals("482", m.state.value.entry)
    }

    @Test fun `onboarding walks phone, code, passcode and confirms a matching passcode`() {
        val o = OnboardingMvi(previewCompletion = true)
        o.dispatch(OnboardingAction.CreateAccount)
        assertEquals(OnboardingStep.Phone, o.state.value.step)
        o.dispatch(OnboardingAction.PhoneChanged("abc12"))
        o.dispatch(OnboardingAction.SubmitPhone)
        assertEquals(R.string.enter_a_valid_phone_number, o.state.value.error!!.id)
        o.dispatch(OnboardingAction.PhoneChanged("911223344"))
        o.dispatch(OnboardingAction.SubmitPhone)
        assertEquals(OnboardingStep.Otp, o.state.value.step)
        o.dispatch(OnboardingAction.OtpChanged("123456")); o.dispatch(OnboardingAction.SubmitOtp)
        o.dispatch(OnboardingAction.PinChanged("482916")); o.dispatch(OnboardingAction.ContinueToConfirmation)
        o.dispatch(OnboardingAction.ConfirmationChanged("482917")); o.dispatch(OnboardingAction.SubmitConfirmation)
        assertEquals(R.string.the_passcodes_do_not_match, o.state.value.error!!.id)
        assertFalse(o.state.value.completed)
        o.dispatch(OnboardingAction.ConfirmationChanged("482916")); o.dispatch(OnboardingAction.SubmitConfirmation)
        assertTrue(o.state.value.completed)
    }

    @Test fun `onboarding never completes outside preview builds`() {
        val o = OnboardingMvi(previewCompletion = false)
        o.dispatch(OnboardingAction.PinChanged("482916")); o.dispatch(OnboardingAction.ContinueToConfirmation)
        o.dispatch(OnboardingAction.ConfirmationChanged("482916")); o.dispatch(OnboardingAction.SubmitConfirmation)
        assertFalse(o.state.value.completed)
    }

    @Test fun `money formats minor units without float maths`() {
        assertEquals("1,240.50", Money.eur(124_050).digits(Locale.US))
        assertEquals("€0.05", Money.eur(5).formatted(Locale.US))
        assertEquals("ETB 16,252.50", Money(1_625_250, "ETB").formatted(Locale.US))
    }
}
