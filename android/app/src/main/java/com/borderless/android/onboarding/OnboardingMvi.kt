package com.borderless.android.onboarding

import kotlinx.coroutines.flow.MutableStateFlow
import com.borderless.android.design.UiText
import com.borderless.android.R
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

enum class OnboardingStep { Welcome, Phone, Otp, CreatePasscode, ConfirmPasscode }

data class OnboardingUiState(
    val step: OnboardingStep = OnboardingStep.Welcome,
    val country: Country = Country.deviceDefault,
    val logIn: Boolean = false,
    val phone: String = "",
    val otp: String = "",
    val pin: String = "",
    val confirmation: String = "",
    val error: UiText? = null,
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
    data class ConfirmationChanged(val value: String) : OnboardingAction
    data object SubmitConfirmation : OnboardingAction
    /** Clears a wrong confirmation after its shake, keeping the error message visible. */
    data object ResetConfirmation : OnboardingAction
    data object Back : OnboardingAction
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
                current.copy(step = OnboardingStep.CreatePasscode, error = null)
            } else {
                current.copy(error = UiText(R.string.enter_the_6_digit_code))
            }

            is OnboardingAction.PinChanged -> current.copy(
                pin = action.value.filter(Char::isDigit).take(6),
                error = null,
            )

            OnboardingAction.ContinueToConfirmation -> if (current.pin.length == 6) {
                current.copy(step = OnboardingStep.ConfirmPasscode, error = null)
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
                previewCompletion -> current.copy(completed = true, error = null)
                else -> current.copy(error = UiText(R.string.identity_transport_is_ready_account_crea))
            }

            OnboardingAction.ResetConfirmation -> current.copy(confirmation = "")

            OnboardingAction.Back -> when (current.step) {
                OnboardingStep.Welcome -> current
                OnboardingStep.Phone -> current.copy(step = OnboardingStep.Welcome, error = null)
                OnboardingStep.Otp -> current.copy(step = OnboardingStep.Phone, error = null)
                OnboardingStep.CreatePasscode -> current.copy(step = OnboardingStep.Otp, error = null)
                OnboardingStep.ConfirmPasscode -> current.copy(step = OnboardingStep.CreatePasscode, error = null)
            }
        }
    }
}
