package com.borderless.android.profile

import android.content.pm.PackageManager
import android.graphics.Bitmap
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BPage
import com.borderless.android.design.BDialog
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTextField
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.ScreenScaffold
import com.borderless.android.design.WordsKeyboard
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.settings.VerificationStatus
import com.borderless.android.wallet.WalletProcessing
import com.borderless.android.wallet.WalletTopBar
import java.io.ByteArrayOutputStream

/** "Your details": verification status plus name editing. A verified name needs re-checking if it changes (iOS `ProfileEditView`). */
@Composable
fun ProfilePage(
    firstName: String, lastName: String, verification: VerificationStatus,
    onSaveName: (String, String) -> Unit, onVerify: () -> Unit, onDismiss: () -> Unit,
) {
    val c = BTheme.colors
    var first by rememberSaveable { mutableStateOf(firstName) }
    var last by rememberSaveable { mutableStateOf(lastName) }
    var confirming by rememberSaveable { mutableStateOf(false) }
    val changed = first.trim() != firstName || last.trim() != lastName
    val valid = first.isNotBlank() && last.isNotBlank()

    BPage(onDismiss, title = stringResource(R.string.your_details)) {
        val (icon, fill, title, detail, tint) = when (verification) {
            VerificationStatus.Verified -> StatusLook(PhIcon.shieldCheck, true, stringResource(R.string.identity_verified), stringResource(R.string.full_sending_limits_are_unlocked), c.success)
            VerificationStatus.Pending -> StatusLook(PhIcon.clock, true, stringResource(R.string.verification_in_review), stringResource(R.string.usually_up_to_a_day_we_ll_notify_you), c.textPrimary)
            VerificationStatus.NotStarted -> StatusLook(PhIcon.identificationCard, false, stringResource(R.string.not_verified_yet), stringResource(R.string.verify_to_unlock_sending_takes_about_2_m), c.ink)
        }
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                Box(Modifier.size(36.dp), contentAlignment = Alignment.Center) { Ph(icon, if (fill) PhWeight.Fill else PhWeight.Regular, 22.dp, tint) }
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(title, style = bType(BTypography.headline), color = c.textPrimary)
                    Text(detail, style = bType(BTypography.caption), color = c.textSecondary)
                }
            }
            if (verification == VerificationStatus.NotStarted) PrimaryButton(stringResource(R.string.verify_now), style = ButtonStyle.Secondary, onClick = onVerify)
        }
        Text(stringResource(R.string.name), style = bType(BTypography.callout, androidx.compose.ui.text.font.FontWeight.SemiBold), color = c.textSecondary)
        BTextField(first, { first = it }, stringResource(R.string.first_name), keyboardOptions = WordsKeyboard)
        BTextField(last, { last = it }, stringResource(R.string.last_name), keyboardOptions = WordsKeyboard)
        if (verification == VerificationStatus.Verified) {
            Text(stringResource(R.string.changing_your_name_will_ask_you_to_verif), style = bType(BTypography.caption), color = c.textSecondary)
        }
        PrimaryButton(stringResource(R.string.save), enabled = changed && valid) {
            if (verification == VerificationStatus.Verified) confirming = true else onSaveName(first.trim(), last.trim())
        }
    }
    if (confirming) BDialog(
        title = stringResource(R.string.editing_your_name_requires_re_verificati),
        message = stringResource(R.string.you_re_verified_as_changing_your_name_me, "$firstName $lastName"),
        confirmLabel = stringResource(R.string.continue_action), dismissLabel = stringResource(R.string.not_now),
        onDismiss = { confirming = false },
    ) { confirming = false; onSaveName(first.trim(), last.trim()); onVerify() }
}

private data class StatusLook(val icon: PhIcon, val fill: Boolean, val title: String, val detail: String, val tint: Color)

/** The whole identity check as one full-screen flow (iOS `ReVerifyView`). [onFinished] gets the status to record, if any. */
@Composable
fun VerifyFlow(model: VerifyModel, onClose: () -> Unit, onFinished: (VerificationStatus?) -> Unit) {
    val s by model.state.collectAsState()
    fun finish() { onFinished(s.resultingStatus); onClose() }
    when (s.step) {
        VerifyStep.Intro -> VerifyIntro(onVerify = model::verifyNow, onSkip = ::finish)
        VerifyStep.DocumentType -> VerifyDocumentType(s, model::select, onClose)
        VerifyStep.CaptureDocument -> VerifyCapture(s, selfie = false, model)
        VerifyStep.CaptureSelfie -> VerifyCapture(s, selfie = true, model)
        VerifyStep.Checking -> ScreenScaffold(topBar = { Box(Modifier.heightIn(min = BSize.topBar)) }) {
            WalletProcessing(stringResource(R.string.checking_your_documents), stringResource(R.string.this_takes_a_few_seconds_please_stay_on))
        }
        VerifyStep.Result -> VerifyResult(s, onDone = ::finish, onRetry = model::retry)
    }
}

@Composable
private fun Bullet(icon: PhIcon, text: String) {
    val c = BTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Regular, 20.dp, c.ink) }
        Text(text, style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f))
    }
}

@Composable
private fun VerifyIntro(onVerify: () -> Unit, onSkip: () -> Unit) {
    ScreenScaffold(
        onBack = onSkip,
        title = stringResource(R.string.verify_your_identity),
        subtitle = stringResource(R.string.it_takes_about_2_minutes_you_ll_need_you),
        footer = {
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                PrimaryButton(stringResource(R.string.verify_now), onClick = onVerify)
                PrimaryButton(stringResource(R.string.not_now), style = ButtonStyle.Secondary, onClick = onSkip)
            }
        },
    ) {
        Column(Modifier.padding(top = BSpacing.sm), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            Bullet(PhIcon.identificationCard, stringResource(R.string.a_photo_of_your_id))
            Bullet(PhIcon.scanSmiley, stringResource(R.string.a_quick_selfie))
            Bullet(PhIcon.shieldCheck, stringResource(R.string.your_photos_are_encrypted_and_only_used))
        }
    }
}

@Composable
private fun VerifyDocumentType(s: VerifyState, onSelect: (KycDocument) -> Unit, onClose: () -> Unit) {
    val c = BTheme.colors
    ScreenScaffold(onBack = onClose, title = stringResource(R.string.choose_your_document), subtitle = stringResource(R.string.it_must_be_valid_and_issued_in_your_name)) {
        Column {
            KycDocument.entries.forEach { doc ->
                val (icon, name) = when (doc) {
                    KycDocument.Passport -> PhIcon.identificationCard to stringResource(R.string.passport)
                    KycDocument.IdCard -> PhIcon.creditCard to stringResource(R.string.id_card)
                    KycDocument.ResidencePermit -> PhIcon.fileText to stringResource(R.string.residence_permit)
                }
                Row(
                    Modifier.fillMaxWidth().heightIn(min = BSize.row).pressable({ onSelect(doc) }),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
                ) {
                    Box(Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Regular, 20.dp, c.ink) }
                    Text(name, style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
                    Ph(PhIcon.caretRight, PhWeight.Bold, 14.dp, c.textSecondary)
                }
                Box(Modifier.fillMaxWidth().size(1.dp).background(c.separator))
            }
            if (s.failed) Text(stringResource(R.string.something_went_wrong_try_again), style = bType(BTypography.callout), color = c.danger, modifier = Modifier.padding(top = BSpacing.sm))
        }
    }
}

@Composable
private fun VerifyCapture(s: VerifyState, selfie: Boolean, model: VerifyModel) {
    val c = BTheme.colors
    val context = LocalContext.current
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicturePreview()) { bmp: Bitmap? ->
        if (bmp != null) model.photoCaptured(ByteArrayOutputStream().also { bmp.compress(Bitmap.CompressFormat.JPEG, 80, it) }.toByteArray())
    }
    fun capture() {
        // Devices and emulators without a camera use a stand-in photo, as the iOS simulator does.
        if (context.packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY)) camera.launch(null) else model.photoCaptured(byteArrayOf(0))
    }
    ScreenScaffold(
        topBar = { WalletTopBarSpacer() },
        title = stringResource(if (selfie) R.string.take_a_selfie else R.string.photograph_your_document),
        subtitle = stringResource(if (selfie) R.string.look_straight_at_the_camera_in_good_ligh else R.string.place_it_inside_the_frame_all_four_corne),
        footer = { PrimaryButton(stringResource(R.string.take_photo), icon = PhIcon.camera, loading = s.loading, onClick = ::capture) },
    ) {
        Column(Modifier.fillMaxWidth().padding(top = BSpacing.md), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            val dash = PathEffect.dashPathEffect(floatArrayOf(30f, 24f))
            if (selfie) Box(Modifier.size(240.dp), contentAlignment = Alignment.Center) {
                Canvas(Modifier.fillMaxSize()) { drawCircle(c.accent, style = Stroke(9f, pathEffect = dash)) }
                Ph(PhIcon.user, PhWeight.Fill, 88.dp, c.separator)
            } else Box(Modifier.fillMaxWidth().aspectRatio(1.58f), contentAlignment = Alignment.Center) {
                Canvas(Modifier.fillMaxSize()) { drawRoundRect(c.accent, cornerRadius = CornerRadius(BRadius.md.toPx()), style = Stroke(9f, pathEffect = dash), size = Size(size.width, size.height)) }
                Ph(PhIcon.identificationCard, PhWeight.Regular, 64.dp, c.separator)
            }
            if (s.failed) Text(stringResource(R.string.something_went_wrong_try_again), style = bType(BTypography.callout), color = c.danger)
        }
    }
}

@Composable private fun WalletTopBarSpacer() = Box(Modifier.heightIn(min = BSize.topBar))

@Composable
private fun VerifyResult(s: VerifyState, onDone: () -> Unit, onRetry: () -> Unit) {
    val c = BTheme.colors
    val o = s.outcome
    val (icon, weight, color) = when (o) {
        KycOutcome.Approved -> Triple(PhIcon.check, PhWeight.Bold, c.success)
        KycOutcome.NeedsReview -> Triple(PhIcon.clock, PhWeight.Fill, c.gold)
        else -> Triple(PhIcon.warningCircle, PhWeight.Bold, c.danger)
    }
    val title = stringResource(when (o) {
        KycOutcome.Approved -> R.string.you_re_verified
        KycOutcome.NeedsReview -> R.string.we_re_reviewing_your_documents
        KycOutcome.Rejected -> R.string.we_couldn_t_verify_you
        null -> R.string.something_went_wrong
    })
    val detail = stringResource(when (o) {
        KycOutcome.Approved -> R.string.you_can_now_send_money_with_full_limits
        KycOutcome.NeedsReview -> R.string.this_usually_takes_up_to_a_day_we_ll_not
        KycOutcome.Rejected -> R.string.the_photos_weren_t_clear_enough_try_agai
        null -> R.string.check_your_connection_and_try_again
    })
    ScreenScaffold(
        topBar = { WalletTopBarSpacer() },
        footer = {
            if (o == KycOutcome.Approved || o == KycOutcome.NeedsReview) PrimaryButton(stringResource(R.string.done), onClick = onDone)
            else Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                PrimaryButton(stringResource(R.string.try_again), onClick = onRetry)
                PrimaryButton(stringResource(R.string.not_now), style = ButtonStyle.Secondary, onClick = onDone)
            }
        },
    ) {
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(top = BSpacing.lg), verticalArrangement = Arrangement.spacedBy(BSpacing.lg)) {
            Box(Modifier.size(72.dp).clip(CircleShape).background(color.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(icon, weight, 30.dp, color) }
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(title, style = bType(BTypography.largeTitle), color = c.textPrimary)
                Text(detail, style = bType(BTypography.body), color = c.textSecondary)
            }
        }
    }
}
