# shellcheck shell=bash
# Settings shared by dev/*.sh. Override from the environment, e.g. CLUSTER=ewg2 dev/up.sh

DEV_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(dirname "$DEV_DIR")"
STATE_DIR="${STATE_DIR:-$DEV_DIR/.state}"

CLUSTER="${CLUSTER:-ewg}"
CONTEXT="kind-$CLUSTER"
CP_NODE="$CLUSTER-control-plane"

# The docker network stands in for the VPC.
VPC_NETWORK="${VPC_NETWORK:-ewg-vpc}"
VPC_CIDR="${VPC_CIDR:-10.251.0.0/16}"
POD_CIDR="${POD_CIDR:-10.35.0.0/16}"
SERVICE_CIDR="${SERVICE_CIDR:-10.96.0.0/16}"

KIND_NODE_IMAGE="${KIND_NODE_IMAGE:-kindest/node:v1.32.2@sha256:f226345927d7e348497136874b6d207e0b32cc52154ad8323129352923a3142f}"
CILIUM_VERSION="${CILIUM_VERSION:-1.20.5}"
CERT_MANAGER_VERSION="${CERT_MANAGER_VERSION:-v1.21.3}"

WEBHOOK_IMAGE="${WEBHOOK_IMAGE:-ewg-test-webhook:dev}"
WEBHOOK_SERVER_NS=ewg-webhooks # where the test webhooks run
WEBHOOK_TARGET_NS=ewg-test     # the only namespace they intercept

GATEWAY_IMAGE="${GATEWAY_IMAGE:-eks-webhook-gateway:dev}"
GATEWAY_NS=ewg-gateway

kc() { kubectl --context "$CONTEXT" "$@"; }
log() { printf '\033[1;34m==>\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31mERROR:\033[0m %s\n' "$*" >&2; exit 1; }

require() {
  local t
  for t in "$@"; do command -v "$t" >/dev/null || die "missing tool: $t"; done
}
