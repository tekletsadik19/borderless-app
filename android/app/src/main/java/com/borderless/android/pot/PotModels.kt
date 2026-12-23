package com.borderless.android.pot

import com.borderless.android.home.Money
import com.borderless.android.wallet.WalletRepository
import java.time.LocalDateTime
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** What a member of a family pot may do (iOS `PotRole`). */
enum class PotRole {
    Owner, Withdrawer, Contributor;
    val canWithdraw get() = this != Contributor
    val canManageMembers get() = this == Owner
}

data class PotMember(val id: String, val name: String, val role: PotRole)
enum class PotEntryKind { Contribution, Payout }
data class PotEntry(val id: String, val kind: PotEntryKind, val memberName: String, val money: Money, val date: LocalDateTime)
data class FamilyPot(val id: String, val name: String, val beneficiaryName: String, val balance: Money, val members: List<PotMember>, val entries: List<PotEntry>, val inviteLink: String)

enum class PotError { NotAllowed, InsufficientFunds, NotFound }
class PotException(val error: PotError) : Exception()

interface FamilyPotRepository {
    suspend fun pot(): FamilyPot?
    suspend fun create(name: String, beneficiary: String, key: String): FamilyPot
    suspend fun invite(name: String, role: PotRole): FamilyPot
    suspend fun setRole(memberId: String, role: PotRole): FamilyPot
    /** Idempotent per [key]. The caller takes the money out of the member's own balance first. */
    suspend fun contribute(money: Money, memberId: String, key: String): FamilyPot
    /** Sends from the pot to the beneficiary. Only members who may withdraw. */
    suspend fun payOut(money: Money, memberId: String, key: String): FamilyPot
}

/** Simulated pot service (iOS `StubFamilyPotClient`). */
class PreviewFamilyPotRepository(seed: FamilyPot? = demoPot()) : FamilyPotRepository {
    companion object {
        const val ME = "me"
        fun demoPot(now: LocalDateTime = LocalDateTime.now()) = FamilyPot(
            "pot-1", "Mom's care", "Mom", Money.eur(35_000),
            listOf(PotMember(ME, "You", PotRole.Owner), PotMember("sara", "Sara", PotRole.Contributor), PotMember("dawit", "Dawit", PotRole.Withdrawer)),
            listOf(
                PotEntry("e3", PotEntryKind.Payout, "Dawit", Money.eur(15_000), now.minusDays(5)),
                PotEntry("e2", PotEntryKind.Contribution, "Sara", Money.eur(20_000), now.minusDays(9)),
                PotEntry("e1", PotEntryKind.Contribution, "You", Money.eur(30_000), now.minusDays(12)),
            ),
            "https://borderless.app/pot/mom-care",
        )
    }

    private var current = seed
    private val applied = mutableSetOf<String>()

    override suspend fun pot() = current

    override suspend fun create(name: String, beneficiary: String, key: String): FamilyPot {
        current?.let { return it }
        return FamilyPot("pot-${key.take(6)}", name, beneficiary, Money.eur(0), listOf(PotMember(ME, "You", PotRole.Owner)), emptyList(), "https://borderless.app/pot/${key.take(8).lowercase()}").also { current = it }
    }

    private fun member(id: String): Pair<FamilyPot, PotMember> {
        val pot = current ?: throw PotException(PotError.NotFound)
        return pot to (pot.members.firstOrNull { it.id == id } ?: throw PotException(PotError.NotAllowed))
    }

    override suspend fun invite(name: String, role: PotRole): FamilyPot {
        val (pot, me) = member(ME)
        if (!me.role.canManageMembers) throw PotException(PotError.NotAllowed)
        return pot.copy(members = pot.members + PotMember("m${pot.members.size + 1}", name, if (role == PotRole.Owner) PotRole.Contributor else role)).also { current = it }
    }

    override suspend fun setRole(memberId: String, role: PotRole): FamilyPot {
        val (pot, me) = member(ME)
        val target = pot.members.firstOrNull { it.id == memberId }
        if (!me.role.canManageMembers || role == PotRole.Owner || target == null || target.role == PotRole.Owner) throw PotException(PotError.NotAllowed)
        return pot.copy(members = pot.members.map { if (it.id == memberId) it.copy(role = role) else it }).also { current = it }
    }

    override suspend fun contribute(money: Money, memberId: String, key: String): FamilyPot {
        val (pot, who) = member(memberId)
        if (!applied.add(key)) return pot
        return pot.copy(
            balance = Money.eur(pot.balance.minorUnits + money.minorUnits),
            entries = listOf(PotEntry(key, PotEntryKind.Contribution, who.name, money, LocalDateTime.now())) + pot.entries,
        ).also { current = it }
    }

    override suspend fun payOut(money: Money, memberId: String, key: String): FamilyPot {
        val (pot, who) = member(memberId)
        if (!who.role.canWithdraw) throw PotException(PotError.NotAllowed)
        if (!applied.add(key)) return pot
        if (money.minorUnits > pot.balance.minorUnits) { applied.remove(key); throw PotException(PotError.InsufficientFunds) }
        return pot.copy(
            balance = Money.eur(pot.balance.minorUnits - money.minorUnits),
            entries = listOf(PotEntry(key, PotEntryKind.Payout, who.name, money, LocalDateTime.now())) + pot.entries,
        ).also { current = it }
    }
}

enum class PotMessage { CouldNotTake, PotRefused, PotTooSmall, NoPermission }

data class PotState(val pot: FamilyPot? = null, val loading: Boolean = true, val message: PotMessage? = null) {
    val myRole get() = pot?.members?.firstOrNull { it.id == PreviewFamilyPotRepository.ME }?.role
    val canWithdraw get() = myRole?.canWithdraw ?: false
    val isOwner get() = myRole?.canManageMembers ?: false
}

class PotModel(private val repo: FamilyPotRepository, private val wallet: WalletRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(PotState())
    val state: StateFlow<PotState> = mutable.asStateFlow()
    private fun set(pot: FamilyPot?) = mutable.update { it.copy(pot = pot ?: it.pot) }

    fun load() { scope.launch { val p = try { repo.pot() } catch (e: CancellationException) { throw e } catch (_: Exception) { null }; mutable.update { it.copy(pot = p, loading = false) } } }
    fun create(name: String, beneficiary: String) { scope.launch { runCatching { repo.create(name.trim(), beneficiary.trim(), UUID.randomUUID().toString()) }.onSuccess(::set) } }
    fun invite(name: String, role: PotRole) { scope.launch { runCatching { repo.invite(name.trim(), role) }.onSuccess(::set) } }
    fun setRole(m: PotMember, role: PotRole) { scope.launch { runCatching { repo.setRole(m.id, role) }.onSuccess(::set) } }

    /** The money leaves the member's own balance first; if the pot then refuses, it goes back. */
    suspend fun contribute(euros: Long): Boolean {
        val money = Money.eur(euros * 100)
        val key = UUID.randomUUID().toString()
        try { wallet.debit(money, "pot-$key") } catch (e: CancellationException) { throw e } catch (_: Exception) { mutable.update { it.copy(message = PotMessage.CouldNotTake) }; return false }
        return try {
            val pot = repo.contribute(money, PreviewFamilyPotRepository.ME, key)
            mutable.update { it.copy(pot = pot, message = null) }; true
        } catch (e: CancellationException) { throw e } catch (_: Exception) {
            runCatching { wallet.refund(money, "pot-$key-back") }
            mutable.update { it.copy(message = PotMessage.PotRefused) }; false
        }
    }

    suspend fun payOut(euros: Long): Boolean = try {
        val pot = repo.payOut(Money.eur(euros * 100), PreviewFamilyPotRepository.ME, UUID.randomUUID().toString())
        mutable.update { it.copy(pot = pot, message = null) }; true
    } catch (e: CancellationException) { throw e } catch (e: PotException) {
        mutable.update { it.copy(message = if (e.error == PotError.InsufficientFunds) PotMessage.PotTooSmall else PotMessage.NoPermission) }; false
    } catch (_: Exception) { mutable.update { it.copy(message = PotMessage.NoPermission) }; false }
}
