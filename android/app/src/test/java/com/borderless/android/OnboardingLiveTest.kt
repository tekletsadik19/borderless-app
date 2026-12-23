package com.borderless.android

import com.borderless.android.identity.AuthSession
import com.borderless.android.identity.IdentityException
import com.borderless.android.identity.IdentityFailure
import com.borderless.android.identity.OtpRequest
import com.borderless.android.identity.OtpVerification
import com.borderless.android.identity.SimulatedDeviceAttester
import com.borderless.android.onboarding.OnboardingAction
import com.borderless.android.onboarding.OnboardingBackend
import com.borderless.android.onboarding.OnboardingMvi
import com.borderless.android.onboarding.OnboardingStep
import java.security.MessageDigest
import java.util.Base64
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class OnboardingLiveTest {
    private val session = AuthSession("u1", "access", "refresh", 0)

    private class Fake(var newUser: Boolean, var failure: IdentityFailure? = null) : OnboardingBackend {
        val calls = mutableListOf<String>()
        private fun maybeFail() { failure?.let { throw IdentityException(it) } }
        override suspend fun requestOtp(e164: String) = OtpRequest("req", 30).also { calls += "otp $e164" }
        override suspend fun verifyOtp(requestId: String, code: String): OtpVerification { calls += "verify $code"; maybeFail(); return OtpVerification(newUser, "pre") }
        override suspend fun createAccount(verification: OtpVerification, pin: String): AuthSession { calls += "create $pin"; maybeFail(); return AuthSession("u1", "a", "r", 0) }
        override suspend fun logIn(verification: OtpVerification, pin: String): AuthSession { calls += "login $pin"; maybeFail(); return AuthSession("u1", "a", "r", 0) }
        override suspend fun resetPin(verification: OtpVerification, pin: String): AuthSession { calls += "reset $pin"; maybeFail(); return AuthSession("u1", "a", "r", 0) }
    }

    private fun flow(backend: Fake) = OnboardingMvi(previewCompletion = true, backend = backend, scope = CoroutineScope(Dispatchers.Unconfined))

    private fun OnboardingMvi.toCode(phone: String = "0612345678") {
        dispatch(OnboardingAction.CreateAccount)
        dispatch(OnboardingAction.PhoneChanged(phone))
        dispatch(OnboardingAction.SubmitPhone)
    }

    @Test fun phoneIsSentInInternationalFormWithoutTheTrunkZero() {
        val b = Fake(true); val m = flow(b)
        m.toCode()
        assertEquals(OnboardingStep.Otp, m.state.value.step)
        assertTrue(b.calls.single().startsWith("otp +") && !b.calls.single().contains("+310"))
    }

    @Test fun aNewNumberCreatesAnAccountAndLandsOnDetails() {
        val b = Fake(true); val m = flow(b)
        m.toCode()
        m.dispatch(OnboardingAction.OtpChanged("123456")); m.dispatch(OnboardingAction.SubmitOtp)
        assertEquals(OnboardingStep.CreatePasscode, m.state.value.step)
        m.dispatch(OnboardingAction.PinChanged("258025")); m.dispatch(OnboardingAction.ContinueToConfirmation)
        m.dispatch(OnboardingAction.ConfirmationChanged("258025")); m.dispatch(OnboardingAction.SubmitConfirmation)
        assertEquals(OnboardingStep.PersonalDetails, m.state.value.step)
        assertEquals("u1", m.state.value.session?.userId)
        assertTrue("create 258025" in b.calls)
    }

    @Test fun theServerDecidesLoginEvenWhenCreateWasPressed() {
        val b = Fake(false); val m = flow(b)
        m.toCode()
        m.dispatch(OnboardingAction.OtpChanged("123456")); m.dispatch(OnboardingAction.SubmitOtp)
        assertEquals(OnboardingStep.EnterPasscode, m.state.value.step)
        m.dispatch(OnboardingAction.PinChanged("258025")); m.dispatch(OnboardingAction.SubmitEntry)
        assertEquals(OnboardingStep.Biometrics, m.state.value.step)
    }

    @Test fun aWrongCodeClearsTheBoxesAndSaysSo() {
        val b = Fake(true, IdentityFailure.InvalidCode); val m = flow(b)
        m.toCode()
        m.dispatch(OnboardingAction.OtpChanged("000000")); m.dispatch(OnboardingAction.SubmitOtp)
        assertEquals(OnboardingStep.Otp, m.state.value.step)
        assertEquals("", m.state.value.otp)
        assertEquals(R.string.that_code_isn_t_right_try_again, m.state.value.error?.id)
    }

    @Test fun aWrongPasscodeStaysOnEntryAndClearsTheDigits() {
        val b = Fake(false); val m = flow(b)
        m.toCode()
        m.dispatch(OnboardingAction.OtpChanged("123456")); m.dispatch(OnboardingAction.SubmitOtp)
        b.failure = IdentityFailure.WrongPin
        m.dispatch(OnboardingAction.PinChanged("111222")); m.dispatch(OnboardingAction.SubmitEntry)
        assertEquals(OnboardingStep.EnterPasscode, m.state.value.step)
        assertEquals("", m.state.value.pin)
        assertNull(m.state.value.session)
    }

    @Test fun forgotPasscodeResetsThroughTheServer() {
        val b = Fake(false); val m = flow(b)
        m.toCode()
        m.dispatch(OnboardingAction.OtpChanged("123456")); m.dispatch(OnboardingAction.SubmitOtp)
        m.dispatch(OnboardingAction.ForgotPasscode)
        m.dispatch(OnboardingAction.PinChanged("258025")); m.dispatch(OnboardingAction.ContinueToConfirmation)
        m.dispatch(OnboardingAction.ConfirmationChanged("258025")); m.dispatch(OnboardingAction.SubmitConfirmation)
        assertTrue("reset 258025" in b.calls)
        assertEquals(OnboardingStep.Biometrics, m.state.value.step)
    }

    @Test fun theSimulatedAttestationVerifiesTheWayTheServerChecksIt() {
        val generator = java.security.KeyPairGenerator.getInstance("EC").apply { initialize(java.security.spec.ECGenParameterSpec("secp256r1")) }
        val a = SimulatedDeviceAttester { generator.generateKeyPair() }.attest()
        val statement = MessageDigest.getInstance("SHA-256").digest("borderless-dev-attestation-v1:${a.platform}:${a.publicKeyBase64}".toByteArray())
        val publicKey = java.security.KeyFactory.getInstance("EC").generatePublic(java.security.spec.X509EncodedKeySpec(Base64.getDecoder().decode(a.publicKeyBase64)))
        // The server hashes the statement once more (Go: ecdsa.VerifyASN1 over sha256(statement)), which is what SHA256withECDSA does.
        val verifier = java.security.Signature.getInstance("SHA256withECDSA").apply { initVerify(publicKey); update(statement) }
        assertEquals("ANDROID_PLAY_INTEGRITY", a.platform)
        assertTrue(verifier.verify(a.attestationObject))
    }
}

class PhoneRulesTest {
    private val dutchMobile = object : com.borderless.android.onboarding.PhoneRules {
        override fun e164(country: com.borderless.android.onboarding.Country, digits: String) = if (digits.trimStart('0').matches(Regex("6\\d{8}"))) "+31${digits.trimStart('0')}" else null
        override fun longEnoughToJudge(country: com.borderless.android.onboarding.Country, digits: String) = digits.trimStart('0').length >= 9
    }

    private fun flow() = OnboardingMvi(previewCompletion = true, phoneRules = dutchMobile)

    @Test fun onlyARealNumberEnablesContinue() {
        val m = flow()
        m.dispatch(OnboardingAction.CreateAccount)
        m.dispatch(OnboardingAction.PhoneChanged("0612345"))
        assertTrue(!m.state.value.phoneValid && !m.state.value.phoneWrong)
        m.dispatch(OnboardingAction.PhoneChanged("0212345678"))
        assertTrue(!m.state.value.phoneValid && m.state.value.phoneWrong)
        m.dispatch(OnboardingAction.SubmitPhone)
        assertEquals(OnboardingStep.Phone, m.state.value.step)
        m.dispatch(OnboardingAction.PhoneChanged("0612345678"))
        assertTrue(m.state.value.phoneValid && !m.state.value.phoneWrong)
        m.dispatch(OnboardingAction.SubmitPhone)
        assertEquals(OnboardingStep.Otp, m.state.value.step)
    }
}
