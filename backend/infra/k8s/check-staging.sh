#!/usr/bin/env bash
# Renders the staging overlay and refuses anything mutable or local-only.
#
#   check-staging.sh            every image is digest-pinned, except a
#                               service CI has not released yet (still
#                               the bare `borderless/<name>` from base)
#   STRICT=1 check-staging.sh   every image is digest-pinned, no exceptions
#                               (what the release workflow runs after
#                               writing digests)
set -euo pipefail
cd "$(dirname "$0")"

rendered=$(kubectl kustomize overlays/staging)
fail=0

while read -r image; do
  case "$image" in
    *@sha256:*) ;;
    borderless/*)
      if [ "${STRICT:-0}" = "1" ]; then
        echo "not digest-pinned: $image"; fail=1
      fi ;;
    *) echo "not digest-pinned: $image"; fail=1 ;;
  esac
done < <(printf '%s\n' "$rendered" | sed -n 's/^[ -]*image: *//p' | tr -d '"')

for forbidden in 'privileged: true' 'emptyDir' 'postgres:postgres@' 'local-dev'; do
  if printf '%s\n' "$rendered" | grep -qF -- "$forbidden"; then
    echo "local-only content in staging: $forbidden"; fail=1
  fi
done

[ "$fail" = 0 ] && echo "staging overlay ok"
exit "$fail"
