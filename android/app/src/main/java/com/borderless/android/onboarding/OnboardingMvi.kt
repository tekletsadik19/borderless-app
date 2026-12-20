package com.borderless.android.onboarding

import kotlinx.coroutines.flow.MutableStateFlow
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

/** Pure first-flow reducer boundary; transport effects are added next. */
class OnboardingMvi(private val previewCompletion: Boolean = false) {
    private val mutableState = MutableStateFlow(OnboardingUiState())
    val state: StateFlow<OnboardingUiState> = mutableState.asStateFlow()

    fun dispatch(action: OnboardingAction) {
        val current = mutableState.value
        mutableState.value = when (action) {
            OnboardingAction.CreateAccount -> current.copy(step = OnboardingStep.Phone, logIn = false, error = null)
            OnboardingAction.LogIn -> current.copy(step = OnboardingStep.Phone, logIn = true, error = null)

            is OnboardingAction.PhoneChanged -> current.copy(
                phone = action.value.filter(Char::isDigit).take(12),
                error = null,
            )

            is OnboardingAction.SelectCountry -> current.copy(country = action.country)

            OnboardingAction.SubmitPhone -> if (current.phone.length in 6..12) {
                current.copy(step = OnboardingStep.Otp, error = null)
            } else {
                current.copy(error = UiText(R.string.enter_a_valid_phone_number))
            }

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
}
