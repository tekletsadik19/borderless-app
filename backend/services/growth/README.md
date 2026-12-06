# growth

Referrals and rewards. Mobile-facing gRPC (`GrowthService`, caller = the gateway's
`x-user-id`). Rate-alert subscriptions live in the **scheduler** service (it evaluates them).

## Referral programme

- `GetReferralCode`: only a KYC-verified sender gets a code (8 characters, no 0/O/1/I).
- `RedeemReferralCode`: the new user links to the code's owner. Once per user (unique
  referee), never one's own code, no circular pairs. Nothing is paid yet.
- Every 5 minutes `Process` pays referrals where the new user is KYC-verified **and** has a
  COMPLETED transfer of at least EUR 20. EUR 5.00 to each side through the ledger
  (rewards pool debit; wallet credits). Referrals expire after 60 days. A referrer is paid
  for at most 20 referrals, and must still be verified at payout.
- Paid once: the referee is unique, the ledger entries are keyed by the referral id, the
  status moves PENDING -> REWARDED once (compare-and-set), and `rewards (referral, party)` is
  insert-only. Tested with four concurrent replicas on Postgres as the restricted role.

## Not done / needs a decision

- **Device checks**: no device signal exists yet (same gap as monitoring), so shared-device
  rings are not detected. Controls today: KYC on both sides, a real transfer, caps, expiry.
- Reward amounts, the qualifying amount and the cap are placeholders for the growth owner.
- The rewards pool (`internal:rewards-pool`) runs negative by design; finance needs to fund or
  report it. Rewards show in the balance but not in the wallet's entry history.
- Rewards are not yet sent as a push (use notifications once a kind is added).
- Not yet included in compliance limits/AML (a reward is not a deposit of the user's own funds).

Tests: `go test ./internal/...` (`GROWTH_TEST_DATABASE_URL` for the Postgres tests).
