package com.borderless.android.main

import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.home.HomeData
import com.borderless.android.home.HomeRepository
import com.borderless.android.home.HomeAction
import com.borderless.android.home.HomeScreen
import com.borderless.android.send.PreviewSendRepository
import com.borderless.android.send.SendFlow
import com.borderless.android.send.SendMvi
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope

private enum class Tab(val title: String, val icon: PhIcon) {
    Home("Home", PhIcon.house), Send("Send", PhIcon.paperPlaneTilt),
    Recipients("Recipients", PhIcon.addressBook), Settings("Settings", PhIcon.gear),
}

/** The signed-in shell: four tabs, filled glyph + accent for the selected one, hairline on top. */
@Composable
fun MainScreen(repository: HomeRepository) {
    var tab by rememberSaveable { mutableStateOf(Tab.Home) }
    val data: HomeData? by produceState<HomeData?>(null, repository) { value = repository.load() }
    val c = BTheme.colors
    // A fresh flow per visit: bumped when a send finishes or is abandoned from Home.
    var sendKey by rememberSaveable { mutableStateOf(0) }
    var preferredId by rememberSaveable { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val sendRepo = remember { PreviewSendRepository() }
    Column(Modifier.fillMaxSize().background(c.background)) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            Crossfade(tab, animationSpec = tween(160), label = "tab") { t ->
                when (t) {
                    Tab.Home -> data?.let { d ->
                        HomeScreen(d) { action ->
                            when (action) {
                                HomeAction.Send -> { preferredId = null; sendKey++; tab = Tab.Send }
                                is HomeAction.Recipient -> { preferredId = action.id; sendKey++; tab = Tab.Send }
                                else -> Unit
                            }
                        }
                    } ?: Box(Modifier.fillMaxSize())
                    Tab.Send -> {
                        val d = data
                        if (d == null) Box(Modifier.fillMaxSize()) else androidx.compose.runtime.key(sendKey) {
                            val mvi = remember {
                                SendMvi(
                                    sendRepo, scope,
                                    balanceMinor = d.balances.firstOrNull { it.code == "EUR" }?.money?.minorUnits ?: 0,
                                    sentBefore = d.transfers.map { it.recipientName }.toSet(),
                                )
                            }
                            // Tapped on Home: skip the list and lock the rate for them.
                            androidx.compose.runtime.LaunchedEffect(preferredId) {
                                preferredId?.let { id -> sendRepo.recipients().firstOrNull { it.id == id }?.let { mvi.send(com.borderless.android.send.SendAction.Prefer(it)) } }
                            }
                            SendFlow(mvi) { sendKey++; tab = Tab.Home }
                        }
                    }
                    Tab.Recipients -> Placeholder(PhIcon.addressBook, "Recipients", "Everyone you send home to, in one place.")
                    Tab.Settings -> Placeholder(PhIcon.gear, "Settings", "Security, language and your account.")
                }
            }
        }
        Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
        Row(Modifier.fillMaxWidth().background(c.background).navigationBarsPadding().height(64.dp)) {
            Tab.entries.forEach { t -> TabItem(t, t == tab, Modifier.weight(1f)) { tab = t } }
        }
    }
}

@Composable
private fun TabItem(tab: Tab, selected: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val c = BTheme.colors
    val tint = if (selected) c.accent else c.textSecondary
    Column(
        modifier.fillMaxSize().pressable(onClick, Role.Tab).semantics { this.selected = selected },
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        Ph(tab.icon, if (selected) PhWeight.Fill else PhWeight.Regular, 24.dp, tint)
        Text(tab.title, style = bType(BTypography.caption, FontWeight.SemiBold).copy(fontSize = androidx.compose.ui.unit.TextUnit(11f, androidx.compose.ui.unit.TextUnitType.Sp)), color = tint, modifier = Modifier.padding(top = 3.dp))
    }
}

/** Honest empty state for a tab whose screens are still to come. */
@Composable
private fun Placeholder(icon: PhIcon, title: String, body: String) {
    val c = BTheme.colors
    Column(
        Modifier.fillMaxSize().statusBarsPadding().padding(horizontal = BSpacing.xl),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        Box(Modifier.size(72.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) {
            Ph(icon, PhWeight.Regular, 32.dp, c.accent)
        }
        Text(title, style = bType(BTypography.largeTitle), color = c.textPrimary, modifier = Modifier.padding(top = BSpacing.md))
        Text(body, style = bType(BTypography.body), color = c.textSecondary, textAlign = TextAlign.Center, modifier = Modifier.padding(top = BSpacing.xs))
        Text("Coming soon", style = bType(BTypography.caption, FontWeight.SemiBold), color = c.textSecondary, modifier = Modifier.padding(top = BSpacing.md))
    }
}
