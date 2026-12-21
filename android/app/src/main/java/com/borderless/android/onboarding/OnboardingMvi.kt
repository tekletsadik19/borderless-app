package com.borderless.android.onboarding

import com.borderless.android.identity.AuthSession
import com.borderless.android.identity.IdentityException
import com.borderless.android.identity.IdentityFailure
import com.borderless.android.identity.OtpVerification
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import com.borderless.android.design.UiText
import com.borderless.android.R
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

enum class OnboardingStep { Welcome, Phone, Otp, EnterPasscode, CreatePasscode, ConfirmPasscode, PersonalDetails, Verification, Biometrics, Notifications }

enum class DateProblem { NotADate, NotAnAdult }

/**
 * The personal-details form as typed (iOS `DetailsDraft`). The date is kept as digits, so a half-typed date can be
 * held, and shown as "14/03/1990" with the slashes added as digits arrive.
 */
data class DetailsDraft(val firstName: String = "", val lastName: String = "", val dateDigits: String = "", val country: Country = Country.deviceDefault) {
    val dateText: String get() = dateDigits.mapIndexed { i, ch -> if (i == 2 || i == 4) "/$ch" else "$ch" }.joinToString("")

    private fun birthDate(): java.time.LocalDate? {
        if (dateDigits.length != 8) return null
        return runCatching { java.time.LocalDate.of(dateDigits.substring(4).toInt(), dateDigits.substring(2, 4).toInt(), dateDigits.substring(0, 2).toInt()) }.getOrNull()
    }

    /** A fully typed date that cannot be right, worth telling the person about. */
    fun dateProblem(today: java.time.LocalDate): DateProblem? {
        if (dateDigits.length != 8) return null
        val born = birthDate() ?: return DateProblem.NotADate
        return if (born.plusYears(18).isAfter(today)) DateProblem.NotAnAdult else null
    }

    fun stored(): com.borderless.android.profile.StoredDetails = com.borderless.android.profile.StoredDetails(
        firstName.trim(), lastName.trim(), dateDigits.substring(4).toInt(), dateDigits.substring(2, 4).toInt(), dateDigits.substring(0, 2).toInt(), country.regionCode,
    )

    fun isComplete(today: java.time.LocalDate) = firstName.isNotBlank() && lastName.isNotBlank() && birthDate() != null && dateProblem(today) == null
}

data class OnboardingUiState(
    val step: OnboardingStep = OnboardingStep.Welcome,
    val country: Country = Country.deviceDefault,
    val logIn: Boolean = false,
    /** "Forgot passcode?": a new one is created and the old one stops working (iOS `isResetting`). */
    val resetting: Boolean = false,
    val phone: String = "",
    val otp: String = "",
    val pin: String = "",
    val confirmation: String = "",
    val error: UiText? = null,
    val details: DetailsDraft = DetailsDraft(),
    val biometrics: Boolean = false,
    /** Preview builds only: set when the passcode is confirmed, until account creation is wired. */
    val completed: Boolean = false,
    /** The digits are a real number for the chosen country. */
    val phoneValid: Boolean = false,
    /** Enough digits are typed and it still isn't a real number: say so. */
    val phoneWrong: Boolean = false,
    /** A server call is in flight: the buttons wait and the digits don't take new input. */
    val busy: Boolean = false,
    /** Set once the account is signed in with a real backend. */
    val session: AuthSession? = null,
) {
    /** "+31 612 345 678": grouped for reading, never for sending. */
    val displayPhone: String
        get() = (listOf("+${country.dialCode}") + phone.trimStart('0').chunked(3)).joinToString(" ")
}

sealed interface OnboardingAction {
    data object CreateAccount : OnboardingAction
    data object LogIn : OnboardingAction
    data class PhoneChanged(val value: String) : OnboardingAction
    data class SelectCountry(val country: Country) : OnboardingAction
    data object SubmitPhone : OnboardingAction
    data class OtpChanged(val value: String) : OnboardingAction
    data object SubmitOtp : OnboardingAction
    /** "Resend code": asks the server for another one. */
    data object ResendCode : OnboardingAction
    data class PinChanged(val value: String) : OnboardingAction
    data object ContinueToConfirmation : OnboardingAction
    /** A returning user typed all six digits of their passcode. */
    data object SubmitEntry : OnboardingAction
    data object ForgotPasscode : OnboardingAction
    data class ConfirmationChanged(val value: String) : OnboardingAction
    data object SubmitConfirmation : OnboardingAction
    /** Clears a wrong confirmation after its shake, keeping the error message visible. */
    data object ResetConfirmation : OnboardingAction
    data object Back : OnboardingAction
    data class EditDetails(val first: String? = null, val last: String? = null, val date: String? = null, val country: Country? = null) : OnboardingAction
    data class SubmitDetails(val today: java.time.LocalDate) : OnboardingAction
    /** The identity check is over, finished or skipped. */
    data object VerificationClosed : OnboardingAction
    data class BiometricsResolved(val enabled: Boolean) : OnboardingAction
    data object NotificationsResolved : OnboardingAction
}

/**
 * First-flow reducer. With a [backend] the server steps (code, passcode, account) run on [scope] and their results are
 * folded back in; without one (preview builds) the same screens run against nothing.
 */
class OnboardingMvi(
    private val previewCompletion: Boolean = false,
    private val backend: OnboardingBackend? = null,
    private val scope: CoroutineScope? = null,
    private val phoneRules: PhoneRules = LengthOnlyPhoneRules,
) {
    private val mutableState = MutableStateFlow(OnboardingUiState())
    val state: StateFlow<OnboardingUiState> = mutableState.asStateFlow()
    private var otpRequestId: String? = null
    private var verification: OtpVerification? = null

    /** The server flow is on only when both a backend and somewhere to run it exist. */
    private val live get() = backend != null && scope != null

    private fun e164(s: OnboardingUiState) = phoneRules.e164(s.country, s.phone) ?: "+${s.country.dialCode}${s.phone.trimStart('0')}"

    private fun judged(s: OnboardingUiState): OnboardingUiState {
        val valid = phoneRules.e164(s.country, s.phone) != null
        return s.copy(phoneValid = valid, phoneWrong = !valid && s.phone.isNotEmpty() && phoneRules.longEnoughToJudge(s.country, s.phone))
    }

    private fun failureText(f: IdentityFailure) = UiText(when (f) {
        IdentityFailure.InvalidCode -> R.string.that_code_isn_t_right_try_again
        IdentityFailure.WeakPin -> R.string.that_passcode_is_too_easy_to_guess_don_t
        IdentityFailure.WrongPin -> R.string.that_passcode_isn_t_right_try_again
        IdentityFailure.TooManyAttempts -> R.string.too_many_attempts_wait_a_bit_and_try_again
        IdentityFailure.DeviceAlreadyRegistered -> R.string.this_phone_is_already_linked_to_another_a
        IdentityFailure.Network -> R.string.something_went_wrong_check_your_connecti
    })

    /** Runs one server call; [onSuccess] and [onFailure] edit the state it comes back to. */
    private fun <T> call(work: suspend () -> T, onSuccess: (OnboardingUiState, T) -> OnboardingUiState, onFailure: (OnboardingUiState, IdentityFailure) -> OnboardingUiState) {
        mutableState.update { it.copy(busy = true, error = null) }
        scope!!.launch {
            val result = try { Result.success(work()) } catch (e: IdentityException) { Result.failure(e) } catch (e: java.io.IOException) { Result.failure(IdentityException(IdentityFailure.Network, e)) }
            mutableState.update { cur ->
                val done = cur.copy(busy = false)
                result.fold({ onSuccess(done, it) }, { onFailure(done, (it as? IdentityException)?.failure ?: IdentityFailure.Network) })
            }
        }
    }

    private fun requestOtp(current: OnboardingUiState) = call(
        { backend!!.requestOtp(e164(current)) },
        { s, r -> otpRequestId = r.requestId; s.copy(step = OnboardingStep.Otp, otp = "") },
        { s, f -> s.copy(error = failureText(f)) },
    )

    private fun verifyOtp(current: OnboardingUiState) = call(
        { backend!!.verifyOtp(otpRequestId ?: error("no code was requested"), current.otp) },
        { s, v ->
            verification = v
            // The server decides: a number it knows logs in, a new one makes a passcode, whichever button was pressed first.
            s.copy(step = if (v.isNewUser) OnboardingStep.CreatePasscode else OnboardingStep.EnterPasscode, logIn = !v.isNewUser, pin = "", confirmation = "", resetting = false)
        },
        { s, f -> s.copy(otp = "", error = failureText(f)) },
    )

    private fun createAccount(current: OnboardingUiState) {
        val v = verification ?: return
        if (current.resetting) call(
            { backend!!.resetPin(v, current.pin) },
            { s, session -> s.copy(step = OnboardingStep.Biometrics, session = session, resetting = false) },
            { s, f -> s.copy(step = OnboardingStep.CreatePasscode, pin = "", confirmation = "", error = failureText(f)) },
        ) else call(
            { backend!!.createAccount(v, current.pin) },
            { s, session -> s.copy(step = OnboardingStep.PersonalDetails, session = session) },
            { s, f -> s.copy(step = OnboardingStep.CreatePasscode, pin = "", confirmation = "", error = failureText(f)) },
        )
    }

    private fun logIn(current: OnboardingUiState) {
        val v = verification ?: return
        call(
            { backend!!.logIn(v, current.pin) },
            { s, session -> s.copy(step = OnboardingStep.Biometrics, session = session) },
            { s, f -> s.copy(pin = "", error = failureText(f)) },
        )
    }

    /** A saved session was accepted on launch: skip sign-in and go straight into the app. */
    fun resume(session: AuthSession) { mutableState.update { it.copy(session = session, completed = true) } }

    fun dispatch(action: OnboardingAction) {
        val current = mutableState.value
        // A call is out: nothing else is taken until it answers, so a double tap can't send it twice.
        if (current.busy) return
        if (live) when {
            action == OnboardingAction.SubmitPhone && current.phoneValid -> return requestOtp(current)
            action == OnboardingAction.SubmitOtp && current.otp.length == 6 -> return verifyOtp(current)
            action == OnboardingAction.ResendCode && current.step == OnboardingStep.Otp -> return requestOtp(current)
            action == OnboardingAction.SubmitConfirmation && current.pin.length == 6 && current.pin == current.confirmation -> return createAccount(current)
            action == OnboardingAction.SubmitEntry && current.step == OnboardingStep.EnterPasscode && current.pin.length == 6 -> return logIn(current)
        }
        mutableState.value = reduce(current, action)
    }

    private fun reduce(current: OnboardingUiState, action: OnboardingAction): OnboardingUiState = when (action) {

            OnboardingAction.CreateAccount -> current.copy(step = OnboardingStep.Phone, logIn = false, error = null)
            OnboardingAction.LogIn -> current.copy(step = OnboardingStep.Phone, logIn = true, error = null)

            is OnboardingAction.PhoneChanged -> judged(current.copy(
                phone = action.value.filter(Char::isDigit).take(15),
                error = null,
            ))

            is OnboardingAction.SelectCountry -> judged(current.copy(country = action.country))

            OnboardingAction.SubmitPhone -> if (current.phoneValid) {
                current.copy(step = OnboardingStep.Otp, error = null)
            } else {
                current.copy(error = UiText(R.string.enter_a_valid_phone_number))
            }

            OnboardingAction.ResendCode -> current

            is OnboardingAction.OtpChanged -> current.copy(
                otp = action.value.filter(Char::isDigit).take(6),
                error = null,
            )

            OnboardingAction.SubmitOtp -> if (current.otp.length == 6) {
                // An existing account proves itself with its passcode; a new one makes a passcode (iOS `enterPasscodeFlow`).
                current.copy(step = if (current.logIn) OnboardingStep.EnterPasscode else OnboardingStep.CreatePasscode, pin = "", confirmation = "", resetting = false, error = null)
            } else {
                current.copy(error = UiText(R.string.enter_the_6_digit_code))
            }

            is OnboardingAction.PinChanged -> current.copy(
                pin = action.value.filter(Char::isDigit).take(6),
                error = null,
            )

            OnboardingAction.ContinueToConfirmation -> if (current.pin.length == 6) {
                // Repeats and runs are refused up front, as on iOS.
                if (com.borderless.android.settings.PasscodeRules.isWeak(current.pin)) current.copy(pin = "", error = UiText(R.string.that_passcode_is_too_easy_to_guess_don_t))
                else current.copy(step = OnboardingStep.ConfirmPasscode, error = null)
            } else {
                current.copy(error = UiText(R.string.choose_a_6_digit_passcode))
            }

            is OnboardingAction.ConfirmationChanged -> current.copy(
                confirmation = action.value.filter(Char::isDigit).take(6),
                error = null,
            )

            OnboardingAction.SubmitConfirmation -> when {
                current.pin.length != 6 -> current.copy(error = UiText(R.string.choose_a_6_digit_passcode))
                current.pin != current.confirmation -> current.copy(error = UiText(R.string.the_passcodes_do_not_match))
                previewCompletion -> current.copy(step = if (current.logIn) OnboardingStep.Biometrics else OnboardingStep.PersonalDetails, error = null)
                else -> current.copy(error = UiText(R.string.identity_transport_is_ready_account_crea))
            }

            // Preview builds have no account to check against, so a returning user is let in; the real client compares on the server.
            OnboardingAction.SubmitEntry -> if (current.step == OnboardingStep.EnterPasscode && current.pin.length == 6 && previewCompletion) current.copy(step = OnboardingStep.Biometrics, error = null) else current

            OnboardingAction.ForgotPasscode -> if (current.step == OnboardingStep.EnterPasscode) current.copy(step = OnboardingStep.CreatePasscode, resetting = true, pin = "", confirmation = "", error = null) else current

            OnboardingAction.ResetConfirmation -> current.copy(confirmation = "")

            OnboardingAction.Back -> when (current.step) {
                OnboardingStep.Welcome -> current
                OnboardingStep.Phone -> current.copy(step = OnboardingStep.Welcome, error = null)
                OnboardingStep.Otp -> current.copy(step = OnboardingStep.Phone, error = null)
                OnboardingStep.EnterPasscode -> current.copy(step = OnboardingStep.Otp, pin = "", error = null)
                OnboardingStep.CreatePasscode ->
                    if (current.resetting) current.copy(step = OnboardingStep.EnterPasscode, resetting = false, pin = "", error = null)
                    else current.copy(step = OnboardingStep.Otp, error = null)
                OnboardingStep.ConfirmPasscode -> current.copy(step = OnboardingStep.CreatePasscode, confirmation = "", error = null)
                // Once the account exists there is no going back, as on iOS.
                OnboardingStep.PersonalDetails, OnboardingStep.Verification, OnboardingStep.Biometrics, OnboardingStep.Notifications -> current
            }

            is OnboardingAction.EditDetails -> current.copy(details = current.details.copy(
                firstName = action.first?.take(60) ?: current.details.firstName,
                lastName = action.last?.take(60) ?: current.details.lastName,
                dateDigits = action.date?.filter { it in '0'..'9' }?.take(8) ?: current.details.dateDigits,
                country = action.country ?: current.details.country,
            ))

            is OnboardingAction.SubmitDetails -> if (current.step == OnboardingStep.PersonalDetails && current.details.isComplete(action.today)) current.copy(step = OnboardingStep.Verification) else current
            OnboardingAction.VerificationClosed -> if (current.step == OnboardingStep.Verification) current.copy(step = OnboardingStep.Biometrics) else current
            is OnboardingAction.BiometricsResolved -> if (current.step == OnboardingStep.Biometrics) current.copy(step = OnboardingStep.Notifications, biometrics = action.enabled) else current
            OnboardingAction.NotificationsResolved -> if (current.step == OnboardingStep.Notifications) current.copy(completed = true) else current
        }
}
