package com.borderless.android.help

import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BPage
import com.borderless.android.design.BFlow
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.SearchField
import com.borderless.android.design.bType
import com.borderless.android.design.pressable

private sealed interface HelpRoute {
    data object Topics : HelpRoute
    data class Topic(val topic: HelpTopic) : HelpRoute
    data class Article(val id: String) : HelpRoute
    data class Handoff(val id: String) : HelpRoute
}

@Composable
private fun language(): String = LocalConfiguration.current.locales[0].language

/** Help center: topics, then articles, then one article. Three taps at most (iOS `HelpCenterView`). */
@Composable
fun HelpCenterFlow(onDismiss: () -> Unit) {
    val c = BTheme.colors
    val lang = language()
    var stack by remember { mutableStateOf(listOf<HelpRoute>(HelpRoute.Topics)) }
    var query by rememberSaveable { mutableStateOf("") }
    val route = stack.last()
    BFlow(onDismiss) { close ->
        BackHandler(enabled = stack.size > 1) { stack = stack.dropLast(1) }
        Column(Modifier.fillMaxSize().background(c.background).statusBarsPadding().navigationBarsPadding()) {
            Row(Modifier.fillMaxWidth().heightIn(min = BSize.topBar).padding(horizontal = BSpacing.lg), verticalAlignment = Alignment.CenterVertically) {
                if (stack.size > 1) Box(Modifier.size(40.dp).clip(CircleShape).background(c.surface).pressable({ stack = stack.dropLast(1) }), contentAlignment = Alignment.Center) {
                    Ph(PhIcon.caretLeft, PhWeight.Bold, 18.dp, c.textPrimary, stringResource(R.string.back))
                }
                Spacer(Modifier.weight(1f))
                Box(Modifier.offset(x = 12.dp).size(44.dp).pressable(close, Role.Button), contentAlignment = Alignment.Center) {
                    Ph(PhIcon.x, PhWeight.Bold, 20.dp, c.textPrimary, stringResource(R.string.close))
                }
            }
            Column(
                Modifier.weight(1f).fillMaxWidth().widthIn(max = 600.dp).verticalScroll(rememberScrollState()).padding(horizontal = BSpacing.lg).padding(bottom = BSpacing.xl),
                verticalArrangement = Arrangement.spacedBy(BSpacing.md),
            ) {
                when (route) {
                    HelpRoute.Topics -> {
                        Text(stringResource(R.string.help_center), style = bType(BTypography.largeTitle), color = c.textPrimary)
                        SearchField(query, { query = it }, stringResource(R.string.search_help))
                        if (query.isBlank()) HelpCard {
                            HelpTopic.entries.forEachIndexed { i, t ->
                                HelpRow(HelpLibrary.title(t).resolved(lang), null, isLast = i == HelpTopic.entries.lastIndex) { stack = stack + HelpRoute.Topic(t) }
                            }
                        } else {
                            val found = HelpSearch.search(query, lang)
                            if (found.isEmpty()) Text(stringResource(R.string.no_articles_match_your_search), style = bType(BTypography.body), color = c.textSecondary)
                            else ArticleList(found, lang) { stack = stack + HelpRoute.Article(it.id) }
                        }
                    }
                    is HelpRoute.Topic -> {
                        Text(HelpLibrary.title(route.topic).resolved(lang), style = bType(BTypography.largeTitle), color = c.textPrimary)
                        ArticleList(HelpLibrary.articles(route.topic), lang) { stack = stack + HelpRoute.Article(it.id) }
                    }
                    is HelpRoute.Article -> HelpLibrary.articles.firstOrNull { it.id == route.id }?.let { a ->
                        ArticleBody(a, lang) { stack = stack + HelpRoute.Handoff(a.id) }
                    }
                    is HelpRoute.Handoff -> HelpLibrary.articles.firstOrNull { it.id == route.id }?.let { a -> Handoff(a, lang) }
                }
            }
        }
    }
}

@Composable
private fun HelpCard(content: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(BTheme.colors.surface)) { content() }
}

@Composable
private fun HelpRow(title: String, detail: String?, isLast: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Column {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 44.dp).pressable(onClick).padding(BSpacing.sm),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                Text(title, style = bType(BTypography.headline), color = c.textPrimary)
                if (detail != null) Text(detail, style = bType(BTypography.callout), color = c.textSecondary)
            }
            Ph(PhIcon.caretRight, PhWeight.Regular, 16.dp, c.textSecondary)
        }
        if (!isLast) Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
    }
}

@Composable
private fun ArticleList(articles: List<HelpArticle>, lang: String, onOpen: (HelpArticle) -> Unit) = HelpCard {
    articles.forEachIndexed { i, a -> HelpRow(a.title.resolved(lang), a.summary.resolved(lang), i == articles.lastIndex) { onOpen(a) } }
}

@Composable
private fun ArticleBody(article: HelpArticle, lang: String, onTalk: () -> Unit) {
    val c = BTheme.colors
    var helpful by rememberSaveable(article.id) { mutableStateOf<Boolean?>(null) }
    Text(article.title.resolved(lang), style = bType(BTypography.title), color = c.textPrimary)
    Text(article.body.resolved(lang), style = bType(BTypography.body), color = c.textPrimary)
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        helpful?.let {
            Text(stringResource(if (it) R.string.thanks_for_your_feedback else R.string.thanks_we_will_keep_improving_this_artic), style = bType(BTypography.callout), color = c.textSecondary)
        } ?: run {
            Text(stringResource(R.string.was_this_helpful), style = bType(BTypography.headline), color = c.textPrimary)
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                Box(Modifier.weight(1f)) { PrimaryButton(stringResource(R.string.yes), style = ButtonStyle.Outline) { helpful = true } }
                Box(Modifier.weight(1f)) { PrimaryButton(stringResource(R.string.no), style = ButtonStyle.Outline) { helpful = false } }
            }
        }
        Text(stringResource(R.string.still_need_help), style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.padding(top = BSpacing.xs))
        PrimaryButton(stringResource(R.string.talk_to_a_person), icon = PhIcon.users, onClick = onTalk)
    }
}

/** The offline support handoff: makes the attached article visible now; a real client submits it later. */
@Composable
private fun Handoff(article: HelpArticle, lang: String) {
    val c = BTheme.colors
    var message by rememberSaveable { mutableStateOf("") }
    var started by rememberSaveable { mutableStateOf(false) }
    Text(stringResource(R.string.talk_to_a_person), style = bType(BTypography.largeTitle), color = c.textPrimary)
    Text(stringResource(R.string.we_ll_attach_the_help_article_you_were_r), style = bType(BTypography.body), color = c.textSecondary)
    if (started) Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.success.copy(alpha = 0.12f)).padding(BSpacing.md),
        horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Ph(PhIcon.checkCircle, PhWeight.Fill, 22.dp, c.success)
        Text(
            stringResource(if (message.isBlank()) R.string.your_support_chat_is_ready_the_article_i else R.string.your_message_and_the_article_are_attache),
            style = bType(BTypography.callout), color = c.textSecondary,
        )
    }
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md), horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(BSize.avatar).clip(CircleShape).background(c.background), contentAlignment = Alignment.Center) { Ph(PhIcon.fileText, PhWeight.Regular, 22.dp, c.accent) }
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
            Text(stringResource(R.string.help_article_attached), style = bType(BTypography.caption, FontWeight.SemiBold), color = c.textSecondary)
            Text(article.title.en, style = bType(BTypography.headline), color = c.textPrimary)
        }
    }
    Text(stringResource(R.string.what_do_you_need_help_with), style = bType(BTypography.headline), color = c.textPrimary)
    MultilineField(message, { message = it }, stringResource(R.string.add_a_message_optional), minHeight = 96.dp)
    PrimaryButton(stringResource(R.string.start_chat), icon = PhIcon.paperPlaneTilt, enabled = !started) { started = true }
}

@Composable
private fun MultilineField(value: String, onChange: (String) -> Unit, placeholder: String, minHeight: androidx.compose.ui.unit.Dp) {
    val c = BTheme.colors
    Box(Modifier.fillMaxWidth().heightIn(min = minHeight).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.sm)) {
        if (value.isEmpty()) Text(placeholder, style = bType(BTypography.body), color = c.textSecondary)
        BasicTextField(
            value, onChange, textStyle = bType(BTypography.body).copy(color = c.textPrimary), cursorBrush = SolidColor(c.accent),
            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
            modifier = Modifier.fillMaxWidth().semantics { contentDescription = placeholder },
        )
    }
}

/** A transfer the sender can say a problem is about. */
data class ProblemTransfer(val id: String, val label: String)

@Composable
private fun categoryTitle(c: ProblemCategory) = stringResource(when (c) {
    ProblemCategory.MoneyNotReceived -> R.string.money_not_received
    ProblemCategory.WrongAmount -> R.string.wrong_amount
    ProblemCategory.Unauthorised -> R.string.unauthorised_transfer
    ProblemCategory.AppBug -> R.string.app_problem
    ProblemCategory.Other -> R.string.something_else
})

/** Report a problem: what went wrong, which transfer, what happened, then a reference (iOS `ReportProblemView`). */
@Composable
fun ReportProblemPage(transfers: List<ProblemTransfer>, prefillTransferId: String?, repo: SupportRepository, onDismiss: () -> Unit) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    val model = remember { ReportModel(repo, scope, prefillTransferId) }
    val s by model.state.collectAsState()
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri -> model.setAttachment(uri != null) }
    BPage(onDismiss, title = stringResource(R.string.report_a_problem), footer = if (s.reference == null) ({
        PrimaryButton(stringResource(if (s.failed) R.string.try_again else R.string.send_report), enabled = s.canSubmit, loading = s.submitting, onClick = model::submit)
    }) else ({ PrimaryButton(stringResource(R.string.done), onClick = onDismiss) })) {
        val reference = s.reference
        if (reference != null) {
            Ph(PhIcon.checkCircle, PhWeight.Fill, 48.dp, c.success)
            Text(stringResource(R.string.we_got_your_report), style = bType(BTypography.title), color = c.textPrimary)
            Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md).semantics(mergeDescendants = true) {}, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(stringResource(R.string.your_reference), style = bType(BTypography.caption), color = c.textSecondary)
                Text(reference, style = bType(BTypography.title), color = c.textPrimary)
            }
            Text(stringResource(R.string.what_happens_next), style = bType(BTypography.headline), color = c.textPrimary)
            Text(stringResource(R.string.a_person_from_our_support_team_replies_t), style = bType(BTypography.body), color = c.textSecondary)
        } else {
            Text(stringResource(R.string.what_went_wrong), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
            ProblemCategory.entries.forEach { cat ->
                val on = s.category == cat
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 44.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface)
                        .pressable({ model.selectCategory(cat) }, Role.RadioButton).padding(horizontal = BSpacing.md).semantics { selected = on },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(categoryTitle(cat), style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f))
                    if (on) Ph(PhIcon.checkCircle, PhWeight.Fill, 22.dp, c.accent)
                }
            }
            if (transfers.isNotEmpty()) {
                Text(stringResource(R.string.which_transfer_optional), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
                var open by remember { mutableStateOf(false) }
                val none = stringResource(R.string.not_about_a_transfer)
                Box {
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 44.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).pressable({ open = true }).padding(horizontal = BSpacing.md),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(transfers.firstOrNull { it.id == s.transferId }?.label ?: none, style = bType(BTypography.body), color = c.accent, modifier = Modifier.weight(1f))
                        Ph(PhIcon.caretDown, PhWeight.Bold, 14.dp, c.accent)
                    }
                    DropdownMenu(open, { open = false }) {
                        DropdownMenuItem({ Text(none) }, onClick = { model.selectTransfer(null); open = false })
                        transfers.take(10).forEach { t -> DropdownMenuItem({ Text(t.label) }, onClick = { model.selectTransfer(t.id); open = false }) }
                    }
                }
            }
            Text(stringResource(R.string.tell_us_what_happened), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
            MultilineField(s.description, model::setDescription, stringResource(R.string.description), minHeight = 120.dp)
            Text(
                stringResource(R.string.at_least_characters_do_not_include_passc, ReportState.MIN_LENGTH),
                style = bType(BTypography.caption),
                color = if (s.description.isEmpty() || s.descriptionValid) c.textSecondary else c.danger,
            )
            Row(
                Modifier.fillMaxWidth().heightIn(min = 44.dp).pressable({ picker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) }),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
            ) {
                Ph(PhIcon.camera, PhWeight.Regular, 20.dp, c.accent)
                Text(stringResource(if (s.hasAttachment) R.string.screenshot_attached else R.string.attach_a_screenshot_optional), style = bType(BTypography.body), color = c.accent)
            }
            if (s.failed) Text(stringResource(R.string.we_could_not_send_your_report_check_your), style = bType(BTypography.callout), color = c.danger)
        }
    }
}
