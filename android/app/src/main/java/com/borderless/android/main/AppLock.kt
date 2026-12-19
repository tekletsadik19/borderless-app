package com.borderless.android.main

import com.borderless.android.R
import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.fragment.app.FragmentActivity
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.borderless.android.design.AppPrefs
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.BorderlessMark
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.bType
import com.borderless.android.security.BiometricGate

/** True while the app is locked: set whenever it leaves the foreground with biometric unlock turned on. */
@Composable
fun rememberAppLock(prefs: AppPrefs): MutableState<Boolean> {
    val locked = remember { mutableStateOf(false) }
    val owner = LocalLifecycleOwner.current
    DisposableEffect(owner, prefs) {
        val observer = LifecycleEventObserver { _, event -> if (event == Lifecycle.Event.ON_STOP && prefs.biometrics) locked.value = true }
        owner.lifecycle.addObserver(observer)
        onDispose { owner.lifecycle.removeObserver(observer) }
    }
    return locked
}

/** Covers everything until the owner proves it is them (iOS `LockedView`). */
@Composable
fun LockedScreen(locked: MutableState<Boolean>) {
    val c = BTheme.colors
    val activity = LocalContext.current as? FragmentActivity
    val unlock = stringResource(R.string.unlock_borderless)
    fun prompt() { activity?.let { a -> BiometricGate.authenticate(a, unlock) { ok -> if (ok) locked.value = false } } }
    LaunchedEffect(Unit) { prompt() }
    Column(
        Modifier.fillMaxSize().background(c.background).statusBarsPadding().navigationBarsPadding().padding(horizontal = BSpacing.lg),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        BorderlessMark(64.dp)
        Spacer(Modifier.height(BSpacing.md))
        Text(stringResource(R.string.borderless_is_locked), style = bType(BTypography.title), color = c.textPrimary)
        Text(stringResource(R.string.unlock_to_see_your_money), style = bType(BTypography.body), color = c.textSecondary, textAlign = TextAlign.Center, modifier = Modifier.padding(top = BSpacing.xxs, bottom = BSpacing.lg))
        PrimaryButton(stringResource(R.string.unlock), onClick = ::prompt)
    }
}
