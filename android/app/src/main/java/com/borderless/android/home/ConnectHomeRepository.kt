package com.borderless.android.home

import com.borderless.android.profile.KycRepository
import com.borderless.android.profile.ProfileStore
import com.borderless.android.send.ConnectSendClient
import com.borderless.android.settings.VerificationStatus

/**
 * Home from the real services: the name is what this person typed at sign-up (kept on the device, there is no profile
 * service), the verification status comes from KYC, and the transfers from the transfers service. Balances and the
 * recipient list are overlaid by the wallet and the recipients store, so they are left empty here.
 * A service that cannot be reached leaves its part of Home empty rather than blocking the screen.
 */
class ConnectHomeRepository(
    private val profile: ProfileStore,
    private val transfers: ConnectSendClient,
    private val kyc: KycRepository,
) : HomeRepository {
    override suspend fun load(): HomeData {
        val me = profile.details
        return HomeData(
            firstName = me?.firstName.orEmpty(), lastName = me?.lastName.orEmpty(),
            verification = runCatching { kyc.status() }.getOrNull() ?: VerificationStatus.NotStarted,
            totalEuro = Money.eur(0), balances = emptyList(), recipients = emptyList(),
            transfers = runCatching { transfers.history() }.getOrDefault(emptyList()),
        )
    }
}
