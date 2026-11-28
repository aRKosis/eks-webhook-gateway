#!/usr/bin/env bash
# Delete the local cluster, its "VPC" network and generated state.
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kind

log "deleting kind cluster $CLUSTER"
kind delete cluster --name "$CLUSTER"
if docker network inspect "$VPC_NETWORK" >/dev/null 2>&1; then
  log "removing docker network $VPC_NETWORK"
  docker network rm "$VPC_NETWORK" >/dev/null || log "network still in use (other containers attached?); left in place"
fi
rm -rf "$STATE_DIR"
