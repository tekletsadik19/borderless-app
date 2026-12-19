package com.borderless.android.chatpay

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.activity.dayLabel
import com.borderless.android.design.BFlow
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.home.Money
import com.borderless.android.home.TransferItem
import com.borderless.android.send.Recipient
import com.borderless.android.send.TransferPurpose
import com.borderless.android.services.ServiceAmountField
import com.borderless.android.services.ServiceChip
import com.borderless.android.services.ServicePage
import com.borderless.android.services.ServiceField
import java.time.LocalDateTime
import kotlinx.coroutines.launch
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

private sealed interface Page {
    data object List : Page
    data class Thread(val origin: ChatPayOrigin) : Page
    data object NewGroup : Page
    data class Request(val recipientId: String, val person: String) : Page
    data class Decline(val request: ChatPayMessage.MoneyRequest, val recipientId: String) : Page
}

/**
 * Chat Pay: every conversation, a thread with cards for transfers and requests, new groups, asking for money
 * and declining a request. Full-screen pages throughout (iOS uses sheets; we never use bottom sheets).
 * Approving a request or tapping Send money hands off to the Send flow, which still needs its own confirm.
 */
@Composable
fun ChatPayFlow(
    repo: ChatPayRepository,
    recipients: List<Recipient>,
    transfers: List<TransferItem>,
    start: ChatPayOrigin? = null,
    onSendTo: (Recipient) -> Unit,
    onOpenTransfer: (TransferItem) -> Unit,
    onDismiss: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val stack = remember { mutableStateListOf<Page>(Page.List).also { if (start != null) it.add(Page.Thread(start)) } }
    val listModel = remember { ChatPayListModel(repo, scope) }
    BFlow(onDismiss) { close ->
        BackHandler { if (stack.size > 1) stack.removeAt(stack.lastIndex) else close() }
        fun back() { if (stack.size > 1) stack.removeAt(stack.lastIndex) else close() }
        when (val page = stack.last()) {
            Page.List -> ThreadList(listModel, onOpen = { stack.add(Page.Thread(ChatPayOrigin.Thread(it.id))) }, onNewGroup = { stack.add(Page.NewGroup) }, onClose = close, canGroup = recipients.isNotEmpty())
            Page.NewGroup -> NewGroup(recipients, onBack = ::back) { name, ids ->
                val t = listModel.createGroup(name, ids)
                if (t != null) { stack.removeAt(stack.lastIndex); stack.add(Page.Thread(ChatPayOrigin.Thread(t.id))) }
            }
            is Page.Thread -> {
                val model = remember(page.origin) { ChatPayThreadModel(repo, page.origin, scope).also { it.load() } }
                ThreadScreen(
                    model, transfers, onBack = { listModel.load(); back() },
                    onSend = { rid -> recipients.firstOrNull { it.id == rid }?.let(onSendTo) },
                    onRequest = { rid, name -> stack.add(Page.Request(rid, name)) },
                    onDecline = { req, rid -> stack.add(Page.Decline(req, rid)) },
                    onApprove = { req, rid -> model.respond(req, approve = true); recipients.firstOrNull { it.id == rid }?.let(onSendTo) },
                    onOpenTransfer = onOpenTransfer,
                )
            }
            is Page.Request -> {
                val model = remember(page) { ChatPayThreadModel(repo, ChatPayOrigin.Recipient(page.recipientId), scope) }
                RequestMoneyPage(page.person, onBack = ::back) { amount, purpose -> model.requestMoney(amount, purpose); back() }
            }
            is Page.Decline -> {
                val model = remember(page) { ChatPayThreadModel(repo, ChatPayOrigin.Recipient(page.recipientId), scope) }
                DeclinePage(page.request, onBack = ::back) { reason -> model.respond(page.request, approve = false, reason = reason); back() }
            }
        }
    }
}

// MARK: List

@Composable
private fun ThreadList(model: ChatPayListModel, onOpen: (ChatPayThread) -> Unit, onNewGroup: () -> Unit, onClose: () -> Unit, canGroup: Boolean) {
    LaunchedEffect(Unit) { model.load() }
    val s by model.state.collectAsState()
    ServicePage(
        title = stringResource(R.string.messages), onBack = onClose,
        footer = if (canGroup) ({ PrimaryButton(stringResource(R.string.new_group), onClick = onNewGroup) }) else null,
    ) {
        if (s.threads.isEmpty() && !s.loading) Text(stringResource(R.string.add_a_recipient_to_start_a_conversation), style = bType(BTypography.callout), color = BTheme.colors.textSecondary)
        Column { s.threads.forEach { ThreadRow(it) { onOpen(it) } } }
    }
}

@Composable
private fun ThreadRow(t: ChatPayThread, onClick: () -> Unit) {
    val c = BTheme.colors
    val time = t.messages.lastOrNull()?.sentAt?.let { dayLabel(it) }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).pressable(onClick, Role.Button),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Avatar(t.displayName, t.isGroup, 48.dp, filled = true)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(t.displayName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1)
            Text(preview(t), style = bType(BTypography.callout), color = if (t.needsAnswer) c.accent else c.textSecondary, maxLines = 1)
        }
        if (time != null) Text(time, style = bType(BTypography.caption), color = c.textSecondary)
        Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary)
    }
}

@Composable
private fun preview(t: ChatPayThread): String {
    val locale = LocalConfiguration.current.locales[0]
    return when (val m = t.messages.lastOrNull()) {
        is ChatPayMessage.Text -> if (m.isMine) stringResource(R.string.you, m.body) else m.body
        is ChatPayMessage.TransferCard -> stringResource(R.string.transfer)
        is ChatPayMessage.MoneyRequest -> if (m.status == RequestStatus.Pending && !m.isMine) stringResource(R.string.asked_for, m.amount.formatted(locale)) else stringResource(R.string.money_request)
        null -> stringResource(R.string.no_messages_yet)
    }
}

@Composable
private fun Avatar(name: String, group: Boolean, size: androidx.compose.ui.unit.Dp, filled: Boolean = false) {
    val c = BTheme.colors
    Box(
        Modifier.size(size).clip(CircleShape).background(if (filled) c.surface else c.background).then(if (filled) Modifier else Modifier.border(1.dp, c.separator, CircleShape)),
        contentAlignment = Alignment.Center,
    ) {
        if (group) Ph(PhIcon.users, PhWeight.Fill, size * 0.48f, c.accent)
        else Text(name.split(' ').filter { it.isNotEmpty() }.take(2).map { it.first() }.joinToString("").uppercase(), style = bType(if (size >= 48.dp) BTypography.headline else BTypography.callout, FontWeight.SemiBold), color = c.accent)
    }
}

// MARK: New group

@Composable
private fun NewGroup(recipients: List<Recipient>, onBack: () -> Unit, onCreate: suspend (String?, List<String>) -> Unit) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    var name by remember { mutableStateOf("") }
    var selected by remember { mutableStateOf(emptySet<String>()) }
    var working by remember { mutableStateOf(false) }
    ServicePage(
        title = stringResource(R.string.new_group), onBack = onBack, backIcon = PhIcon.caretLeft,
        footer = {
            PrimaryButton(stringResource(R.string.create_group), enabled = selected.size >= 2 && !working) {
                working = true
                scope.launch { onCreate(name.trim().ifEmpty { null }, recipients.filter { it.id in selected }.map { it.id }) }
            }
        },
    ) {
        ServiceField(stringResource(R.string.group_name_optional), stringResource(R.string.group_name_optional), name, { name = it })
        Text(stringResource(R.string.members), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
        Column {
            recipients.forEach { r ->
                val on = r.id in selected
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 44.dp).pressable({ selected = if (on) selected - r.id else selected + r.id }, Role.Checkbox),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
                ) {
                    if (on) Ph(PhIcon.checkCircle, PhWeight.Fill, 20.dp, c.success) else Ph(PhIcon.plus, PhWeight.Bold, 20.dp, c.textSecondary)
                    Text(r.displayName, style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f))
                }
            }
        }
    }
}

// MARK: Thread

@Composable
private fun ThreadScreen(
    model: ChatPayThreadModel, transfers: List<TransferItem>, onBack: () -> Unit,
    onSend: (String) -> Unit, onRequest: (String, String) -> Unit,
    onDecline: (ChatPayMessage.MoneyRequest, String) -> Unit, onApprove: (ChatPayMessage.MoneyRequest, String) -> Unit,
    onOpenTransfer: (TransferItem) -> Unit,
) {
    val c = BTheme.colors
    val s by model.state.collectAsState()
    val thread = s.thread
    val title = thread?.displayName.orEmpty()
    val rid = model.recipientId
    val list = rememberLazyListState()
    LaunchedEffect(thread?.messages?.size, s.recipientIsTyping) {
        val last = (thread?.messages?.size ?: 0) + (if (s.recipientIsTyping) 1 else 0) - 1
        if (last >= 0) list.animateScrollToItem(last)
    }
    Column(Modifier.fillMaxSize().background(c.background).statusBarsPadding().navigationBarsPadding().imePadding()) {
        Row(Modifier.fillMaxWidth().height(BSize.topBar).padding(start = BSpacing.sm, end = BSpacing.lg), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Box(Modifier.size(width = 40.dp, height = 44.dp).pressable(onBack, Role.Button), contentAlignment = Alignment.Center) {
                Ph(PhIcon.caretLeft, PhWeight.Bold, 20.dp, c.textPrimary, stringResource(R.string.back))
            }
            Avatar(title, thread?.isGroup == true, 40.dp)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
                Text(title, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1)
                if (thread?.isGroup == true) Text(stringResource(R.string.lld_people, thread.participantIds.size), style = bType(BTypography.caption), color = c.textSecondary)
            }
            if (rid != null) Box(Modifier.size(40.dp).clip(CircleShape).background(c.surface).pressable({ onSend(rid) }, Role.Button), contentAlignment = Alignment.Center) {
                Ph(PhIcon.paperPlaneTilt, PhWeight.Fill, 18.dp, c.accent, stringResource(R.string.send_money))
            }
        }
        Box(Modifier.weight(1f).fillMaxWidth()) {
            val messages = thread?.messages.orEmpty()
            if (thread != null && messages.isEmpty()) Column(Modifier.align(Alignment.Center).padding(horizontal = BSpacing.xl).padding(bottom = 140.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                Avatar(title, thread.isGroup, 72.dp)
                Text(stringResource(R.string.say_hello_to, title), style = bType(BTypography.headline), color = c.textPrimary)
                Text(stringResource(R.string.messages_and_transfers_with_show_up_here, title), style = bType(BTypography.callout), color = c.textSecondary)
            }
            LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(horizontal = BSpacing.md, vertical = BSpacing.sm), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                items(messages, key = { it.id }) { m ->
                    when (m) {
                        is ChatPayMessage.Text -> TextBubble(m)
                        is ChatPayMessage.TransferCard -> TransferCardRow(m, transfers.firstOrNull { it.id == m.transferId }, title, onOpenTransfer)
                        is ChatPayMessage.MoneyRequest -> RequestCard(m, { if (rid != null) onDecline(m, rid) }, { if (rid != null) onApprove(m, rid) })
                    }
                }
                if (s.recipientIsTyping) item {
                    Row(Modifier.clip(CircleShape).background(c.surface).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs).semantics { contentDescription = "Typing" }, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        repeat(3) { Box(Modifier.size(6.dp).clip(CircleShape).background(c.textSecondary)) }
                    }
                }
            }
        }
        // Chat *Pay*: money is one tap from the composer, not buried in an attachment menu.
        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(vertical = BSpacing.xs).padding(horizontal = BSpacing.md), horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            if (rid != null) {
                ActionChip(stringResource(R.string.send_money), PhIcon.paperPlaneTilt, prominent = true) { onSend(rid) }
                ActionChip(stringResource(R.string.request_money), PhIcon.arrowUUpLeft) { onRequest(rid, title) }
            }
        }
        Composer(s.draft, s.canSend, model::setDraft, model::sendDraft)
    }
}

@Composable
private fun ActionChip(title: String, icon: PhIcon, prominent: Boolean = false, onClick: () -> Unit) {
    val c = BTheme.colors
    Row(
        Modifier.heightIn(min = 36.dp).clip(CircleShape).background(if (prominent) BGradient.accent(c) else SolidColor(c.surface)).pressable(onClick, Role.Button).padding(horizontal = BSpacing.sm + 2.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Ph(icon, if (prominent) PhWeight.Fill else PhWeight.Regular, 14.dp, if (prominent) c.onAccent else c.textPrimary)
        Text(title, style = bType(BTypography.callout, FontWeight.SemiBold), color = if (prominent) c.onAccent else c.textPrimary, maxLines = 1)
    }
}

@Composable
private fun Composer(draft: String, canSend: Boolean, onDraft: (String) -> Unit, onSend: () -> Unit) {
    val c = BTheme.colors
    Row(Modifier.fillMaxWidth().padding(BSpacing.md), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Box(Modifier.weight(1f).heightIn(min = 44.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs), contentAlignment = Alignment.CenterStart) {
            if (draft.isEmpty()) Text(stringResource(R.string.write_a_message), style = bType(BTypography.body), color = c.textSecondary)
            BasicTextField(
                draft, onDraft, Modifier.fillMaxWidth().semantics { contentDescription = "Write a message" },
                textStyle = bType(BTypography.body).copy(color = c.textPrimary), cursorBrush = SolidColor(c.accent), maxLines = 4,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
            )
        }
        Box(
            Modifier.size(44.dp).clip(CircleShape).background(if (canSend) c.accent else c.textSecondary.copy(alpha = 0.4f)).let { if (canSend) it.pressable(onSend) else it },
            contentAlignment = Alignment.Center,
        ) { Ph(PhIcon.paperPlaneTilt, PhWeight.Fill, 20.dp, c.onAccent, stringResource(R.string.send_message)) }
    }
}

@Composable
private fun TextBubble(m: ChatPayMessage.Text) {
    val c = BTheme.colors
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (m.isMine) Alignment.End else Alignment.Start, verticalArrangement = Arrangement.spacedBy(2.dp)) {
        if (!m.isMine && m.senderName != null) Text(m.senderName, style = bType(BTypography.caption), color = c.textSecondary, modifier = Modifier.padding(start = BSpacing.xs))
        Text(
            m.body, style = bType(BTypography.body), color = if (m.isMine) c.onAccent else c.textPrimary,
            modifier = Modifier.widthIn(max = 300.dp).clip(RoundedCornerShape(BRadius.md)).background(if (m.isMine) c.accent else c.surface).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs),
        )
    }
}

// MARK: Payment cards

/** White on light, the surface tone on dark: a card that lifts off the thread. */
@Composable
private fun cardColor(): Color = BTheme.colors.let { if (it.background.luminance() > 0.5f) Color.White else it.surface }

@Composable
private fun FlatCard(isMine: Boolean, onClick: (() -> Unit)? = null, content: @Composable () -> Unit) {
    Box(Modifier.fillMaxWidth(), contentAlignment = if (isMine) Alignment.CenterEnd else Alignment.CenterStart) {
        Column(
            Modifier.width(296.dp).clip(RoundedCornerShape(BRadius.lg)).background(cardColor()).let { if (onClick != null) it.pressable(onClick, Role.Button) else it }.padding(BSpacing.md),
            verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) { content() }
    }
}

@Composable
private fun CardHeader(icon: PhIcon, title: String, subtitle: String, trailing: @Composable () -> Unit) {
    val c = BTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(32.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Bold, 14.dp, c.accent) }
        Column(Modifier.weight(1f)) {
            Text(title, style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textPrimary, maxLines = 2)
            Text(subtitle, style = bType(BTypography.caption), color = c.textSecondary, maxLines = 1)
        }
        trailing()
    }
}

@Composable
private fun CardAmount(amount: Money) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val text = amount.formatted(locale)
    val sep = java.text.DecimalFormatSymbols.getInstance(locale).decimalSeparator
    val at = text.lastIndexOf(sep)
    val split = if (at >= 0 && text.length - at <= 3) text.substring(0, at) to text.substring(at) else null
    Row(verticalAlignment = Alignment.Bottom) {
        Text(split?.first ?: text, style = bType(BTypography.largeTitle).copy(fontFeatureSettings = "tnum"), color = c.textPrimary, maxLines = 1)
        if (split != null) Text(split.second, style = bType(BTypography.headline).copy(fontFeatureSettings = "tnum"), color = c.textSecondary, modifier = Modifier.padding(bottom = 4.dp))
    }
}

@Composable
private fun Pill(text: String, tint: Color) {
    Text(
        text, style = bType(BTypography.caption, FontWeight.SemiBold), color = tint, maxLines = 1,
        modifier = Modifier.heightIn(min = 26.dp).clip(CircleShape).background(tint.copy(alpha = 0.12f)).padding(horizontal = BSpacing.sm, vertical = 4.dp),
    )
}

private fun timeText(t: LocalDateTime, locale: java.util.Locale) = t.toLocalTime().format(DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT).withLocale(locale))

/** The live card: same status vocabulary as Activity. Tap for the receipt. */
@Composable
private fun TransferCardRow(card: ChatPayMessage.TransferCard, transfer: TransferItem?, person: String, onOpen: (TransferItem) -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    FlatCard(card.isMine, onClick = transfer?.let { { onOpen(it) } }) {
        CardHeader(PhIcon.paperPlaneTilt, if (card.isMine) stringResource(R.string.you_sent) else stringResource(R.string.transfer), timeText(card.sentAt, locale)) {
            if (transfer != null) Pill(stringResource(transfer.statusRes), when (transfer.tone) { com.borderless.android.home.TransferTone.Done -> c.success; com.borderless.android.home.TransferTone.Progress -> c.textPrimary; com.borderless.android.home.TransferTone.Failed -> c.danger })
        }
        if (transfer != null) {
            CardAmount(transfer.send)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.receives_2, person, transfer.receive.formatted(locale)), style = bType(BTypography.callout), color = c.textSecondary, maxLines = 1, modifier = Modifier.weight(1f))
                Ph(PhIcon.caretRight, PhWeight.Bold, 11.dp, c.textSecondary)
            }
        }
    }
}

/** Approving opens Send and still needs the sender's own confirm there. Nothing here moves money by itself. */
@Composable
private fun RequestCard(r: ChatPayMessage.MoneyRequest, onDecline: () -> Unit, onApprove: () -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val tint = when {
        r.status == RequestStatus.Pending && r.isMine -> c.textSecondary
        r.status == RequestStatus.Pending -> c.accent
        r.status == RequestStatus.Approved -> c.success
        else -> c.danger
    }
    FlatCard(r.isMine) {
        CardHeader(
            if (r.isMine) PhIcon.arrowUUpLeft else PhIcon.user,
            if (r.isMine) stringResource(R.string.you_asked_for) else stringResource(R.string.asked_for_2, r.requesterName),
            "${stringResource(r.purpose.title)} · ${timeText(r.sentAt, locale)}",
        ) {
            Pill(
                when {
                    r.status == RequestStatus.Pending && r.isMine -> stringResource(R.string.waiting)
                    r.status == RequestStatus.Pending -> stringResource(R.string.open)
                    r.status == RequestStatus.Approved -> stringResource(R.string.approved)
                    else -> stringResource(R.string.declined)
                }, tint,
            )
        }
        CardAmount(r.amount)
        (r.status as? RequestStatus.Declined)?.reason?.takeIf { it.isNotEmpty() }?.let {
            Text("“$it”", style = bType(BTypography.callout), color = c.textSecondary)
        }
        if (r.status == RequestStatus.Pending && !r.isMine) Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.CenterVertically) {
            Text(stringResource(R.string.decline_2), style = bType(BTypography.headline), color = c.textSecondary, modifier = Modifier.heightIn(min = 44.dp).pressable(onDecline, Role.Button).padding(horizontal = BSpacing.sm).wrapCenter())
            Box(Modifier.weight(1f).heightIn(min = 44.dp).clip(CircleShape).background(BGradient.accent(c)).pressable(onApprove, Role.Button), contentAlignment = Alignment.Center) {
                Text(stringResource(R.string.pay, r.amount.formatted(locale)), style = bType(BTypography.headline), color = c.onAccent, maxLines = 1)
            }
        }
    }
}

private fun Modifier.wrapCenter() = this.then(Modifier.padding(vertical = 10.dp))

// MARK: Request money / decline

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RequestMoneyPage(person: String, onBack: () -> Unit, onRequest: (Money, TransferPurpose) -> Unit) {
    val locale = LocalConfiguration.current.locales[0]
    var amountText by remember { mutableStateOf("") }
    var purpose by remember { mutableStateOf(TransferPurpose.Family) }
    val amount = Money.eur((amountText.toLongOrNull() ?: 0) * 100)
    val can = amount.minorUnits > 0
    ServicePage(
        title = stringResource(R.string.request_money), subtitle = stringResource(R.string.from, person), onBack = onBack, backIcon = PhIcon.caretLeft,
        footer = { PrimaryButton(if (can) stringResource(R.string.request, amount.formatted(locale)) else stringResource(R.string.request_money), enabled = can) { onRequest(amount, purpose) } },
    ) {
        ServiceAmountField("€", "0", amountText, { amountText = it.filter(Char::isDigit).take(5) })
        Text(stringResource(R.string.what_s_it_for), style = bType(BTypography.callout, FontWeight.SemiBold), color = BTheme.colors.textSecondary)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            TransferPurpose.entries.forEach { p -> ServiceChip(stringResource(p.title), p == purpose) { purpose = p } }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DeclinePage(request: ChatPayMessage.MoneyRequest, onBack: () -> Unit, onDecline: (String?) -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    var reason by remember { mutableStateOf("") }
    val quick = listOf(stringResource(R.string.not_now), stringResource(R.string.wrong_amount), stringResource(R.string.i_ll_call_you))
    ServicePage(
        title = stringResource(R.string.decline, request.amount.formatted(locale)), subtitle = stringResource(R.string.will_see_that_you_declined, request.requesterName),
        onBack = onBack, backIcon = PhIcon.caretLeft,
        footer = {
            Box(Modifier.fillMaxWidth().heightIn(min = BSize.button).clip(CircleShape).background(c.danger).pressable({ onDecline(reason.trim().ifEmpty { null }) }, Role.Button), contentAlignment = Alignment.Center) {
                Text(stringResource(R.string.decline_request), style = bType(BTypography.headline), color = c.onAccent)
            }
        },
    ) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            quick.forEach { q -> ServiceChip(q, reason == q) { reason = if (reason == q) "" else q } }
        }
        ServiceField(stringResource(R.string.add_a_reason_optional), stringResource(R.string.add_a_reason_optional), reason, { reason = it })
    }
}
