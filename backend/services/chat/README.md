# chat

Chat Pay: conversations between family members that can also carry money.
Mobile-facing gRPC (`ChatService`, caller = the gateway's `x-user-id`); every call needs
thread membership, and a non-member gets NOT_FOUND (existence is not revealed).

## What it does

- Threads: direct (one per pair, created once) or group (up to 10). Messages get a dense,
  ordered `seq` per thread (allocated under the thread row lock). `ListMessages(after_seq)`
  is the reconnect catch-up. `MarkRead` only moves forward and never past the last message;
  other members' positions come back as read receipts.
- Messages are idempotent per (thread, sender, key); the same key for different content is refused.
- **Money request -> transfer in one tap.** `RequestMoney` posts a request; `RespondMoneyRequest`
  approve = reserve the decision (PENDING -> APPROVED, compare-and-set) **before** any money moves,
  then quote -> lock -> `CreateTransfer` as the approver with the key `chatreq:<id>`, then record the
  transfer and post a transfer card. A refusal (funds, limits, recipient) reopens the request; a crash
  or timeout leaves it approved-by-that-person, and only they can finish it, with the same key, so a
  transfer is never created twice and a concurrent decline cannot contradict a sent transfer.
  The approver supplies their saved `recipient_id` for the requester.
- Media: bill photos and voice notes up to 5 MiB, allow-listed types, signature checked, scanned, then
  stored insert-only and served only to thread members. A rejected file is never stored.

## Delivery

Messages are persisted first. Live delivery is a best-effort publish to the realtime-gateway (`REALTIME_ADDR`,
#40; event `chat.message`, the same JSON a client gets from `ListMessages`); a client that misses it catches up with `ListMessages`.

## Not done

- Scanner: only a stand-in (type allow-list, signature check, EICAR). Prod sets
  `CHAT_SCANNER_SIMULATION_ALLOWED=false`, so the service refuses to start there until a real
  scanner (ClamAV or a cloud service) is wired.
- Media bytes are in Postgres; the target is a write-once bucket (#97). Fine for the demo, not for volume.
- Push-on-message (needs a notifications kind), message edit/delete, and per-thread member changes.
- Money-request amounts are EUR only.

Tests: `go test ./internal/...` (`CHAT_TEST_DATABASE_URL` for the Postgres tests).
