package com.borderless.android.design

import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource

/** Text a model wants shown, resolved against the active language only when drawn (keeps models pure and testable). */
data class UiText(@StringRes val id: Int, val args: List<Any> = emptyList()) {
    constructor(@StringRes id: Int, vararg args: Any) : this(id, args.toList())
}

@Composable
fun UiText.resolve(): String = stringResource(id, *args.toTypedArray())
