# scheduler

Things that happen later: recurring transfers and rate alerts. Mobile-facing
gRPC (`SchedulerService`, caller = the gateway's `x-user-id`).

## Recurring transfers

- A plan is: saved recipient, EUR amount, weekly / biweekly / monthly, first run.
  Monthly plans keep their anchor day and clamp to short months (31st: Feb 28, Mar 31).
- Every 30 s each replica claims due plans (`FOR UPDATE SKIP LOCKED` + a 5-minute lease).
  An occurrence runs quote -> lock -> `CreateTransfer` as the plan's owner, with the
  idempotency key `plan:<id>:<scheduled time>`. The `occurrences` primary key
  (plan, period) and the transfers idempotency key mean **one transfer per period**
  across replicas and restarts (tested concurrently against Postgres).
- A refusal that will not change (not enough money, recipient removed, limit) skips
  that period and pushes `RECURRING_SKIPPED`. Three skips in a row pause the plan.
- A transient failure retries with backoff (1, 2, 4, 8 min) and gives up after 5 tries.
- An occurrence more than 24 h late is skipped, never sent late; after downtime a plan
  runs at most one missed period and resumes on schedule. Resuming a paused plan does not back-fill.
- Compliance limits and screening still decide each transfer at run time.

## Rate alerts

Each minute the EUR->ETB rate is read from quotes-fx; alerts whose target is
reached push `RATE_ALERT` (idempotent per alert) and are then marked fired.

## Not done

- Not Temporal Schedules: a Postgres claim loop was enough for the guarantee and needs no
  extra infrastructure. Revisit if plans reach the millions.
- Daily savings yield accrual: savings computes yield itself; not moved here.
- Quotes are per-user at run time; no per-plan rate guarantee.
- The recipient's name in the skip push is the recipient id until a lookup is added.

Tests: `go test ./internal/...` (`SCHEDULER_TEST_DATABASE_URL` for the Postgres tests).
