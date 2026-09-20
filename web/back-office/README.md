# web/back-office

**Status: not yet implemented.** The simulator ops control panel already exists as an embedded page in `backend/services/partner-adapters` (see its README); it moves here when this app is built.

Internal web app for ops/compliance: the compliance review queue, the
simulator's ops control panel (force named partner-failure scenarios —
see `backend/services/simulator` and `backend/services/partner-adapters`
READMEs), and reconciliation mismatch review. Not customer-facing.

Talks to backend services via the same Connect/gRPC contracts in
`proto/` as the mobile apps.
