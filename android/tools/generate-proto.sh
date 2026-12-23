#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

if ! command -v buf >/dev/null 2>&1; then
  echo "buf is required to generate Android clients" >&2
  exit 1
fi

cd "$repo_root/proto"
buf lint
buf generate
