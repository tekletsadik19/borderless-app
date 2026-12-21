package com.borderless.android.rewards

import com.borderless.android.home.Money
import com.borderless.android.net.bearer
import com.borderless.android.net.connectClient
import com.borderless.android.net.orThrow
import com.borderless.growth.v1.GrowthServiceClient
import com.borderless.growth.v1.ReferralStatus
import com.borderless.growth.v1.getReferralCodeRequest
import com.borderless.growth.v1.getReferralSummaryRequest

/**
 * The real `growth.v1.GrowthService`: the code, who joined with it, and what was earned. The server decides every reward.
 * It sends no invite link, no friend names and no terms text, so the link stays empty and the invite list shows
 * neutral entries; the rules are the product's plain wording, not a promise of an amount.
 */
class ConnectGrowthClient(host: String, private val token: suspend () -> String) : GrowthRepository {
    private val api = GrowthServiceClient(connectClient(host))

    override suspend fun inviteInfo(): InviteInfo {
        val r = api.getReferralCode(getReferralCodeRequest { }, bearer(token)).orThrow()
        return InviteInfo(r.code, "", "Join me on Borderless to send money home. Use my code ${r.code}.")
    }

    override suspend fun invites(): List<Invite> =
        api.getReferralSummary(getReferralSummaryRequest { }, bearer(token)).orThrow().referralsList.mapIndexed { i, r ->
            Invite(r.referralId, "Friend ${i + 1}", if (r.status == ReferralStatus.REFERRAL_STATUS_REWARDED) InviteState.FirstTransferDone else InviteState.SignedUp)
        }

    override suspend fun rewards(): RewardsSummary {
        val s = api.getReferralSummary(getReferralSummaryRequest { }, bearer(token)).orThrow()
        val code = api.getReferralCode(getReferralCodeRequest { }, bearer(token)).orThrow()
        val earned = s.referralsList.filter { it.status == ReferralStatus.REFERRAL_STATUS_REWARDED }
            .map { RewardEntry(it.referralId, "Friend's first transfer", Money(it.reward.minorUnits, it.reward.currencyCode.ifEmpty { "EUR" })) }
        return RewardsSummary(
            balance = Money(s.earned.minorUnits, s.earned.currencyCode.ifEmpty { "EUR" }), earned = earned,
            qualifiedInvites = earned.size, invitesForNextReward = 0,
            redeemSteps = listOf("Your reward is added to your balance by Borderless once your friend's first transfer is complete."),
        ).also { _ -> code }
    }

    override suspend fun rules(): RewardRules = RewardRules(
        "Rewards are granted by Borderless, not calculated in the app.",
        listOf(
            "A reward is granted after your friend completes their first transfer.",
            "Signing up alone does not earn a reward.",
            "You can see every reward you have earned in Rewards.",
        ),
    )
}
