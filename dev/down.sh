#!/usr/bin/env bash
# Delete the local cluster, its docker network and generated state.
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kind

kind delete cluster --name "$CLUSTER"
docker network rm "$VPC_NETWORK" >/dev/null 2>&1 || true
rm -rf "$STATE_DIR"
