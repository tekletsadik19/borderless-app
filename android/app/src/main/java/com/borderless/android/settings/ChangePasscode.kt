package com.borderless.android.settings

import kotlinx.coroutines.CancellationException
import com.borderless.android.design.UiText
import com.borderless.android.R
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

sealed interface PasscodeResult {
    data object Changed : PasscodeResult
    data class WrongCurrent(val attemptsLeft: Int) : PasscodeResult
    data class LockedOut(val retryAfterMinutes: Int) : PasscodeResult
    data object WeakNew : PasscodeResult
    data object SameAsCurrent : PasscodeResult
    data object Network : PasscodeResult
}

/** Where the passcode lives. The real implementation is the identity service's change-PIN call. */
interface PasscodeRepository {
    suspend fun change(current: String, new: String): PasscodeResult
}

/** Preview fixture: the "server" holds the passcode chosen at sign-up and locks out after three wrong tries. */
class PreviewPasscodeRepository(private var current: String) : PasscodeRepository {
    private var wrong = 0
    override suspend fun change(current: String, new: String): PasscodeResult {
        delay(500)
        if (wrong >= 3) return PasscodeResult.LockedOut(15)
        if (current != this.current) { wrong++; return if (wrong >= 3) PasscodeResult.LockedOut(15) else PasscodeResult.WrongCurrent(3 - wrong) }
        if (PasscodeRules.isWeak(new)) return PasscodeResult.WeakNew
        if (new == current) return PasscodeResult.SameAsCurrent
        wrong = 0; this.current = new
        return PasscodeResult.Changed
    }
}

object PasscodeRules {
    const val LENGTH = 6

    /** Repeats (111111) and straight runs (123456, 654321) are too easy to guess. */
    fun isWeak(pin: String): Boolean {
        if (pin.length != LENGTH || pin.any { it !in '0'..'9' }) return true
        if (pin.all { it == pin[0] }) return true
        val steps = pin.zipWithNext { a, b -> b - a }
        return steps.all { it == 1 } || steps.all { it == -1 }
    }
}

enum class PasscodeStep { Current, New, Confirm }

data class ChangePasscodeState(
    val step: PasscodeStep = PasscodeStep.Current,
    val entry: String = "",
    val current: String = "",
    val new: String = "",
    val error: UiText? = null,
    val working: Boolean = false,
    val done: Boolean = false,
    val locked: Boolean = false,
)

/** Current passcode, then a new one, then the new one again. Each step moves on by itself at six digits, like iOS. */
class ChangePasscodeModel(private val repository: PasscodeRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(ChangePasscodeState())
    val state: StateFlow<ChangePasscodeState> = mutable.asStateFlow()

    fun digit(d: Int) {
        val s = mutable.value
        if (s.working || s.done || s.locked || s.entry.length >= PasscodeRules.LENGTH) return
        mutable.value = s.copy(entry = s.entry + d, error = null)
        if (mutable.value.entry.length == PasscodeRules.LENGTH) advance()
    }

    fun delete() = mutable.update { if (it.working || it.done || it.locked) it else it.copy(entry = it.entry.dropLast(1), error = null) }

    private fun advance() {
        val s = mutable.value
        when (s.step) {
            PasscodeStep.Current -> mutable.value = s.copy(step = PasscodeStep.New, current = s.entry, entry = "")
            PasscodeStep.New -> mutable.value = if (PasscodeRules.isWeak(s.entry)) s.copy(entry = "", error = UiText(R.string.that_passcode_is_too_easy_to_guess_don_t))
            else if (s.entry == s.current) s.copy(entry = "", error = UiText(R.string.your_new_passcode_must_be_different_from))
            else s.copy(step = PasscodeStep.Confirm, new = s.entry, entry = "")
            PasscodeStep.Confirm -> if (s.entry != s.new) {
                mutable.value = s.copy(step = PasscodeStep.New, entry = "", new = "", error = UiText(R.string.the_passcodes_didn_t_match_create_your_n))
            } else submit(s)
        }
    }

    private fun submit(s: ChangePasscodeState) {
        mutable.value = s.copy(working = true)
        scope.launch {
            val result = try { repository.change(s.current, s.new) } catch (e: CancellationException) { throw e } catch (_: Exception) { PasscodeResult.Network }
            mutable.value = when (result) {
                PasscodeResult.Changed -> s.copy(working = false, done = true, entry = "")
                is PasscodeResult.WrongCurrent -> ChangePasscodeState(error = UiText(R.string.passcode_wrong_current, result.attemptsLeft))
                is PasscodeResult.LockedOut -> ChangePasscodeState(locked = true, error = UiText(R.string.passcode_locked_out, result.retryAfterMinutes))
                PasscodeResult.WeakNew -> ChangePasscodeState(step = PasscodeStep.New, current = s.current, error = UiText(R.string.that_passcode_is_too_easy_to_guess_don_t))
                PasscodeResult.SameAsCurrent -> ChangePasscodeState(step = PasscodeStep.New, current = s.current, error = UiText(R.string.your_new_passcode_must_be_different_from))
                PasscodeResult.Network -> ChangePasscodeState(step = PasscodeStep.Confirm, current = s.current, new = s.new, error = UiText(R.string.something_went_wrong_check_your_connecti))
            }
        }
    }
}
