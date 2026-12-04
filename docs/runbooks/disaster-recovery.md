# Runbook: backups, restore and disaster recovery

The ledger is the system of record; losing it, or silently restoring
the wrong version of it, is existential. This runbook defines what we
promise (RPO/RTO), what protects the data, the exact restore procedure
per service, and the quarterly drill that proves it works. Issue #80;
the infrastructure is `backend/infra/terraform/envs/prod` (#77).

> **Status:** written against infrastructure that is defined in
> Terraform but **not yet applied**. Every command below is the
> intended procedure; the first drill (the "done when" of #80) is what
> validates it. Fix this document wherever the drill shows it is wrong.

Under DORA (Regulation (EU) 2022/2554) this is part of our ICT business
continuity and response and recovery plans (Art. 11-12): it has to be
tested at least yearly — we do it quarterly — and each test documented
(the report template is at the end).

## Targets

| Scenario | Service | RPO (data we may lose) | RTO (time to serve again) |
|---|---|---|---|
| Zone failure | all | 0 (synchronous HA standby) | minutes, automatic |
| Bad deploy, bad migration, mistaken write, corruption | ledger | **≤ 5 min** (PITR to just before the event) | **≤ 4 h** |
| | other services | ≤ 5 min | ≤ 4 h |
| Loss of europe-west3 (Frankfurt) | ledger | ≤ 5 min (cross-region replica in europe-west1) | ≤ 4 h for the database; see "Region loss" for the rest |
| | other services | ≤ 24 h (EU multi-region backups, daily exports) | best effort, target 8 h |
| Loss of the Google Cloud project or keys | all | ≤ 24 h (exports in europe-west1, under the DR key) | days |

RTO is time to accept traffic again with **verified** data: the ledger
verification below is inside the 4 hours, not after them.

## What protects the data

Defined in `backend/infra/terraform/envs/prod` (`databases.tf`,
`dr.tf`, `storage.tf`) and `modules/service-postgres`:

| Layer | Where | Covers | RPO |
|---|---|---|---|
| 1. HA standby (`availability_type = REGIONAL`) | second zone, europe-west3 | zone or VM failure; Cloud SQL fails over by itself | 0 |
| 2. Point-in-time recovery, 7 days of WAL | europe-west3 | anything that wrote bad data: restore to any second | seconds |
| 3. Cross-region read replica (`*-dr`, ledger by default) | europe-west1 | loss of the primary region | seconds behind |
| 4. Automated backups, daily 02:00 UTC, 30 kept | EU multi-region (`eu`) | loss of the instance or region | 24 h |
| 5. Daily logical exports, 03:30 UTC, 35-day write-once retention, kept 400 days | bucket `<project>-db-exports`, europe-west1, DR key | loss of Cloud SQL backups, of the primary key ring, or of the instance's history | 24 h |
| Write-once buckets (KYC, statements, audit) | EU multi-region, retention policy | deletion and overwrite of documents | n/a: objects are immutable |
| Secrets | Secret Manager, replicated to europe-west3 and europe-west1 | region loss | n/a |

All data stays in the EU at every layer (organisation policy
`gcp.resourceLocations = in:eu-locations`, plus each module's own
validation).

**Encryption keys are part of the backup.** Every layer is encrypted
with our Cloud KMS keys (CMEK). A disabled or destroyed key makes the
data — and its backups — unreadable. Layers 1-4 use `prod-primary`
(europe-west3) or `prod-dr` (europe-west1); layer 5 uses `prod-dr`
only. Never disable or destroy a key version during an incident.

## Roles

- **Incident commander (IC):** declares the disaster, chooses the
  restore point, approves the cut-over. One person.
- **Operator:** runs the commands. Not the IC.
- **Verifier:** runs the ledger verification independently and signs
  it off. Not the operator (four eyes on money).
- **Compliance:** decides whether this is a major ICT-related incident
  and owns the regulatory notification (DORA Art. 19 timelines start at
  classification).

## Before any restore

1. **Stop the bleeding.** Freeze money movement:
   - pause payouts: scale `transfers` to 0 through a reviewed PR to
     `backend/infra/k8s/overlays/prod` (or, if Argo CD itself is the
     problem, `argocd app set borderless-prod --sync-policy none` and
     then `kubectl scale`);
   - leave `ledger` running only if its data is believed good;
     otherwise scale it to 0 too.
2. **Pick the restore point.** For bad data: the last moment before
   the first bad write, from the logs or the Cloud SQL audit log
   (pgAudit logs DDL and role changes). Write it down in UTC, e.g.
   `2026-12-03T09:41:00Z`.
3. **Check key access:**
   ```sh
   gcloud kms keys versions list --key=cloudsql --keyring=prod-primary \
     --location=europe-west3 --project=$PROJECT --filter='state=ENABLED'
   ```
4. Set up variables used below:
   ```sh
   PROJECT=<prod project id>
   SVC=ledger                      # the service being restored
   SRC=prod-$SVC                   # current instance
   NEW=prod-$SVC-r$(date -u +%Y%m%d%H%M)   # restored instance
   POINT=2026-12-03T09:41:00Z
   ```

## Procedure A: restore one service to a point in time (PITR clone)

For a bad migration, a bad deploy, an operator mistake, or corruption.
The original instance is never modified: it stays as evidence and as a
way back.

1. **Clone to the point in time.** Same region, network, CMEK key and
   settings as the source:
   ```sh
   gcloud sql instances clone $SRC $NEW --point-in-time=$POINT --project=$PROJECT
   gcloud sql instances describe $NEW --project=$PROJECT \
     --format='value(state,ipAddresses[0].ipAddress,settings.availabilityType)'
   ```
   Expect `RUNNABLE`, a private IP, `REGIONAL`. A clone of a large
   instance takes minutes to an hour; that is most of the RTO.

2. **Verify** — before any traffic. Run a throwaway psql pod in its own
   namespace (the `borderless` namespace only admits hardened pods):
   ```sh
   kubectl create namespace dr-verify
   kubectl -n dr-verify run psql --rm -it --restart=Never --image=postgres:16-alpine -- sh
   # inside: the owner DSN from Secret Manager, with the host replaced by $NEW's IP
   # (gcloud secrets versions access latest --secret=prod-$SVC-db-owner-url)
   psql "postgres://<owner>:<password>@<NEW IP>:5432/<db>?sslmode=require"
   ```
   - schema version: `SELECT version, dirty FROM schema_migrations;` —
     not dirty, and the version you expect at `$POINT`;
   - latest data: the newest `created_at` in the service's main tables
     is just before `$POINT`;
   - **for the ledger, the full verification below.**
   The verifier signs off, in the incident channel, before step 3.

3. **Cut over** — point the service at the clone. Logins and passwords
   came with the clone, so only the host in two secrets changes:
   ```sh
   for s in db-url db-owner-url; do
     gcloud secrets versions access latest --secret=prod-$SVC-$s --project=$PROJECT \
       | sed "s/@[0-9.]*:5432/@<NEW IP>:5432/" \
       | gcloud secrets versions add prod-$SVC-$s --data-file=- --project=$PROJECT
   done
   # make the External Secrets Operator fetch them now instead of within the hour
   for es in $SVC-db $SVC-db-owner; do
     kubectl -n borderless annotate externalsecret $es force-sync=$(date +%s) --overwrite
   done
   kubectl -n borderless get secret $SVC-db -o jsonpath='{.data.url}' | base64 -d | grep -c '<NEW IP>'
   ```
   Then sync and restart through Argo CD, so git stays the only writer:
   ```sh
   argocd app sync borderless-prod          # runs the migration Job against the clone (idempotent)
   kubectl -n borderless delete pod -l app=$SVC   # pods re-read the Secret; the Deployment is unchanged
   ```
   Undo the freeze from "Before any restore" with the reverting PR.

4. **Reconcile what happened after `$POINT`** (see "Temporal and
   in-flight transfers" below) before reopening payouts.

5. **Make it permanent** (within days, not during the incident).
   Terraform still describes `$SRC`. Adopt `$NEW`:
   ```sh
   cd backend/infra/terraform/envs/prod
   # prod.tfvars: db_instance_name_overrides = { ledger = "<NEW>" }
   M='module.postgres["'$SVC'"]'
   DB=$(echo $SVC | tr - _)
   terraform state rm "$M.google_sql_database_instance.this" "$M.google_sql_database.this" "$M.google_sql_user.owner"
   terraform import -var-file=prod.tfvars "$M.google_sql_database_instance.this" "projects/$PROJECT/instances/$NEW"
   terraform import -var-file=prod.tfvars "$M.google_sql_database.this" "projects/$PROJECT/instances/$NEW/databases/$DB"
   terraform import -var-file=prod.tfvars "$M.google_sql_user.owner" "$PROJECT/$NEW/${DB}_owner"
   terraform plan -var-file=prod.tfvars   # expect: secret versions updated to the new IP, a new DR replica; nothing destroyed
   ```
   The DR replica followed the old primary; the plan creates a new one
   for `$NEW` (`<NEW>-dr`). Delete `$SRC` and its old replica by hand
   (`gcloud sql instances patch --no-deletion-protection`, then
   `delete`) only after the incident review, and after taking a final
   export of `$SRC` for the evidence file.

## Procedure B: zone failure

Nothing to do: Cloud SQL fails over to the standby, GKE reschedules
pods in the other zones. Confirm with
`gcloud sql operations list --instance=prod-$SVC --project=$PROJECT`
(a `FAILOVER` operation) and the ledger invariant checks staying clean.

## Procedure C: loss of europe-west3

1. **Ledger first.** Promote its replica in europe-west1 (irreversible:
   it stops replicating and becomes a primary):
   ```sh
   gcloud sql instances promote-replica prod-ledger-dr --project=$PROJECT
   ```
   Then verify it (Procedure A step 2, against `prod-ledger-dr`).
2. **Other services:** restore the newest automated backup (stored in
   the EU multi-region) into a new instance in europe-west1, using the
   DR key:
   ```sh
   gcloud sql backups list --instance=prod-$SVC --project=$PROJECT
   gcloud sql instances create prod-$SVC-dr --region=europe-west1 \
     --database-version=POSTGRES_16 --tier=db-custom-2-7680 --edition=enterprise \
     --network=projects/$PROJECT/global/networks/prod --no-assign-ip \
     --disk-encryption-key=projects/$PROJECT/locations/europe-west1/keyRings/prod-dr/cryptoKeys/cloudsql \
     --project=$PROJECT
   gcloud sql backups restore <BACKUP_ID> --restore-instance=prod-$SVC-dr \
     --backup-instance=prod-$SVC --project=$PROJECT
   ```
   If backups are unavailable, import the newest daily export instead:
   `gcloud sql import sql prod-$SVC-dr gs://$PROJECT-db-exports/prod-$SVC/<stamp>.sql.gz --database=<db> --project=$PROJECT`
   (the exports are plain SQL: they restore into any Postgres 16 in the EU).
3. **Compute.** There is no standby cluster in europe-west1: GKE,
   NAT and the Argo CD install must be created there. This is the gap
   in the region-loss RTO; until a DR cluster is codified (follow-up),
   apply `envs/prod`'s network and GKE modules in a separate state with
   `region = "europe-west1"`, install Argo CD, apply
   `backend/infra/argocd/prod.yaml`, and set `clusterLocation` in
   `overlays/prod/environment.yaml` to `europe-west1`.
4. Cut over secrets as in Procedure A step 3, for every service.
5. Temporal Cloud: see below.

## Temporal and in-flight transfers

Temporal Cloud holds every transfer saga's state; our databases hold
the money. A database restore moves the ledger back in time; Temporal
does not move with it.

- **Namespace resilience.** The prod namespace runs in GCP
  europe-west3, next to the services. Enable Temporal Cloud's
  multi-region replication to a second **EU** region for the prod
  namespace (it fails over the namespace endpoint; workers reconnect to
  the same address). Temporal publishes the RPO/RTO of a replicated
  namespace; check the current figures against our contract and record
  them here when enabled. Without replication, a Temporal regional
  outage pauses transfers but loses nothing we cannot replay: workflow
  history is durable in Temporal, money is in our ledger.
- **Namespace deletion or corruption** is not recoverable by us. Keep
  namespace deletion protection on, restrict namespace admin to two
  people, and rotate the mTLS client certificate
  (`prod-transfers-temporal-client-cert`) through Secret Manager.
- **After a ledger restore to `$POINT`:**
  - Workflows still running retry their activities; every ledger
    posting carries its idempotency key (`UNIQUE(idempotency_key,
    account_id)`), so postings lost by the restore are re-posted
    exactly once, and postings that survived are not duplicated.
  - Workflows that **completed** after `$POINT` will not run again, so
    their postings are simply missing. List them:
    ```sh
    temporal workflow list --namespace <prod namespace> \
      --query "CloseTime > '$POINT' AND ExecutionStatus = 'Completed'"
    ```
    For each, check its transaction exists in `ledger_entries`
    (`idempotency_key`); re-post the missing ones through the ledger's
    gRPC API with the original idempotency keys, never with SQL.
  - Then run reconciliation for the window from `$POINT` to now: the
    ledger against partner statements must agree before payouts reopen.

## Ledger verification after any restore

Run by the verifier, against the restored instance, before cut-over.
Every query must return **zero rows**.

```sql
-- 1. Every transaction balances, per currency.
SELECT transaction_id, currency
FROM ledger_entries
GROUP BY transaction_id, currency
HAVING SUM(CASE WHEN direction = 'debit' THEN amount_minor_units ELSE -amount_minor_units END) <> 0;

-- 2. Debits equal credits per currency, overall.
SELECT currency
FROM ledger_entries
GROUP BY currency
HAVING SUM(CASE WHEN direction = 'debit' THEN amount_minor_units ELSE -amount_minor_units END) <> 0;

-- 3. Every written trial balance still matches the entries it summarised:
--    a day's books never change, so any row here means history was lost
--    or altered (or the restore point is before that day was written).
WITH days AS (SELECT DISTINCT as_of FROM trial_balances),
recomputed AS (
  SELECT d.as_of, e.currency, a.owner_type, a.account_type,
         COALESCE(SUM(e.amount_minor_units) FILTER (WHERE e.direction = 'debit'), 0)  AS debits,
         COALESCE(SUM(e.amount_minor_units) FILTER (WHERE e.direction = 'credit'), 0) AS credits,
         count(*) AS entries
  FROM days d
  JOIN ledger_entries e ON e.created_at < (d.as_of + 1)::timestamp AT TIME ZONE 'UTC'
  JOIN accounts a ON a.id = e.account_id
  GROUP BY d.as_of, e.currency, a.owner_type, a.account_type
)
SELECT *
FROM trial_balances t
FULL JOIN recomputed r USING (as_of, currency, owner_type, account_type)
WHERE t.debits_minor_units  IS DISTINCT FROM r.debits
   OR t.credits_minor_units IS DISTINCT FROM r.credits
   OR t.entry_count         IS DISTINCT FROM r.entries;

-- 4. The balance and append-only guards survived (migrations 0001, 0004, 0005).
SELECT name AS missing_trigger
FROM unnest(ARRAY['ledger_entries_balanced', 'ledger_entries_no_update_delete',
                  'ledger_entries_no_truncate', 'trial_balances_no_update_delete',
                  'trial_balances_no_truncate']) AS name
WHERE NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = name);
```

Then, with the ledger running against the restored database, wait for
its own invariant checks (`backend/services/ledger/README.md`,
"Invariant checks"; every `LEDGER_CHECKS_INTERVAL`, 15 min by default):

- the log shows `ledger checks passed` after the restore;
- no `ledger invariant violated` line, and the **Ledger invariant
  violated** alert (`envs/prod/monitoring.tf`) stays quiet;
- `stale_hold` findings are expected for transfers in flight at
  `$POINT`; each must be explained by the Temporal step above before
  payouts reopen.

Finally, the trial balance for the last complete day before `$POINT`
must equal the copy in the newest daily export taken after that day
(restore the export into a scratch instance and compare the
`trial_balances` rows).

## Quarterly drill

Every quarter, against production backups, restored into an isolated
instance — never cutting production over. The drill is how #80's
"done when" is met and how this runbook stays true.

- [ ] Book 2 hours; name IC, operator, verifier (rotate people each quarter)
- [ ] Choose a restore point in the last 7 days, without telling the operator in advance
- [ ] Procedure A steps 1-2 for **ledger** and one other service (rotate which); time each step
- [ ] Ledger verification: all four queries return zero rows; the restored ledger (run as a scratch deployment in `dr-verify`) logs `ledger checks passed`
- [ ] Restore the newest **daily export** of the ledger into a scratch Postgres; compare its `trial_balances` with production's for the same days
- [ ] Check the DR replica's lag: `gcloud sql instances describe prod-ledger-dr` and the `cloudsql.googleapis.com/database/replication/replica_lag` metric (< 60 s)
- [ ] Check the export workflow ran every day since the last drill (Workflows executions; no **Daily database export failed** alert)
- [ ] Check the write-once buckets still have their retention policies (`gcloud storage buckets describe`), and that a test delete of a fresh object is refused
- [ ] Check key access for all three key rings; no key version disabled unexpectedly
- [ ] Once a year: Procedure C on paper (tabletop), including the Temporal steps
- [ ] Once a year: JWT signing key rotation drill (`docs/runbooks/jwt-signing-key-rotation.md`)
- [ ] Delete the drill instances (`gcloud sql instances delete`, deletion protection off first) and the `dr-verify` namespace
- [ ] Write the report below; file it with the compliance evidence; open issues for every gap

## Drill report template

```markdown
# DR drill report — <YYYY-Qn>

- Date (UTC):
- IC / operator / verifier:
- Scenario: <e.g. PITR restore of ledger + wallet to 2026-12-03T09:41:00Z>
- Runbook version (git SHA):

## Timeline (UTC)
| Step | Started | Finished | Duration | Notes |
|---|---|---|---|---|
| Clone requested | | | | |
| Clone RUNNABLE | | | | |
| Verification signed off | | | | |
| (Would-be) cut-over complete | | | | |

## Results against targets
| Target | Goal | Achieved | Met? |
|---|---|---|---|
| RPO, ledger | ≤ 5 min | | |
| RTO, ledger | ≤ 4 h | | |
| Ledger verification queries | 0 rows each | | |
| Invariant checks after restore | passed | | |
| Export restore + trial balance match | match | | |
| DR replica lag | < 60 s | | |
| Daily exports since last drill | none missed | | |

## What went wrong / what was unclear

## Actions (each with an owner and an issue link)

## Sign-off
- Verifier:
- IC:
- Compliance (reviewed):
```
