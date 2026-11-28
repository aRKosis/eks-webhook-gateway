#!/usr/bin/env bash
# Install cert-manager as a real-world webhook on the pod network.
set -euo pipefail
source "$(dirname "$0")/../env.sh"
require helm

log "installing cert-manager $CERT_MANAGER_VERSION"
helm repo add jetstack https://charts.jetstack.io >/dev/null 2>&1 || true
# startupapicheck needs the webhook, which is unreachable without the gateway.
helm upgrade --install cert-manager jetstack/cert-manager --kube-context "$CONTEXT" \
  --version "$CERT_MANAGER_VERSION" --namespace cert-manager --create-namespace \
  --set crds.enabled=true --set startupapicheck.enabled=false \
  --wait --timeout 5m
