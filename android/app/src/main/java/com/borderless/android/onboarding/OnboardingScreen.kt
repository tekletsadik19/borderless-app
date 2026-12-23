package com.borderless.android.onboarding

import com.borderless.android.R
import androidx.compose.ui.res.stringResource
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.foundation.layout.width
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.pressable
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.runtime.mutableLongStateOf
import com.borderless.android.design.FlagIcon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import com.borderless.android.design.BTextField
import com.borderless.android.design.AppPrefs
import com.borderless.android.profile.PreviewKycRepository
import com.borderless.android.profile.VerifyFlow
import com.borderless.android.profile.VerifyModel
import com.borderless.android.design.BGradient
import com.borderless.android.design.BPage
import com.borderless.android.design.SearchField
import com.borderless.android.settings.LanguageSheet
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.BorderlessMark
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.ErrorLine
import com.borderless.android.design.NumberPad
import com.borderless.android.design.OtpBoxes
import com.borderless.android.design.PinDots
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.UiText
import com.borderless.android.design.ScreenScaffold
import com.borderless.android.design.SurfaceCard
import com.borderless.android.design.bType
import com.borderless.android.design.brandGlow
import kotlinx.coroutines.delay

@Composable
fun OnboardingScreen(model: OnboardingMvi, prefs: AppPrefs, kyc: com.borderless.android.profile.KycRepository? = null) {
    val state by model.state.collectAsState()
    val dispatch = model::dispatch
    AnimatedContent(
        targetState = state.step,
        transitionSpec = {
            val forward = targetState.ordinal > initialState.ordinal
            (slideInHorizontally(slide()) { if (forward) it / 4 else -it / 4 } + fadeIn(androidx.compose.animation.core.tween(220)))
                .togetherWith(slideOutHorizontally(slide()) { if (forward) -it / 4 else it / 4 } + fadeOut(androidx.compose.animation.core.tween(160)))
        },
        modifier = Modifier.fillMaxSize().background(BTheme.colors.background),
        label = "onboarding",
    ) { step ->
        when (step) {
            OnboardingStep.Welcome -> Welcome(prefs, dispatch)
            OnboardingStep.Phone -> Phone(state, dispatch)
            OnboardingStep.Otp -> Otp(state, dispatch)
            OnboardingStep.EnterPasscode -> Passcode(state, dispatch, confirmation = false, entering = true)
            OnboardingStep.CreatePasscode -> Passcode(state, dispatch, confirmation = false)
            OnboardingStep.ConfirmPasscode -> Passcode(state, dispatch, confirmation = true)
            OnboardingStep.PersonalDetails -> PersonalDetails(state, dispatch)
            OnboardingStep.Verification -> {
                val scope = androidx.compose.runtime.rememberCoroutineScope()
                val model = remember { VerifyModel(kyc ?: PreviewKycRepository(), scope) }
                VerifyFlow(model, onClose = { dispatch(OnboardingAction.VerificationClosed) }, onFinished = {})
            }
            OnboardingStep.Biometrics -> Biometrics(prefs, dispatch)
            OnboardingStep.Notifications -> Notifications(dispatch)
        }
    }
}

private fun <T> slide(): androidx.compose.animation.core.FiniteAnimationSpec<T> =
    androidx.compose.animation.core.tween(280, easing = androidx.compose.animation.core.FastOutSlowInEasing)

@Composable
private fun Welcome(prefs: AppPrefs, dispatch: (OnboardingAction) -> Unit) {
    val c = BTheme.colors
    var pickingLanguage by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxSize().brandGlow(c)) {
        Column(
            Modifier.fillMaxSize().statusBarsPadding().navigationBarsPadding()
                .padding(horizontal = BSpacing.lg),
        ) {
            Row(Modifier.fillMaxWidth().height(BSize.topBar), verticalAlignment = Alignment.CenterVertically) {
                BorderlessMark(30.dp)
                Spacer(Modifier.size(BSpacing.xs))
                Text("Borderless", style = bType(BTypography.title), color = c.textPrimary)
                Spacer(Modifier.weight(1f))
                Row(
                    Modifier.heightIn(min = 40.dp).clip(CircleShape).background(c.surface).pressable({ pickingLanguage = true }).padding(horizontal = BSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Ph(PhIcon.globe, PhWeight.Bold, 16.dp, c.textPrimary)
                    Spacer(Modifier.width(BSpacing.xxs))
                    Text(prefs.language.nativeName, style = bType(BTypography.headline), color = c.textPrimary)
                    Spacer(Modifier.width(BSpacing.xxs))
                    Ph(PhIcon.caretDown, PhWeight.Bold, 12.dp, c.textPrimary)
                }
            }
            Spacer(Modifier.weight(1f))
            Text("Selam", style = bType(BTypography.headline), color = c.accent)
            Spacer(Modifier.height(BSpacing.sm))
            Text(stringResource(R.string.send_money_home), style = bType(BTypography.hero), color = c.textPrimary)
            Spacer(Modifier.height(BSpacing.sm))
            Text(
                stringResource(R.string.every_fee_shown_before_you_pay_follow_ev),
                style = bType(BTypography.body), color = c.textSecondary,
            )
            Spacer(Modifier.height(BSpacing.lg))
            SampleQuoteCard()
            Spacer(Modifier.weight(1f))
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs), modifier = Modifier.padding(bottom = BSpacing.md)) {
                PrimaryButton(stringResource(R.string.create_account)) { dispatch(OnboardingAction.CreateAccount) }
                PrimaryButton(stringResource(R.string.log_in), style = ButtonStyle.Outline) { dispatch(OnboardingAction.LogIn) }
            }
        }
    }
    if (pickingLanguage) LanguageSheet(prefs) { pickingLanguage = false }
}

/** Same illustrative arithmetic as iOS: fee first (1.5%), then the rate, then what arrives. */
@Composable
private fun SampleQuoteCard() {
    val c = BTheme.colors
    SurfaceCard {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            FlagIcon("EU", 26.dp)
            Spacer(Modifier.width(BSpacing.xs))
            Text(stringResource(R.string.you_send), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
            Text("€100.00", style = bType(BTypography.headline), color = c.textPrimary)
        }
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            FlagIcon("ET", 26.dp)
            Spacer(Modifier.width(BSpacing.xs))
            Text(stringResource(R.string.they_receive), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
            Text(stringResource(R.string.etb_16_252_50), style = bType(BTypography.title).copy(brush = BGradient.accent(c)))
        }
        Text(stringResource(R.string.fee_1_50_rate_1_eur_165_00_etb), style = bType(BTypography.caption), color = c.textSecondary)
    }
}

@Composable
private fun Phone(state: OnboardingUiState, dispatch: (OnboardingAction) -> Unit) {
    val c = BTheme.colors
    val focus = remember { FocusRequester() }
    var showCountries by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { focus.requestFocus() }
    ScreenScaffold(
        onBack = { dispatch(OnboardingAction.Back) },
        title = if (state.logIn) stringResource(R.string.welcome_back) else stringResource(R.string.create_your_account),
        subtitle = stringResource(R.string.enter_your_phone_number_we_ll_text_you_a),
        footer = {
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm), horizontalAlignment = Alignment.CenterHorizontally) {
                Text(
                    stringResource(R.string.by_continuing_you_agree_to_our_terms_and),
                    style = bType(BTypography.caption), color = c.textSecondary, textAlign = TextAlign.Center,
                )
                PrimaryButton(stringResource(R.string.continue_action), enabled = state.phoneValid, loading = state.busy) { dispatch(OnboardingAction.SubmitPhone) }
            }
        },
    ) {
        Column {
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                // Country chip: flag, dial code, caret, on its own surface.
                Row(
                    Modifier.height(BSize.field).clip(RoundedCornerShape(BRadius.md)).background(c.surface)
                        .pressable({ showCountries = true }).padding(horizontal = BSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    FlagIcon(state.country.regionCode, 28.dp)
                    Spacer(Modifier.width(BSpacing.xxs))
                    Text("+${state.country.dialCode}", style = bType(BTypography.headline), color = c.textPrimary)
                    Spacer(Modifier.width(BSpacing.xxs))
                    Ph(PhIcon.caretDown, PhWeight.Bold, 12.dp, c.textSecondary)
                }
                // Number field: placeholder, tabular digits, red ring only on error (like iOS).
                Box(
                    Modifier.weight(1f).height(BSize.field).clip(RoundedCornerShape(BRadius.md)).background(c.surface)
                        .border(2.dp, if (state.error != null || state.phoneWrong) c.danger else Color.Transparent, RoundedCornerShape(BRadius.md))
                        .padding(horizontal = BSpacing.md),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (state.phone.isEmpty()) Text(stringResource(R.string.phone_number), style = bType(BTypography.body), color = c.textSecondary.copy(alpha = 0.7f))
                    BasicTextField(
                        value = state.phone,
                        onValueChange = { dispatch(OnboardingAction.PhoneChanged(it)) },
                        singleLine = true,
                        textStyle = bType(BTypography.body).copy(color = c.textPrimary, fontFeatureSettings = "tnum"),
                        cursorBrush = SolidColor(c.accent),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        modifier = Modifier.fillMaxWidth().focusRequester(focus),
                    )
                }
            }
            ErrorLine(state.error ?: if (state.phoneWrong) UiText(R.string.enter_a_valid_phone_number) else null)
        }
    }
    if (showCountries) CountrySheet(state.country, onDismiss = { showCountries = false }) {
        dispatch(OnboardingAction.SelectCountry(it)); showCountries = false
    }
}

@Composable
private fun CountrySheet(selection: Country, onDismiss: () -> Unit, onSelect: (Country) -> Unit) {
    val c = BTheme.colors
    var query by remember { mutableStateOf("") }
    val matches = remember(query) {
        val q = query.trim().removePrefix("+")
        Country.all.filter { q.isEmpty() || it.name.contains(q, ignoreCase = true) || it.dialCode.startsWith(q) }
    }
    BPage(onDismiss, title = stringResource(R.string.choose_your_country)) {
        SearchField(query, { query = it }, stringResource(R.string.search_countries))
        if (matches.isEmpty()) Text(stringResource(R.string.no_country_matches, query), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.padding(vertical = BSpacing.md))
        matches.forEach { country ->
            Row(Modifier.fillMaxWidth().heightIn(min = 52.dp).pressable({ onSelect(country) }), verticalAlignment = Alignment.CenterVertically) {
                FlagIcon(country.regionCode, 32.dp)
                Spacer(Modifier.width(BSpacing.sm))
                Text(country.name, style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f))
                Text("+${country.dialCode}", style = bType(BTypography.body), color = c.textSecondary)
                if (country == selection) { Spacer(Modifier.width(BSpacing.xs)); Ph(PhIcon.check, PhWeight.Bold, 16.dp, c.accent, stringResource(R.string.selected)) }
            }
        }
    }
}

@Composable
private fun Otp(state: OnboardingUiState, dispatch: (OnboardingAction) -> Unit) {
    val c = BTheme.colors
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    // The sixth digit submits by itself, like iOS: no Continue button.
    LaunchedEffect(state.otp) { if (state.otp.length == 6) dispatch(OnboardingAction.SubmitOtp) }
    var sentAt by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(sentAt) { while (true) { now = System.currentTimeMillis(); delay(1000) } }
    val remaining = (45_000 - (now - sentAt)).coerceAtLeast(0)
    ScreenScaffold(
        onBack = { dispatch(OnboardingAction.Back) },
        title = stringResource(R.string.enter_the_code),
        subtitle = stringResource(R.string.we_sent_a_code_to, state.displayPhone),
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            Box {
                OtpBoxes(state.otp, hasError = state.error != null)
                // The boxes only render; this invisible field owns the keyboard and one-time-code autofill.
                BasicTextField(
                    value = state.otp,
                    onValueChange = { dispatch(OnboardingAction.OtpChanged(it)) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
                    modifier = Modifier.matchParentSizeCompat().alpha(0f).focusRequester(focus),
                )
            }
            ErrorLine(state.error)
            if (remaining == 0L) {
                Text(
                    stringResource(R.string.resend_code), style = bType(BTypography.headline), color = c.textPrimary,
                    modifier = Modifier.heightIn(min = 44.dp).pressable({ sentAt = System.currentTimeMillis(); dispatch(OnboardingAction.ResendCode) }).wrapContentHeight(Alignment.CenterVertically),
                )
            } else {
                val s = ((remaining + 999) / 1000).toInt()
                Text(stringResource(R.string.resend_code_in_d_02d).format(s / 60, s % 60), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.heightIn(min = 44.dp).wrapContentHeight(Alignment.CenterVertically))
            }
        }
    }
}

private fun Modifier.matchParentSizeCompat(): Modifier = this.fillMaxWidth().height(BSize.field + 4.dp)

@Composable
private fun Passcode(state: OnboardingUiState, dispatch: (OnboardingAction) -> Unit, confirmation: Boolean, entering: Boolean = false) {
    val value = if (confirmation) state.confirmation else state.pin
    val change = { v: String -> dispatch(if (confirmation) OnboardingAction.ConfirmationChanged(v) else OnboardingAction.PinChanged(v)) }
    // The sixth digit moves on by itself, like iOS: no Continue button to hunt for.
    LaunchedEffect(value, confirmation) {
        if (value.length == 6) {
            delay(180)
            if (confirmation) dispatch(OnboardingAction.SubmitConfirmation) else if (entering) dispatch(OnboardingAction.SubmitEntry) else dispatch(OnboardingAction.ContinueToConfirmation)
        }
    }
    LaunchedEffect(state.error, confirmation) {
        if (confirmation && state.error != null && state.confirmation.length == 6) {
            delay(650)
            dispatch(OnboardingAction.ResetConfirmation)
        }
    }
    ScreenScaffold(
        onBack = { dispatch(OnboardingAction.Back) },
        title = if (confirmation) stringResource(R.string.confirm_your_passcode) else if (entering) stringResource(R.string.enter_your_passcode) else if (state.resetting) stringResource(R.string.set_a_new_passcode) else stringResource(R.string.create_a_passcode),
        subtitle = if (confirmation) stringResource(R.string.enter_it_once_more_to_confirm) else if (entering) stringResource(R.string.welcome_back_enter_your_passcode_to_log)
            else if (state.resetting) stringResource(R.string.your_old_passcode_will_stop_working_and) else stringResource(R.string.you_ll_use_it_to_log_in_on_a_new_device),
        footer = {
          Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            if (entering) Text(stringResource(R.string.forgot_passcode), style = bType(BTypography.headline), color = BTheme.colors.textPrimary,
                modifier = Modifier.heightIn(min = 44.dp).pressable({ dispatch(OnboardingAction.ForgotPasscode) }).wrapContentHeight(Alignment.CenterVertically))
            NumberPad(
                onDigit = { if (value.length < 6) change(value + it) },
                onDelete = { change(value.dropLast(1)) },
            )
          }
        },
    ) {
        // Dots sit in the middle of the free space above the keypad; the error line has reserved room.
        Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
            PinDots(filled = value.length, hasError = state.error != null && confirmation)
            Box(Modifier.heightIn(min = 44.dp).padding(top = BSpacing.md), contentAlignment = Alignment.TopCenter) { ErrorLine(state.error) }
        }
    }
}

@Composable
private fun PersonalDetails(state: OnboardingUiState, dispatch: (OnboardingAction) -> Unit) {
    val c = BTheme.colors
    val today = remember { java.time.LocalDate.now() }
    val d = state.details
    var showCountries by remember { mutableStateOf(false) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    ScreenScaffold(
        title = stringResource(R.string.tell_us_about_you), subtitle = stringResource(R.string.use_your_name_exactly_as_it_appears_on_y),
        footer = { PrimaryButton(stringResource(R.string.continue_action), enabled = d.isComplete(today)) { dispatch(OnboardingAction.SubmitDetails(today)) } },
    ) {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            val words = KeyboardOptions(capitalization = androidx.compose.ui.text.input.KeyboardCapitalization.Words, autoCorrectEnabled = false, imeAction = androidx.compose.ui.text.input.ImeAction.Next)
            BTextField(d.firstName, { dispatch(OnboardingAction.EditDetails(first = it)) }, stringResource(R.string.first_name), keyboardOptions = words, focusRequester = focus)
            BTextField(d.lastName, { dispatch(OnboardingAction.EditDetails(last = it)) }, stringResource(R.string.last_name), keyboardOptions = words)
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                BTextField(d.dateText, { dispatch(OnboardingAction.EditDetails(date = it)) }, "DD/MM/YYYY", keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), monospacedDigits = true, label = stringResource(R.string.date_of_birth))
                when (d.dateProblem(today)) {
                    DateProblem.NotADate -> Text(stringResource(R.string.that_date_doesn_t_exist), style = bType(BTypography.callout), color = c.danger)
                    DateProblem.NotAnAdult -> Text(stringResource(R.string.you_must_be_18_or_older_to_use_borderles), style = bType(BTypography.callout), color = c.danger)
                    null -> {}
                }
            }
            Row(
                Modifier.fillMaxWidth().height(BSize.field).clip(RoundedCornerShape(BRadius.md)).background(c.surface).pressable({ showCountries = true }, androidx.compose.ui.semantics.Role.Button).padding(horizontal = BSpacing.md),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
            ) {
                FlagIcon(d.country.regionCode, 28.dp)
                Text(d.country.name, style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
                Ph(PhIcon.caretDown, PhWeight.Bold, 12.dp, c.textSecondary)
            }
        }
    }
    if (showCountries) CountrySheet(d.country, onDismiss = { showCountries = false }) {
        dispatch(OnboardingAction.EditDetails(country = it)); showCountries = false
    }
}

/** One layout for the two permission asks: an icon, a reason, a primary action and a quiet "Not now" (iOS `OptInView`). */
@Composable
private fun OptIn(icon: PhIcon, title: String, subtitle: String, primary: String, onPrimary: () -> Unit, onSkip: () -> Unit) {
    val c = BTheme.colors
    ScreenScaffold(
        title = title, subtitle = subtitle,
        footer = {
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                PrimaryButton(primary, onClick = onPrimary)
                PrimaryButton(stringResource(R.string.not_now), style = ButtonStyle.Secondary, onClick = onSkip)
            }
        },
    ) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            Box(Modifier.size(148.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Regular, 64.dp, c.ink) }
        }
    }
}

@Composable
private fun Biometrics(prefs: AppPrefs, dispatch: (OnboardingAction) -> Unit) {
    val activity = androidx.compose.ui.platform.LocalContext.current as? androidx.fragment.app.FragmentActivity
    val title = stringResource(R.string.unlock_borderless)
    fun resolve(on: Boolean) { prefs.changeBiometrics(on); dispatch(OnboardingAction.BiometricsResolved(on)) }
    OptIn(
        PhIcon.scanSmiley, stringResource(R.string.turn_on_fingerprint_or_face_unlock), stringResource(R.string.unlock_borderless_in_a_blink_and_keep_yo), stringResource(R.string.turn_on_unlock),
        onPrimary = {
            // No enrolled fingerprint or face: carry on without it, as iOS does when Face ID is unavailable.
            if (activity == null || !com.borderless.android.security.BiometricGate.available(activity)) resolve(false)
            else com.borderless.android.security.BiometricGate.authenticate(activity, title) { ok -> resolve(ok) }
        },
        onSkip = { resolve(false) },
    )
}

@Composable
private fun Notifications(dispatch: (OnboardingAction) -> Unit) {
    val ask = androidx.activity.compose.rememberLauncherForActivityResult(androidx.activity.result.contract.ActivityResultContracts.RequestPermission()) { dispatch(OnboardingAction.NotificationsResolved) }
    OptIn(
        PhIcon.bellRinging, stringResource(R.string.stay_in_the_loop), stringResource(R.string.get_notified_the_moment_your_money_arriv), stringResource(R.string.allow_notifications),
        onPrimary = { if (android.os.Build.VERSION.SDK_INT >= 33) ask.launch(android.Manifest.permission.POST_NOTIFICATIONS) else dispatch(OnboardingAction.NotificationsResolved) },
        onSkip = { dispatch(OnboardingAction.NotificationsResolved) },
    )
}

/** Shows "14031990" as "14/03/1990" while the field itself holds only digits, so typing never races the cursor (iOS does the same with a hidden field). */
private val DateSlashes = androidx.compose.ui.text.input.VisualTransformation { text ->
    val digits = text.text
    val shown = digits.mapIndexed { i, ch -> if (i == 2 || i == 4) "/$ch" else "$ch" }.joinToString("")
    val map = object : androidx.compose.ui.text.input.OffsetMapping {
        override fun originalToTransformed(offset: Int) = offset + (if (offset > 4) 2 else if (offset > 2) 1 else 0)
        override fun transformedToOriginal(offset: Int) = (offset - (if (offset > 5) 2 else if (offset > 2) 1 else 0)).coerceIn(0, digits.length)
    }
    androidx.compose.ui.text.input.TransformedText(androidx.compose.ui.text.AnnotatedString(shown), map)
}
