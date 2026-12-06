# Runbook: Quote availability (`quote-availability`)

Alerts: `QuoteAvailabilityPage1H`, `QuoteAvailabilityPage6H`, `QuoteAvailabilityTicket3D`.
Meaning: quotes-fx is returning server errors, so senders cannot see a rate or lock one.

1. Logs and traces of `quotes-fx` for the failing method.
2. The FX source: is the rate provider (simulated or live) answering? A stale
   rate must fail the quote, not serve an old one.
3. Database and the identity-auth introspection call (the mobile front checks
   tokens): an identity-auth outage shows up here as Unavailable.
4. Roll back a recent deploy as in the Money API runbook.
