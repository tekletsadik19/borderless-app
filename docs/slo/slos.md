# Service level objectives for the money path

Owner: platform on-call. Measured over a rolling 30 days. The alert rules are
`backend/infra/k8s/components/monitoring/slo-rules.yaml` (Google Managed
Prometheus `Rules`, applied in staging and prod); this page is the source of
the figures, and the two are changed together.

## Objectives

| SLO | SLI (good / total) | Objective | Error budget (30 days) |
|---|---|---|---|
| `transfer-api` Money API availability | gRPC calls to transfers, wallet and quotes-fx that do not end in a server-fault status (Unknown, DeadlineExceeded, Unimplemented, Internal, Unavailable, DataLoss) / all calls | 99.9% | 43 minutes of full failure |
| `quote-availability` Quote availability | the same, quotes-fx only | 99.9% | 43 minutes |
| `payout-success` Payout success | payouts the partner accepted (`borderless_payout_duration_seconds_count{outcome="ok"}`) / all payout attempts, all rails | 99% | 1 payout in 100 |
| `payout-latency` Payout latency | payouts answered within 10 seconds / all payout attempts | 95% | 1 in 20 may be slower |

Client faults (invalid argument, not found, unauthenticated, failed
precondition, a refused transfer) are not counted against availability: the
service did what it should. A payout the partner declines does count, because
from the sender's point of view the money did not arrive.

The payout metrics are recorded by the transfers saga, per rail (the payout
partner, for example `telebirr`) and outcome (`ok`, `refused`, `error`).
Labels never carry IDs or personal data. The rail label lets a single
degrading rail be seen, but the alerts are on the total so that one quiet rail
cannot hide in an average and one noisy rail cannot page for a handful of
transfers; add a per-rail alert for a rail once it has the volume.

## Alerts: multi-window burn rate

An alert fires when the budget is burning faster than a rate, in a long window
and in a short one at the same time (the short one makes it stop quickly once
fixed, and keeps it from firing on an old spike):

| Severity | Burn rate | Windows | Meaning | Goes to |
|---|---|---|---|---|
| `page` | 14.4x | 1 h and 5 m | the whole budget gone in about 2 days | on-call, immediately |
| `page` | 6x | 6 h and 30 m | gone in about 5 days | on-call, immediately |
| `ticket` | 1x | 3 d and 6 h | gone exactly at the end of the window | the team's queue, working hours |

Each alert carries `severity`, `slo` and a `runbook_url` (the runbooks are in
`docs/runbooks/`). With no traffic the ratio is undefined and nothing fires.

### Routing (needs people)

Route by the `severity` label: `page` to the on-call rotation, `ticket` to the
team's queue. This needs an Alertmanager receiver for the on-call tool
(PagerDuty, Opsgenie or similar), which needs an account and a key that only
a person can create; store the key in Secret Manager like the other secrets.

## Not measured yet

| SLI from the issue | Why not | When |
|---|---|---|
| Stuck transfers (longer than a state should last) | needs the list of running workflows and each state's expected duration | with #66 |
| Outbox lag | there is no outbox yet (the event backbone is parked) | with #48 |
| Gateway error rate | comes from Cloud Load Balancing (`loadbalancing.googleapis.com/https/request_count` by response class), not Prometheus: a Cloud Monitoring alert policy in Terraform | once the gateway has a domain and traffic |
| Transfer completion time by rail | the saga records payout latency; end-to-end time needs the transfer's start time carried to the final step, which changes the workflow's shape and needs a replay-safe version | with the next workflow change |

## Check before trusting it

- **Metric names.** The expressions use the OpenTelemetry gRPC instrument
  `rpc_server_duration_milliseconds` with `rpc_grpc_status_code`, and the
  saga's `borderless_payout_duration_seconds`. Names depend on the SDK's
  semantic-convention setting and on how the collector converts to Prometheus.
  On the first real scrape, list the metric names and fix the rules if they
  differ. No deployment sets `OTEL_EXPORTER_OTLP_ENDPOINT` yet, so nothing is
  exported until the collector (or Google's managed OTLP endpoint) is set up.
- **Alerts firing on injected failures** (the issue's "done" test) needs a
  cluster: stop the simulator's payout partner or set it to fail, send
  transfers, and watch `PayoutSuccess*` fire. Not done: there is no running
  staging cluster in this change.
