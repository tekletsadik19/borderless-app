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
import androidx.compose.foundation.layout.fillMaxHeight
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
import androidx.compose.runtime.Stable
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
    data class PayBill(val photo: ChatPayMessage.BillPhoto, val origin: ChatPayOrigin) : Page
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
    bills: com.borderless.android.bills.BillPayRepository,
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
                    onPayBill = { photo -> stack.add(Page.PayBill(photo, page.origin)) },
                )
            }
            is Page.Request -> {
                val model = remember(page) { ChatPayThreadModel(repo, ChatPayOrigin.Recipient(page.recipientId), scope) }
                RequestMoneyPage(page.person, onBack = ::back) { amount, purpose -> model.requestMoney(amount, purpose); back() }
            }
            is Page.PayBill -> {
                val model = remember(page) { ChatPayThreadModel(repo, page.origin, scope).also { it.load() } }
                PayBillPage(page.photo, bills, onBack = ::back) { reference -> model.markBillPaid(page.photo, reference) }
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
        is ChatPayMessage.BillPhoto -> stringResource(R.string.bill_photo)
        is ChatPayMessage.VoiceNote -> stringResource(R.string.voice_note)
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
    onOpenTransfer: (TransferItem) -> Unit, onPayBill: (ChatPayMessage.BillPhoto) -> Unit,
) {
    val c = BTheme.colors
    val s by model.state.collectAsState()
    val voice = rememberVoiceState(model)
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
                        is ChatPayMessage.BillPhoto -> BillCard(m, onPayBill)
                        is ChatPayMessage.VoiceNote -> VoiceBubble(m, voice)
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
            ActionChip(stringResource(R.string.bill_photo), PhIcon.fileText) { model.attachBillPhoto() }
        }
        Composer(s.draft, s.canSend, model::setDraft, model::sendDraft, voice)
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
private fun Composer(draft: String, canSend: Boolean, onDraft: (String) -> Unit, onSend: () -> Unit, voice: VoiceState) {
    val c = BTheme.colors
    if (voice.recording) {
        // Recording takes the composer's place: cancel, a live level meter and timer, and send.
        Row(Modifier.fillMaxWidth().padding(BSpacing.md), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Box(Modifier.size(44.dp).clip(CircleShape).background(c.surface).pressable(voice::cancel, Role.Button), contentAlignment = Alignment.Center) {
                Ph(PhIcon.x, PhWeight.Bold, 18.dp, c.textPrimary, stringResource(R.string.cancel_recording))
            }
            Row(Modifier.weight(1f).heightIn(min = 44.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.sm), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Box(Modifier.size(10.dp).clip(CircleShape).background(c.danger))
                Text(clock(voice.elapsedMs), style = bType(BTypography.callout).copy(fontFeatureSettings = "tnum"), color = c.textPrimary)
                Bars(voice.live, c.danger, Modifier.weight(1f).height(24.dp))
            }
            Box(Modifier.size(44.dp).clip(CircleShape).background(c.accent).pressable(voice::send, Role.Button), contentAlignment = Alignment.Center) {
                Ph(PhIcon.paperPlaneTilt, PhWeight.Fill, 20.dp, c.onAccent, stringResource(R.string.send_voice_note))
            }
        }
        return
    }
    Row(Modifier.fillMaxWidth().padding(BSpacing.md), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Box(Modifier.weight(1f).heightIn(min = 44.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs), contentAlignment = Alignment.CenterStart) {
            if (draft.isEmpty()) Text(stringResource(R.string.write_a_message), style = bType(BTypography.body), color = c.textSecondary)
            BasicTextField(
                draft, onDraft, Modifier.fillMaxWidth().semantics { contentDescription = "Write a message" },
                textStyle = bType(BTypography.body).copy(color = c.textPrimary), cursorBrush = SolidColor(c.accent), maxLines = 4,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
            )
        }
        // With nothing typed the button is a microphone; with a draft it sends, like every chat app.
        if (draft.isBlank()) Box(Modifier.size(44.dp).clip(CircleShape).background(c.accent).pressable(voice::start, Role.Button), contentAlignment = Alignment.Center) {
            Ph(PhIcon.microphone, PhWeight.Fill, 20.dp, c.onAccent, stringResource(R.string.record_a_voice_note))
        } else Box(
            Modifier.size(44.dp).clip(CircleShape).background(if (canSend) c.accent else c.textSecondary.copy(alpha = 0.4f)).let { if (canSend) it.pressable(onSend) else it },
            contentAlignment = Alignment.Center,
        ) { Ph(PhIcon.paperPlaneTilt, PhWeight.Fill, 20.dp, c.onAccent, stringResource(R.string.send_message)) }
    }
}

private fun clock(ms: Long): String { val s = (ms / 1000).toInt(); return "%d:%02d".format(s / 60, s % 60) }

/** Loudness bars, drawn as rounded columns. */
@Composable
private fun Bars(values: List<Float>, tint: Color, modifier: Modifier = Modifier, played: Float = 1f) {
    val c = BTheme.colors
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(2.dp), verticalAlignment = Alignment.CenterVertically) {
        values.forEachIndexed { i, v ->
            val on = (i + 1).toFloat() / values.size.coerceAtLeast(1) <= played
            Box(Modifier.width(3.dp).fillMaxHeightFraction(v.coerceIn(0.1f, 1f)).clip(CircleShape).background(if (on) tint else c.textSecondary.copy(alpha = 0.35f)))
        }
    }
}

private fun Modifier.fillMaxHeightFraction(f: Float) = this.then(Modifier.fillMaxHeight(f))

/** Microphone permission, the recorder and the player for one open thread. */
@Stable
private class VoiceState(
    val recorder: VoiceRecorder, val player: VoicePlayer, private val ask: () -> Unit, private val onFinished: (Recording) -> Unit,
) {
    var recording by mutableStateOf(false); private set
    var elapsedMs by mutableStateOf(0L); private set
    var live by mutableStateOf(emptyList<Float>()); private set
    var playingId by mutableStateOf<String?>(null); private set
    var progress by mutableStateOf(0f); private set
    private val levels = mutableListOf<Int>()

    /** Taps the microphone: asks for permission the first time, then starts recording. */
    fun start() = ask()

    fun begin() {
        player.stop()
        if (recorder.start()) { levels.clear(); live = emptyList(); elapsedMs = 0; recording = true }
    }

    fun tick() {
        if (!recording) return
        elapsedMs = recorder.elapsedMs
        levels += recorder.sample()
        live = Waveform.bars(levels.toList(), 24)
    }

    fun cancel() { recorder.cancel(); recording = false }
    fun send() { recording = false; recorder.finish()?.let(onFinished) }

    fun toggle(id: String, path: String) { player.toggle(id, path); sync() }
    fun sync() { playingId = player.playingId; progress = player.progress() }
}

@Composable
private fun rememberVoiceState(model: ChatPayThreadModel): VoiceState {
    val context = androidx.compose.ui.platform.LocalContext.current
    val holder = remember { arrayOfNulls<VoiceState>(1) }
    val permission = androidx.activity.compose.rememberLauncherForActivityResult(androidx.activity.result.contract.ActivityResultContracts.RequestPermission()) { granted -> if (granted) holder[0]?.begin() }
    val state = remember {
        VoiceState(
            VoiceRecorder(context), VoicePlayer(),
            ask = {
                if (androidx.core.content.ContextCompat.checkSelfPermission(context, android.Manifest.permission.RECORD_AUDIO) == android.content.pm.PackageManager.PERMISSION_GRANTED) holder[0]?.begin()
                else permission.launch(android.Manifest.permission.RECORD_AUDIO)
            },
            onFinished = { r -> model.attachVoiceNote(r.file.absolutePath, r.durationMs, r.waveform) },
        ).also { holder[0] = it }
    }
    // About ten times a second while recording or playing: the timer, the level meter and the play position.
    LaunchedEffect(state) { while (true) { state.tick(); state.sync(); kotlinx.coroutines.delay(100) } }
    androidx.compose.runtime.DisposableEffect(state) { onDispose { state.recorder.cancel(); state.player.stop() } }
    return state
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

/** #39: tapping an unpaid bill of yours opens Pay this bill, which runs the same rules as Pay a Bill. */
@Composable
private fun BillCard(m: ChatPayMessage.BillPhoto, onPay: (ChatPayMessage.BillPhoto) -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val payable = m.isMine && m.status == BillPhotoStatus.Attached
    FlatCard(m.isMine, onClick = if (payable) ({ onPay(m) }) else null) {
        CardHeader(PhIcon.fileText, stringResource(R.string.bill_photo), timeText(m.sentAt, locale)) {
            when (m.status) {
                BillPhotoStatus.Attached -> Pill(stringResource(R.string.unpaid), c.textSecondary)
                is BillPhotoStatus.Paid -> Pill(stringResource(R.string.paid_2), c.success)
            }
        }
        Text(m.filename, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1)
        Row(verticalAlignment = Alignment.CenterVertically) {
            val status = m.status
            when (status) {
                BillPhotoStatus.Attached -> Text(if (m.isMine) stringResource(R.string.tap_to_pay_this_bill) else stringResource(R.string.waiting_to_be_paid), style = bType(BTypography.callout), color = if (payable) c.accent else c.textSecondary, modifier = Modifier.weight(1f))
                is BillPhotoStatus.Paid -> Text(stringResource(R.string.paid, status.reference), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
            }
            if (payable) Ph(PhIcon.caretRight, PhWeight.Bold, 11.dp, c.accent)
        }
    }
}

/** A voice note: play or pause, the bars it was recorded with (filled as it plays), and how long it runs. */
@Composable
private fun VoiceBubble(m: ChatPayMessage.VoiceNote, voice: VoiceState) {
    val c = BTheme.colors
    val playing = voice.playingId == m.id
    val fg = if (m.isMine) c.onAccent else c.textPrimary
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (m.isMine) Alignment.End else Alignment.Start, verticalArrangement = Arrangement.spacedBy(2.dp)) {
        if (!m.isMine && m.senderName != null) Text(m.senderName, style = bType(BTypography.caption), color = c.textSecondary, modifier = Modifier.padding(start = BSpacing.xs))
        Row(
            Modifier.widthIn(max = 280.dp).clip(RoundedCornerShape(BRadius.md)).background(if (m.isMine) c.accent else c.surface).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
        ) {
            Box(Modifier.size(36.dp).clip(CircleShape).background(fg.copy(alpha = 0.16f)).pressable({ voice.toggle(m.id, m.filePath) }, Role.Button), contentAlignment = Alignment.Center) {
                Ph(if (playing) PhIcon.pause else PhIcon.play, PhWeight.Fill, 16.dp, fg, if (playing) stringResource(R.string.pause_voice_note) else stringResource(R.string.play_voice_note))
            }
            Bars(m.waveform, fg, Modifier.width(132.dp).height(28.dp), played = if (playing) voice.progress else 1f)
            Text(clock(m.durationMs), style = bType(BTypography.caption).copy(fontFeatureSettings = "tnum"), color = fg)
        }
    }
}

/** The bridge from a bill photo to a payment (#39 to #30): pick the biller, confirm the account name, pay. */
@Composable
private fun PayBillPage(photo: ChatPayMessage.BillPhoto, bills: com.borderless.android.bills.BillPayRepository, onBack: () -> Unit, onPaid: (String) -> Unit) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    val locale = LocalConfiguration.current.locales[0]
    var billers by remember { mutableStateOf(emptyList<com.borderless.android.bills.Biller>()) }
    var biller by remember { mutableStateOf<com.borderless.android.bills.Biller?>(null) }
    var reference by remember { mutableStateOf("") }
    var confirmedName by remember { mutableStateOf<String?>(null) }
    var amountText by remember { mutableStateOf("") }
    var working by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    var paid by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { billers = runCatching { bills.billers() }.getOrDefault(emptyList()) }
    val birr = com.borderless.android.home.Money((amountText.toLongOrNull() ?: 0) * 100, "ETB")
    val empty = com.borderless.android.bills.BillQuote(birr, com.borderless.android.home.Money(0, "EUR"), com.borderless.android.home.Money(0, "EUR"))
    val quote by androidx.compose.runtime.produceState(empty, amountText) {
        value = empty
        if (birr.minorUnits > 0) { kotlinx.coroutines.delay(250); value = runCatching { bills.quote(birr, com.borderless.android.wallet.Currency.EUR) }.getOrDefault(empty) }
    }
    ServicePage(
        title = stringResource(R.string.pay_this_bill), onBack = onBack, backIcon = PhIcon.caretLeft,
        footer = {
            val b = biller
            val name = confirmedName
            when {
                paid -> PrimaryButton(stringResource(R.string.done), onClick = onBack)
                b != null && name != null -> PrimaryButton(stringResource(R.string.pay, quote.pay.formatted(locale)), enabled = birr.minorUnits > 0 && !working, loading = working) {
                    working = true; failed = false
                    scope.launch {
                        val receipt = runCatching { bills.pay(b, reference, name, quote, photo.id) }.getOrNull()
                        working = false
                        if (receipt != null) { paid = true; onPaid(receipt.reference) } else failed = true
                    }
                }
                b != null -> PrimaryButton(stringResource(R.string.check_name), enabled = reference.filter(Char::isDigit).length >= 6 && !working, loading = working) {
                    working = true; failed = false
                    scope.launch { confirmedName = runCatching { bills.confirmName(b, reference) }.getOrNull(); failed = confirmedName == null; working = false }
                }
            }
        },
    ) {
        val b = biller
        if (paid) Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.CenterVertically) {
            Ph(PhIcon.check, PhWeight.Bold, 16.dp, c.success); Text(stringResource(R.string.paid_2), style = bType(BTypography.headline), color = c.success)
        } else if (b != null) {
            Text(b.name, style = bType(BTypography.headline), color = c.textPrimary)
            val name = confirmedName
            if (name != null) {
                Text(stringResource(R.string.confirmed, name), style = bType(BTypography.callout), color = c.success)
                ServiceAmountField("ETB", "0", amountText, { amountText = it.filter(Char::isDigit).take(7) })
            } else ServiceField(b.referenceLabel, b.referenceLabel, reference, { reference = it.filter(Char::isDigit).take(16) }, keyboardType = KeyboardType.Number)
            if (failed) Text(stringResource(R.string.we_couldn_t_do_that_check_the_details_an), style = bType(BTypography.callout), color = c.danger)
        } else billers.forEach { item ->
            Text(item.name, style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.fillMaxWidth().heightIn(min = 44.dp).pressable({ biller = item }, Role.Button).padding(vertical = BSpacing.xs))
        }
    }
}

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
