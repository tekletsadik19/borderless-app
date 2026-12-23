package com.borderless.android.identity

/** What went wrong with an identity call, in terms the sign-in screens can word (iOS `IdentityError`). */
enum class IdentityFailure { InvalidCode, WeakPin, WrongPin, TooManyAttempts, DeviceAlreadyRegistered, Network }

class IdentityException(val failure: IdentityFailure, cause: Throwable? = null) : Exception("Identity request failed: $failure", cause)
