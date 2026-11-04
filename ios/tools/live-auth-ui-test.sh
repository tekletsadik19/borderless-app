#!/usr/bin/env bash
# Runs LiveAuthUITests (the real app) against the docker-compose identity service.
#   docker compose -f backend/docker-compose.yml up --build -d
#   ios/tools/live-auth-ui-test.sh [simulator-udid]
# A watcher copies each new one-time code from the service log to a file the
# UI test reads, standing in for the SMS a real deployment would send.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
COMPOSE="$ROOT/backend/docker-compose.yml"
UDID="${1:-$(xcrun simctl list devices available | grep -m1 'iPhone 17 (' | sed -E 's/.*\(([0-9A-F-]{36})\).*/\1/')}"
CODE_FILE=/tmp/borderless-live-otp.txt
FLAG=/tmp/borderless-live-otp.enabled

deliveries() { docker compose -f "$COMPOSE" logs --no-log-prefix identity-auth 2>/dev/null | grep 'simulated OTP delivery' || true; }

curl -fsS http://127.0.0.1:8081/healthz >/dev/null || { echo "identity-auth is not up on :8081"; exit 1; }
rm -f "$CODE_FILE"; touch "$FLAG"
baseline=$(deliveries | wc -l | tr -d ' ')
(
  while [ -e "$FLAG" ]; do
    all=$(deliveries)
    if [ "$(printf '%s\n' "$all" | grep -c .)" -gt "$baseline" ]; then
      printf '%s\n' "$all" | tail -1 | sed -E 's/.*"code":"([0-9]+)".*/\1/' > "$CODE_FILE"
    fi
    sleep 0.3
  done
) &
WATCHER=$!
trap 'rm -f "$FLAG"; kill $WATCHER 2>/dev/null || true' EXIT

cd "$ROOT/ios"
xcodebuild test -scheme Borderless -destination "id=$UDID" \
  -only-testing:BorderlessUITests/LiveAuthUITests 2>&1 | grep -E "error:|Test Case|skipped|Executed|TEST (SUCCEEDED|FAILED)"
