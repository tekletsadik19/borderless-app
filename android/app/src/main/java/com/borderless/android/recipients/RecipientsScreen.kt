package com.borderless.android.recipients

import com.borderless.android.R
import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.collectAsState
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BPage
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTextField
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.ChoicePill
import com.borderless.android.design.ChoiceRow
import com.borderless.android.design.InitialsAvatar
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.SearchField
import com.borderless.android.design.SkeletonBlock
import com.borderless.android.design.Spinner
import com.borderless.android.design.SwipeAction
import com.borderless.android.design.SwipeableRow
import com.borderless.android.design.WordsKeyboard
import com.borderless.android.design.bType
import com.borderless.android.design.masked
import com.borderless.android.design.pressable
import com.borderless.android.send.CashPickupLocation
import com.borderless.android.send.PayoutRail
import com.borderless.android.send.Recipient
import kotlinx.coroutines.launch

/** Everyone you have saved, add someone new, and send to a person in one tap. Mirrors iOS `RecipientsTabView`. */
@Composable
fun RecipientsScreen(
    store: RecipientsStore,
    transfers: List<RecipientTransfer>,
    showAdd: Boolean,
    onShowAdd: (Boolean) -> Unit,
    onSend: (Recipient) -> Unit,
    onMessages: () -> Unit = {},
) {
    val c = BTheme.colors
    val state by store.state.collectAsState()
    LaunchedEffect(Unit) { store.load() }
    var search by rememberSaveable { mutableStateOf("") }
    var selectedId by rememberSaveable { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    val rows = remember(state.recipients, search) {
        val q = search.trim()
        state.recipients.filter { q.isEmpty() || it.displayName.contains(q, true) || it.resolvedName.contains(q, true) }
            .sortedBy { it.displayName.lowercase() }
    }

    Column(
        Modifier.fillMaxSize().background(c.background).statusBarsPadding().verticalScroll(rememberScrollState())
            .padding(horizontal = BSpacing.lg).padding(bottom = BSpacing.xl),
        verticalArrangement = Arrangement.spacedBy(BSpacing.lg),
    ) {
        Row(Modifier.fillMaxWidth().padding(top = BSpacing.xs), verticalAlignment = Alignment.CenterVertically) {
            Text(stringResource(R.string.recipients), style = bType(BTypography.largeTitle), color = c.textPrimary, modifier = Modifier.weight(1f))
            Box(
                Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface).pressable(onMessages, Role.Button),
                contentAlignment = Alignment.Center,
            ) { Ph(PhIcon.chatCircleDots, PhWeight.Regular, 22.dp, c.textPrimary, stringResource(R.string.messages)) }
            androidx.compose.foundation.layout.Spacer(Modifier.width(BSpacing.xs))
            Box(
                Modifier.size(BSize.avatar).clip(CircleShape).background(BGradient.accent(c)).pressable({ onShowAdd(true) }),
                contentAlignment = Alignment.Center,
            ) { Ph(PhIcon.plus, PhWeight.Bold, 20.dp, c.onAccent, stringResource(R.string.add_recipient)) }
        }
        when {
            !state.loaded -> Skeleton()
            state.loadFailed && state.recipients.isEmpty() -> Message(stringResource(R.string.couldn_t_load_your_recipients), stringResource(R.string.check_your_connection_and_try_again), stringResource(R.string.try_again)) { store.load(force = true) }
            state.recipients.isEmpty() -> Empty { onShowAdd(true) }
            else -> {
                SearchField(search, { search = it }, stringResource(R.string.search_recipients))
                if (search.isEmpty()) SendAgain(state.recipients, transfers, onSend)
                if (rows.isEmpty()) Text(
                    stringResource(R.string.no_one_matches, search), style = bType(BTypography.callout), color = c.textSecondary,
                    textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth().padding(vertical = BSpacing.lg),
                ) else Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) {
                    rows.forEachIndexed { i, r ->
                        PersonRow(r, onSend = { onSend(r) }, onDetails = { selectedId = r.id },
                            onDelete = { scope.launch { store.remove(r.id) } })
                        if (i < rows.lastIndex) Box(Modifier.padding(start = 76.dp).fillMaxWidth().height(1.dp).background(c.separator))
                    }
                }
            }
        }
    }

    state.recipients.firstOrNull { it.id == selectedId }?.let { r ->
        RecipientDetailSheet(
            r, RecipientStats.summarize(r, transfers),
            onDismiss = { selectedId = null },
            onSend = { selectedId = null; onSend(r) },
            onRename = { store.rename(r.id, it) },
            onDelete = { store.remove(r.id) },
        )
    }
    if (showAdd) AddRecipientSheet(store, onDismiss = { onShowAdd(false) })
}

@Composable
private fun Avatar(r: Recipient, size: androidx.compose.ui.unit.Dp) = InitialsAvatar(r.initials, size, dark = false, inset = true)

@Composable
private fun PersonRow(r: Recipient, onSend: () -> Unit, onDetails: () -> Unit, onDelete: () -> Unit) {
    val c = BTheme.colors
    SwipeableRow(
        leading = listOf(SwipeAction(stringResource(R.string.send), PhIcon.paperPlaneTilt, c.accent, onSend)),
        trailing = listOf(SwipeAction(stringResource(R.string.details), PhIcon.user, c.ink, onDetails), SwipeAction(stringResource(R.string.delete), PhIcon.x, c.danger, onDelete)),
        onClick = onDetails,
    ) {
        Row(Modifier.fillMaxWidth().heightIn(min = 72.dp).padding(horizontal = BSpacing.sm), verticalAlignment = Alignment.CenterVertically) {
            Avatar(r, 52.dp)
            Spacer(Modifier.width(BSpacing.sm))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(r.displayName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text("${r.resolvedName} · ${r.maskedAccount}".masked(), style = bType(BTypography.callout), color = c.textSecondary, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/** One tap to send to the people you pay most. */
@Composable
private fun SendAgain(recipients: List<Recipient>, transfers: List<RecipientTransfer>, onSend: (Recipient) -> Unit) {
    val c = BTheme.colors
    val order = transfers.map { it.recipientName }
    val people = recipients.filter { it.displayName in order }.sortedBy { order.indexOf(it.displayName) }
    if (people.isEmpty()) return
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Text(stringResource(R.string.send_again), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            people.forEach { r ->
                val sendDesc = stringResource(R.string.send_money_to, r.displayName)
                Column(
                    Modifier.width(64.dp).pressable({ onSend(r) }).semantics { contentDescription = sendDesc },
                    horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs),
                ) {
                    Avatar(r, 56.dp)
                    Text(r.displayName, style = bType(BTypography.caption), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

@Composable
private fun Skeleton() {
    Column(Modifier.fillMaxWidth().semantics { contentDescription = "Loading" }, verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        repeat(4) {
            Row(Modifier.heightIn(min = BSize.row), verticalAlignment = Alignment.CenterVertically) {
                SkeletonBlock(height = 48.dp, circle = true)
                Spacer(Modifier.width(BSpacing.sm))
                Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                    SkeletonBlock(width = 120.dp, height = 14.dp, radius = 5.dp)
                    SkeletonBlock(width = 200.dp, height = 10.dp, radius = 4.dp)
                }
            }
        }
    }
}

@Composable
private fun Empty(onAdd: () -> Unit) = Message(stringResource(R.string.no_recipients_yet_2), stringResource(R.string.save_the_people_you_send_money_to_so_nex), stringResource(R.string.add_a_recipient), onAdd)

@Composable
private fun Message(title: String, body: String, action: String, onAction: () -> Unit) {
    val c = BTheme.colors
    Column(Modifier.fillMaxWidth().padding(vertical = BSpacing.xl), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(72.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(PhIcon.addressBook, PhWeight.Regular, 32.dp, c.accent) }
        Text(title, style = bType(BTypography.headline), color = c.textPrimary)
        Text(body, style = bType(BTypography.callout), color = c.textSecondary, textAlign = TextAlign.Center)
        Spacer(Modifier.height(BSpacing.xxs))
        PrimaryButton(action, icon = PhIcon.plus.takeIf { action.startsWith(stringResource(R.string.add)) }, onClick = onAction)
    }
}

// MARK: Detail

private enum class DetailMode { Actions, Renaming, ConfirmDelete }

/** One saved person: who they are on the payout network, when you last sent, and the three things you do with them. */
@Composable
private fun RecipientDetailSheet(
    r: Recipient, stats: RecipientStats, onDismiss: () -> Unit, onSend: () -> Unit,
    onRename: suspend (String) -> Boolean, onDelete: suspend () -> Boolean,
) {
    val c = BTheme.colors
    var mode by remember { mutableStateOf(DetailMode.Actions) }
    var newName by remember { mutableStateOf(r.displayName) }
    var working by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    fun run(block: suspend () -> Boolean) { working = true; scope.launch { val ok = block(); working = false; failed = !ok; if (ok) onDismiss() } }
    BPage(onDismiss) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            InitialsAvatar(r.initials, 72.dp, dark = false)
            Text(r.displayName, style = bType(BTypography.largeTitle), color = c.textPrimary, textAlign = TextAlign.Center)
            Text(r.resolvedName, style = bType(BTypography.callout), color = c.textSecondary)
        }
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.md)) {
            DetailRow(stringResource(R.string.name_on_the_account), r.resolvedName)
            DetailRow(stringResource(R.string.paid_to), r.maskedAccount)
            DetailRow(stringResource(R.string.last_sent), stats.last?.let { "${it.send.formatted()} · ${it.whenLabel}" } ?: stringResource(R.string.not_yet), last = true)
        }
        if (failed) Text(stringResource(R.string.that_didn_t_work_check_your_connection_a), style = bType(BTypography.callout), color = c.danger)
        when (mode) {
            DetailMode.Actions -> Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                PrimaryButton(stringResource(R.string.send_money), icon = PhIcon.paperPlaneTilt, onClick = onSend)
                PrimaryButton(stringResource(R.string.rename), style = ButtonStyle.Secondary) { newName = r.displayName; mode = DetailMode.Renaming }
                Box(Modifier.fillMaxWidth().heightIn(min = BSize.button).pressable({ mode = DetailMode.ConfirmDelete }), contentAlignment = Alignment.Center) {
                    Text(stringResource(R.string.delete_recipient), style = bType(BTypography.headline), color = c.danger)
                }
            }
            DetailMode.Renaming -> Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(stringResource(R.string.what_do_you_call_them), style = bType(BTypography.callout), color = c.textSecondary)
                BTextField(newName, { newName = it.take(RecipientEditorModel.MAX_NAME) }, stringResource(R.string.name), keyboardOptions = WordsKeyboard)
                val trimmed = newName.trim()
                PrimaryButton(stringResource(R.string.save), enabled = trimmed.isNotEmpty() && trimmed != r.displayName, loading = working) { run { onRename(trimmed) } }
                PrimaryButton(stringResource(R.string.cancel), style = ButtonStyle.Outline) { mode = DetailMode.Actions }
            }
            DetailMode.ConfirmDelete -> Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(stringResource(R.string.delete_recipient_title, r.displayName), style = bType(BTypography.headline), color = c.textPrimary)
                Text(stringResource(R.string.your_past_transfers_and_receipts_are_kep), style = bType(BTypography.callout), color = c.textSecondary)
                PrimaryButton(stringResource(R.string.delete_recipient), style = ButtonStyle.Ink, loading = working) { run(onDelete) }
                PrimaryButton(stringResource(R.string.cancel), style = ButtonStyle.Outline) { mode = DetailMode.Actions }
            }
        }
    }
}

@Composable
private fun DetailRow(title: String, value: String, last: Boolean = false) {
    val c = BTheme.colors
    Column {
        Row(Modifier.fillMaxWidth().heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(title, style = bType(BTypography.callout), color = c.textSecondary)
            Spacer(Modifier.width(BSpacing.sm))
            Text(value.masked(), style = bType(BTypography.callout), color = c.textPrimary, textAlign = TextAlign.End, modifier = Modifier.weight(1f))
        }
        if (!last) Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
    }
}

// MARK: Add

/** Add a saved recipient (iOS `AddRecipientSheet`): rail, account number, the name on file, then a nickname. */
@Composable
private fun AddRecipientSheet(store: RecipientsStore, onDismiss: () -> Unit) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    val existing = remember { store.state.value.recipients }
    val model = remember { RecipientEditorModel(store.repository, existing, scope) }
    val s by model.state.collectAsState()
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    BPage(
        onDismiss, title = stringResource(R.string.add_recipient),
        footer = {
            PrimaryButton(stringResource(R.string.save_recipient), enabled = s.canSave, loading = s.isSaving) {
                scope.launch {
                    model.settle()
                    if (model.save() != null) { store.load(force = true); onDismiss() }
                }
            }
        },
    ) {
        Text(stringResource(R.string.we_check_the_name_on_the_account_before), style = bType(BTypography.body), color = c.textSecondary)
        ChoiceRow { PayoutRail.entries.forEach { ChoicePill(it.label, s.rail == it) { model.selectRail(it) } } }
        if (s.rail == PayoutRail.CashPickup) {
            Label(stringResource(R.string.pickup_location))
            ChoiceRow { CashPickupLocation.entries.forEach { ChoicePill(it.label, s.pickupLocation == it) { model.selectPickupLocation(it) } } }
            Label(stringResource(R.string.recipient_s_full_name_as_shown_on_their))
            BTextField(s.pickupName, model::setPickupName, stringResource(R.string.full_name), keyboardOptions = WordsKeyboard)
        } else {
            Label(stringResource(R.string.account_number))
            BTextField(
                s.reference, model::setReference, stringResource(R.string.account_number), monospacedDigits = true, focusRequester = focus,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            )
        }
        NameCheckView(s)
        if (s.resolvedName != null) {
            Label(stringResource(R.string.what_do_you_call_them))
            BTextField(s.displayName, model::setDisplayName, stringResource(R.string.for_example_mom), keyboardOptions = WordsKeyboard)
        }
        FailureNote(s.failure)
    }
}

@Composable
private fun Label(text: String) = Text(text, style = bType(BTypography.callout), color = BTheme.colors.textSecondary)

@Composable
private fun NameCheckView(s: EditorState) {
    val c = BTheme.colors
    when (val check = s.nameCheck) {
        NameCheck.Idle -> Unit
        NameCheck.Checking -> Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Spinner(c.textSecondary, 18.dp); Text(stringResource(R.string.checking), style = bType(BTypography.callout), color = c.textSecondary)
        }
        is NameCheck.Found -> Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md)
                .semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Ph(PhIcon.checkCircle, PhWeight.Fill, 26.dp, c.success)
            Column {
                Text(check.name, style = bType(BTypography.headline), color = c.textPrimary)
                Text(if (s.rail == PayoutRail.CashPickup) stringResource(R.string.they_ll_show_id_with_this_name) else stringResource(R.string.name_on_the_account), style = bType(BTypography.caption), color = c.textSecondary)
            }
        }
        NameCheck.NotFound -> Note(stringResource(R.string.we_couldn_t_find_that_account_check_the))
        NameCheck.Failed -> Note(stringResource(R.string.we_couldn_t_check_that_account_check_you))
    }
}

@Composable
private fun FailureNote(f: EditorFailure?) = when (f) {
    null -> Unit
    EditorFailure.Network -> Note(stringResource(R.string.something_went_wrong_check_your_connecti))
    EditorFailure.NameChanged -> Note(stringResource(R.string.the_name_on_the_account_changed_check_th))
    is EditorFailure.Duplicate -> Note(stringResource(R.string.you_ve_already_saved_this_account_as, f.savedAs))
}

@Composable
private fun Note(text: String) = Text(text, style = bType(BTypography.callout), color = BTheme.colors.danger, modifier = Modifier.fillMaxWidth())
