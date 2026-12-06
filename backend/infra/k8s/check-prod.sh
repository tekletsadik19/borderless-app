#!/usr/bin/env bash
# Renders the prod overlay and refuses anything mutable, local-only or
# unfinished. The same rules as check-staging.sh, stricter:
#
#   - every image is digest-pinned, no exceptions (staging's STRICT=1,
#     always on);
#   - no demo or development switch, no dev literal, no dev endpoint;
#   - no REPLACE_ME placeholder from overlays/prod/environment.yaml;
#   - every pod runs as its own service account, with the hardened
#     security context.
#
#   check-prod.sh                      what promotion (#84) and anyone about
#                                      to sync prod runs: all rules
#   PROD_UNPROMOTED_OK=1 check-prod.sh what pull-request CI runs while prod
#                                      has never been promoted: tolerates
#                                      only the bare `borderless/<name>`
#                                      base images and the REPLACE_ME
#                                      placeholders; every other rule holds
set -euo pipefail
cd "$(dirname "$0")"

rendered=$(kubectl kustomize overlays/prod)
unpromoted_ok="${PROD_UNPROMOTED_OK:-0}"
fail=0

while read -r image; do
  case "$image" in
    *@sha256:*) ;;
    borderless/*)
      if [ "$unpromoted_ok" != "1" ]; then
        echo "not digest-pinned (prod has not been promoted): $image"; fail=1
      fi ;;
    *) echo "not digest-pinned: $image"; fail=1 ;;
  esac
done < <(printf '%s\n' "$rendered" | sed -n 's/^[ -]*image: *//p' | tr -d '"')

# Staging's list, plus every development switch the base sets and
# anything that points at local infrastructure.
for forbidden in \
  'privileged: true' 'emptyDir' 'postgres:postgres@' 'local-dev' \
  'sslmode=disable' 'temporal:7233' \
  'AUTH_ENV' 'ALLOW_DEMO_USER' 'WALLET_FUNDS_CHECK' 'OPS_ADMIN_TOKEN' \
  'OTP_RESEND_COOLDOWN_SECONDS' 'ALLOW_RAW_RECIPIENTS' 'value: simulated' 'STAFF_DEV_IDENTITY' \
  'PROJECT_ID' 'CLUSTER_NAME' 'CLUSTER_LOCATION'; do
  if grep -qF -- "$forbidden" <<<"$rendered"; then
    echo "local-only or unresolved content in prod: $forbidden"; fail=1
  fi
done

# The back office's staff roles come from the reviewed staff directory
# file, never inline JSON (the development default).
if grep -qE 'name: STAFF_ROLES$' <<<"$rendered"; then
  echo "inline staff roles in prod (use the back-office-staff directory)"; fail=1
fi

# A DSN or other value written inline instead of read from a Secret.
if grep -qE 'value: *"?postgres(ql)?://' <<<"$rendered"; then
  echo "inline database URL in prod (must come from a Secret)"; fail=1
fi

if [ "$unpromoted_ok" != "1" ] && grep -qF 'REPLACE_ME' <<<"$rendered"; then
  echo "placeholder left in prod: set overlays/prod/environment.yaml"; fail=1
fi

# Every Deployment and Job: own service account, hardened container.
workloads=$(grep -cE '^kind: (Deployment|Job)$' <<<"$rendered" || true)
for required in 'serviceAccountName: ' 'readOnlyRootFilesystem: true' 'runAsNonRoot: true' \
  'allowPrivilegeEscalation: false' 'type: RuntimeDefault'; do
  have=$(grep -cF -- "$required" <<<"$rendered" || true)
  if [ "$have" != "$workloads" ]; then
    echo "$required on $have of $workloads Deployments/Jobs"; fail=1
  fi
done

if ! grep -qF 'pod-security.kubernetes.io/enforce: restricted' <<<"$rendered"; then
  echo "namespace does not enforce the restricted Pod Security profile"; fail=1
fi

if [ "$fail" = 0 ]; then
  if [ "$unpromoted_ok" = "1" ]; then echo "prod overlay ok (unpromoted images and placeholders tolerated)"; else echo "prod overlay ok"; fi
fi
exit "$fail"
