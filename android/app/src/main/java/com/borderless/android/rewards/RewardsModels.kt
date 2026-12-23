package com.borderless.android.rewards

import com.borderless.android.home.Money
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

enum class InviteState { Invited, SignedUp, FirstTransferDone }

data class Invite(val id: String, val displayName: String, val state: InviteState)

/** What a sender shares: their code, a link, and the words that go with it. The server writes all three. */
data class InviteInfo(val code: String, val link: String, val message: String)

data class RewardEntry(val id: String, val title: String, val amount: Money)

data class RewardsSummary(
    val balance: Money, val earned: List<RewardEntry>, val qualifiedInvites: Int, val invitesForNextReward: Int, val redeemSteps: List<String>,
)

data class RewardRules(val summary: String, val points: List<String>)

/** Invites and rewards. Nothing in the app grants or calculates a reward; the server does (iOS `GrowthClient`). */
interface GrowthRepository {
    suspend fun inviteInfo(): InviteInfo
    suspend fun invites(): List<Invite>
    suspend fun rewards(): RewardsSummary
    suspend fun rules(): RewardRules
}

/** The same placeholder data iOS ships with `StubGrowthClient`, until the growth service is wired. */
class PreviewGrowthRepository(private val latencyMs: Long = 300) : GrowthRepository {
    override suspend fun inviteInfo(): InviteInfo {
        delay(latencyMs)
        return InviteInfo("DEMO-4821", "https://borderless.example/invite/DEMO-4821", "Join me on Borderless to send money home. Use my code DEMO-4821.")
    }

    override suspend fun invites(): List<Invite> {
        delay(latencyMs)
        return listOf(Invite("i1", "Selam", InviteState.FirstTransferDone), Invite("i2", "Dawit", InviteState.SignedUp), Invite("i3", "Marta", InviteState.Invited))
    }

    override suspend fun rewards(): RewardsSummary {
        delay(latencyMs)
        return RewardsSummary(
            balance = Money.eur(500),
            earned = listOf(RewardEntry("r1", "Friend's first transfer (simulated)", Money.eur(500))),
            qualifiedInvites = 1, invitesForNextReward = 3,
            redeemSteps = listOf("Open Rewards and check your balance.", "Your balance is applied to your next transfer fee automatically."),
        )
    }

    override suspend fun rules(): RewardRules {
        delay(latencyMs)
        return RewardRules(
            "Simulated placeholder terms. The real terms come from the Borderless growth service.",
            listOf(
                "A reward is granted after your friend completes their first transfer.",
                "Signing up alone does not earn a reward.",
                "Rewards are granted by Borderless, not calculated in the app.",
                "You can see every reward you have earned in Rewards.",
            ),
        )
    }
}

/** Pure display logic: it only shapes what the server returned. */
object RewardsPresentation {
    /** 0..1 progress toward the next reward. */
    fun progress(s: RewardsSummary): Float =
        if (s.invitesForNextReward <= 0) 0f else (s.qualifiedInvites.toFloat() / s.invitesForNextReward).coerceIn(0f, 1f)

    fun remaining(s: RewardsSummary): Int = (s.invitesForNextReward - s.qualifiedInvites).coerceAtLeast(0)
}

enum class RewardsPhase { Loading, Loaded, Failed }

data class RewardsState(
    val phase: RewardsPhase = RewardsPhase.Loading,
    val info: InviteInfo? = null, val invites: List<Invite> = emptyList(), val summary: RewardsSummary? = null, val rules: RewardRules? = null,
)

class RewardsModel(private val repo: GrowthRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(RewardsState())
    val state: StateFlow<RewardsState> = mutable.asStateFlow()

    fun load() {
        mutable.value = mutable.value.copy(phase = RewardsPhase.Loading)
        scope.launch {
            mutable.value = try {
                coroutineScope {
                    val i = async { repo.inviteInfo() }; val l = async { repo.invites() }; val s = async { repo.rewards() }; val r = async { repo.rules() }
                    RewardsState(RewardsPhase.Loaded, i.await(), l.await(), s.await(), r.await())
                }
            } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Exception) { mutable.value.copy(phase = RewardsPhase.Failed) }
        }
    }
}
