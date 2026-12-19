package com.borderless.android.recipients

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
            Text("Recipients", style = bType(BTypography.largeTitle), color = c.textPrimary, modifier = Modifier.weight(1f))
            Box(
                Modifier.size(BSize.avatar).clip(CircleShape).background(BGradient.accent(c)).pressable({ onShowAdd(true) }),
                contentAlignment = Alignment.Center,
            ) { Ph(PhIcon.plus, PhWeight.Bold, 20.dp, c.onAccent, "Add recipient") }
        }
        when {
            !state.loaded -> Skeleton()
            state.loadFailed && state.recipients.isEmpty() -> Message("Couldn't load your recipients", "Check your connection and try again.", "Try again") { store.load(force = true) }
            state.recipients.isEmpty() -> Empty { onShowAdd(true) }
            else -> {
                SearchField(search, { search = it }, "Search recipients")
                if (search.isEmpty()) SendAgain(state.recipients, transfers, onSend)
                if (rows.isEmpty()) Text(
                    "No one matches \"$search\".", style = bType(BTypography.callout), color = c.textSecondary,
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
        leading = listOf(SwipeAction("Send", PhIcon.paperPlaneTilt, c.accent, onSend)),
        trailing = listOf(SwipeAction("Details", PhIcon.user, c.ink, onDetails), SwipeAction("Delete", PhIcon.x, c.danger, onDelete)),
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
        Text("Send again", style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            people.forEach { r ->
                Column(
                    Modifier.width(64.dp).pressable({ onSend(r) }).semantics { contentDescription = "Send money to ${r.displayName}" },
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
private fun Empty(onAdd: () -> Unit) = Message("No recipients yet", "Save the people you send money to, so next time it takes one tap.", "Add a recipient", onAdd)

@Composable
private fun Message(title: String, body: String, action: String, onAction: () -> Unit) {
    val c = BTheme.colors
    Column(Modifier.fillMaxWidth().padding(vertical = BSpacing.xl), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(72.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(PhIcon.addressBook, PhWeight.Regular, 32.dp, c.accent) }
        Text(title, style = bType(BTypography.headline), color = c.textPrimary)
        Text(body, style = bType(BTypography.callout), color = c.textSecondary, textAlign = TextAlign.Center)
        Spacer(Modifier.height(BSpacing.xxs))
        PrimaryButton(action, icon = PhIcon.plus.takeIf { action.startsWith("Add") }, onClick = onAction)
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
            DetailRow("Name on the account", r.resolvedName)
            DetailRow("Paid to", r.maskedAccount)
            DetailRow("Last sent", stats.last?.let { "${it.send.formatted()} · ${it.whenLabel}" } ?: "Not yet", last = true)
        }
        if (failed) Text("That didn't work. Check your connection and try again.", style = bType(BTypography.callout), color = c.danger)
        when (mode) {
            DetailMode.Actions -> Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                PrimaryButton("Send money", icon = PhIcon.paperPlaneTilt, onClick = onSend)
                PrimaryButton("Rename", style = ButtonStyle.Secondary) { newName = r.displayName; mode = DetailMode.Renaming }
                Box(Modifier.fillMaxWidth().heightIn(min = BSize.button).pressable({ mode = DetailMode.ConfirmDelete }), contentAlignment = Alignment.Center) {
                    Text("Delete recipient", style = bType(BTypography.headline), color = c.danger)
                }
            }
            DetailMode.Renaming -> Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text("What do you call them?", style = bType(BTypography.callout), color = c.textSecondary)
                BTextField(newName, { newName = it.take(RecipientEditorModel.MAX_NAME) }, "Name", keyboardOptions = WordsKeyboard)
                val trimmed = newName.trim()
                PrimaryButton("Save", enabled = trimmed.isNotEmpty() && trimmed != r.displayName, loading = working) { run { onRename(trimmed) } }
                PrimaryButton("Cancel", style = ButtonStyle.Outline) { mode = DetailMode.Actions }
            }
            DetailMode.ConfirmDelete -> Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text("Delete ${r.displayName}?", style = bType(BTypography.headline), color = c.textPrimary)
                Text("Your past transfers and receipts are kept.", style = bType(BTypography.callout), color = c.textSecondary)
                PrimaryButton("Delete recipient", style = ButtonStyle.Ink, loading = working) { run(onDelete) }
                PrimaryButton("Cancel", style = ButtonStyle.Outline) { mode = DetailMode.Actions }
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
        onDismiss, title = "Add recipient",
        footer = {
            PrimaryButton("Save recipient", enabled = s.canSave, loading = s.isSaving) {
                scope.launch {
                    model.settle()
                    if (model.save() != null) { store.load(force = true); onDismiss() }
                }
            }
        },
    ) {
        Text("We check the name on the account before you can save it.", style = bType(BTypography.body), color = c.textSecondary)
        ChoiceRow { PayoutRail.entries.forEach { ChoicePill(it.label, s.rail == it) { model.selectRail(it) } } }
        if (s.rail == PayoutRail.CashPickup) {
            Label("Pickup location")
            ChoiceRow { CashPickupLocation.entries.forEach { ChoicePill(it.label, s.pickupLocation == it) { model.selectPickupLocation(it) } } }
            Label("Recipient's full name, as shown on their ID")
            BTextField(s.pickupName, model::setPickupName, "Full name", keyboardOptions = WordsKeyboard)
        } else {
            Label("Account number")
            BTextField(
                s.reference, model::setReference, "Account number", monospacedDigits = true, focusRequester = focus,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            )
        }
        NameCheckView(s)
        if (s.resolvedName != null) {
            Label("What do you call them?")
            BTextField(s.displayName, model::setDisplayName, "For example: Mom", keyboardOptions = WordsKeyboard)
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
            Spinner(c.textSecondary, 18.dp); Text("Checking…", style = bType(BTypography.callout), color = c.textSecondary)
        }
        is NameCheck.Found -> Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md)
                .semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Ph(PhIcon.checkCircle, PhWeight.Fill, 26.dp, c.success)
            Column {
                Text(check.name, style = bType(BTypography.headline), color = c.textPrimary)
                Text(if (s.rail == PayoutRail.CashPickup) "They'll show ID with this name" else "Name on the account", style = bType(BTypography.caption), color = c.textSecondary)
            }
        }
        NameCheck.NotFound -> Note("We couldn't find that account. Check the number and the provider.")
        NameCheck.Failed -> Note("We couldn't check that account. Check your connection and try again.")
    }
}

@Composable
private fun FailureNote(f: EditorFailure?) = when (f) {
    null -> Unit
    EditorFailure.Network -> Note("Something went wrong. Check your connection and try again.")
    EditorFailure.NameChanged -> Note("The name on the account changed. Check the details and try again.")
    is EditorFailure.Duplicate -> Note("You've already saved this account as ${f.savedAs}.")
}

@Composable
private fun Note(text: String) = Text(text, style = bType(BTypography.callout), color = BTheme.colors.danger, modifier = Modifier.fillMaxWidth())
