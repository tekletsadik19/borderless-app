package com.borderless.android.support

import com.borderless.android.R
import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable

/** Talk to a person (#17): never more than a tap away, always says how long a reply takes. Full screen, like iOS. */
@Composable
fun ChatScreen(model: ChatViewModel, onClose: () -> Unit) {
    val c = BTheme.colors
    val s by model.state.collectAsState()
    val list = rememberLazyListState()
    // Newest message (or the typing line) stays in view.
    LaunchedEffect(s.messages.size, s.agentIsTyping) {
        val last = s.messages.size + (if (s.agentIsTyping) 1 else 0) - 1
        if (last >= 0) list.animateScrollToItem(last)
    }
    Column(Modifier.fillMaxSize().background(c.background).statusBarsPadding().navigationBarsPadding().imePadding()) {
        Row(Modifier.fillMaxWidth().padding(BSpacing.lg), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(stringResource(R.string.support), style = bType(BTypography.title), color = c.textPrimary)
                model.transferSummary?.let { Text(it, style = bType(BTypography.caption), color = c.textSecondary) }
            }
            Box(Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface).pressable(onClose), contentAlignment = Alignment.Center) {
                Ph(PhIcon.x, PhWeight.Bold, 18.dp, c.textPrimary, stringResource(R.string.close))
            }
        }
        Row(Modifier.padding(horizontal = BSpacing.lg).padding(bottom = BSpacing.xs), horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Ph(PhIcon.clock, PhWeight.Regular, 16.dp, c.textSecondary)
            Text(stringResource(R.string.a_person_usually_replies_within_5_minute), style = bType(BTypography.caption), color = c.textSecondary)
        }
        LazyColumn(
            Modifier.weight(1f).fillMaxWidth(), state = list,
            contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = BSpacing.lg, vertical = BSpacing.sm),
            verticalArrangement = Arrangement.spacedBy(BSpacing.xs),
        ) {
            items(s.messages, key = { it.id }) { Bubble(it) { model.retry(it.id) } }
            if (s.agentIsTyping) item { Text(stringResource(R.string.hana_is_typing), style = bType(BTypography.caption), color = c.textSecondary) }
        }
        Row(Modifier.fillMaxWidth().padding(BSpacing.lg), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Box(
                Modifier.weight(1f).heightIn(min = 44.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (s.draft.isEmpty()) Text(stringResource(R.string.write_a_message), style = bType(BTypography.body), color = c.textSecondary)
                BasicTextField(
                    s.draft, model::setDraft, Modifier.fillMaxWidth().semantics { contentDescription = "Write a message" },
                    textStyle = bType(BTypography.body).copy(color = c.textPrimary), cursorBrush = SolidColor(c.accent), maxLines = 4,
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                )
            }
            Box(
                Modifier.size(44.dp).clip(CircleShape).background(if (s.canSend) c.ink else c.textSecondary.copy(alpha = 0.4f))
                    .let { if (s.canSend) it.pressable(model::sendDraft) else it },
                contentAlignment = Alignment.Center,
            ) { Ph(PhIcon.paperPlaneTilt, PhWeight.Fill, 20.dp, c.onInk, stringResource(R.string.send_message)) }
        }
    }
}

@Composable
private fun Bubble(m: ChatMessage, onRetry: () -> Unit) {
    val c = BTheme.colors
    val mine = m.sender == Sender.User
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start, verticalArrangement = Arrangement.spacedBy(3.dp)) {
        Text(
            m.text, style = bType(BTypography.body), color = if (mine) c.onInk else c.textPrimary,
            modifier = Modifier.widthIn(max = 300.dp).clip(RoundedCornerShape(BRadius.md)).background(if (mine) c.ink else c.surface)
                .padding(horizontal = BSpacing.sm, vertical = BSpacing.xs),
        )
        if (mine) when (m.delivery) {
            Delivery.Sending -> Text(stringResource(R.string.sending), style = bType(BTypography.caption), color = c.textSecondary)
            Delivery.Sent -> Text(stringResource(R.string.sent), style = bType(BTypography.caption), color = c.textSecondary)
            Delivery.Failed -> Text(
                stringResource(R.string.couldn_t_send_tap_to_try_again), style = bType(BTypography.caption), color = c.danger,
                modifier = Modifier.heightIn(min = 32.dp).pressable(onRetry).padding(top = 6.dp),
            )
        }
    }
}
