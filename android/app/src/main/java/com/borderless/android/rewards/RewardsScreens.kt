package com.borderless.android.rewards

import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BPage
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.home.HomeCampaign
import com.borderless.android.settings.SettingsGroup
import java.util.Locale

@Composable
private fun RewardsFrame(title: String, repo: GrowthRepository, onDismiss: () -> Unit, content: @Composable (RewardsState) -> Unit) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    val model = remember { RewardsModel(repo, scope).also { it.load() } }
    val s by model.state.collectAsState()
    BPage(onDismiss, title = title) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            when (s.phase) {
                RewardsPhase.Loading -> Box(Modifier.fillMaxWidth().padding(top = BSpacing.xl), contentAlignment = Alignment.Center) {
                    androidx.compose.material3.CircularProgressIndicator(color = c.accent, modifier = Modifier.size(28.dp))
                }
                RewardsPhase.Failed -> Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                    Text(stringResource(R.string.we_couldn_t_load_this_check_your_connect), style = bType(BTypography.callout), color = c.textSecondary)
                    PrimaryButton(stringResource(R.string.try_again), onClick = model::load)
                }
                RewardsPhase.Loaded -> content(s)
            }
        }
    }
}

@Composable
private fun Card(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    Column(modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(BTheme.colors.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) { content() }
}

@Composable
private fun RulesCard(rules: RewardRules) {
    val c = BTheme.colors
    Card(Modifier.semantics(mergeDescendants = true) {}) {
        Text(stringResource(R.string.how_rewards_work), style = bType(BTypography.headline), color = c.textPrimary)
        Text(rules.summary, style = bType(BTypography.callout), color = c.textSecondary)
        rules.points.forEach { point ->
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
                Box(Modifier.padding(top = 3.dp)) { Ph(PhIcon.check, PhWeight.Bold, 14.dp, c.success) }
                Text(point, style = bType(BTypography.callout), color = c.textPrimary)
            }
        }
    }
}

/** Invite friends (#32): the terms first, then the code and a share button, then who has joined (iOS `InviteFriendsView`). */
@Composable
fun InviteFriendsPage(repo: GrowthRepository, onDismiss: () -> Unit, campaign: HomeCampaign? = HomeCampaign.upcoming(java.time.LocalDate.now())) {
    val c = BTheme.colors
    val context = LocalContext.current
    RewardsFrame(stringResource(R.string.invite_friends), repo, onDismiss) { s ->
        if (campaign != null) Card { Text(stringResource(R.string.sending_home_for_the_holiday_invite_fami), style = bType(BTypography.callout), color = c.textPrimary) }
        s.rules?.let { RulesCard(it) }
        s.info?.let { info ->
            Card {
                Text(stringResource(R.string.your_invite_code), style = bType(BTypography.callout), color = c.textSecondary)
                androidx.compose.foundation.text.selection.SelectionContainer {
                    Text(info.code, style = bType(BTypography.title).copy(fontFeatureSettings = "tnum"), color = c.textPrimary)
                }
                PrimaryButton(stringResource(R.string.share_invite), icon = PhIcon.paperPlaneTilt, style = com.borderless.android.design.ButtonStyle.Ink) {
                    val text = (info.message + "\n" + info.link).trim()
                    context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text), null))
                }
            }
        }
        SettingsGroup(stringResource(R.string.your_invites)) {
            if (s.invites.isEmpty()) Text(stringResource(R.string.no_invites_yet), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.padding(BSpacing.sm))
            s.invites.forEach { invite ->
                Row(Modifier.fillMaxWidth().heightIn(min = 52.dp).padding(BSpacing.sm).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
                    Text(invite.displayName, style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f))
                    Text(
                        when (invite.state) { InviteState.Invited -> stringResource(R.string.invited); InviteState.SignedUp -> stringResource(R.string.signed_up); InviteState.FirstTransferDone -> stringResource(R.string.first_transfer_done) },
                        style = bType(BTypography.caption, FontWeight.SemiBold), color = if (invite.state == InviteState.FirstTransferDone) c.success else c.textSecondary,
                    )
                }
            }
        }
    }
}

/** Rewards (#33): the balance, progress to the next reward, what was earned and how to redeem it (iOS `RewardsView`). */
@Composable
fun RewardsPage(repo: GrowthRepository, onDismiss: () -> Unit) {
    val c = BTheme.colors
    val locale = Locale.getDefault()
    RewardsFrame(stringResource(R.string.rewards), repo, onDismiss) { s ->
        s.rules?.let { RulesCard(it) }
        s.summary?.let { summary ->
            Card {
                Text(stringResource(R.string.rewards_balance), style = bType(BTypography.callout), color = c.textSecondary)
                Text(summary.balance.formatted(locale), style = bType(BTypography.title), color = c.textPrimary)
                Box(Modifier.fillMaxWidth().height4().clip(CircleShape).background(c.success.copy(alpha = 0.18f))) {
                    Box(Modifier.fillMaxWidth(RewardsPresentation.progress(summary)).height4().clip(CircleShape).background(c.success))
                }
                Text(stringResource(R.string.lld_more_friends_to_your_next_reward, RewardsPresentation.remaining(summary)), style = bType(BTypography.caption), color = c.textSecondary)
            }
            SettingsGroup(stringResource(R.string.earned)) {
                if (summary.earned.isEmpty()) Text(stringResource(R.string.nothing_earned_yet), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.padding(BSpacing.sm))
                summary.earned.forEach { e ->
                    Row(Modifier.fillMaxWidth().padding(BSpacing.sm).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.Top) {
                        Text(e.title, style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f).padding(end = BSpacing.sm))
                        Text(e.amount.formatted(locale), style = bType(BTypography.callout), color = c.success)
                    }
                }
            }
            Card {
                Text(stringResource(R.string.how_to_redeem), style = bType(BTypography.headline), color = c.textPrimary)
                summary.redeemSteps.forEach { Text(it, style = bType(BTypography.callout), color = c.textSecondary) }
            }
        }
    }
}

private fun Modifier.height4() = this.then(Modifier.heightIn(min = 6.dp, max = 6.dp))
