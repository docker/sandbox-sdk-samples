#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

(cd web && npm ci && npm run build)

exec go run . "$@"
