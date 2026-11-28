#!/usr/bin/env bash
# Install cert-manager as a real-world webhook (one of the add-ons the blog lists as broken on
# an overlay). Its webhook runs on the pod network, so without the gateway every cert-manager
# resource write is rejected. dev/verify.sh checks it when it is installed.
set -euo pipefail
source "$(dirname "$0")/../env.sh"
require helm kubectl

log "installing cert-manager $CERT_MANAGER_VERSION"
helm repo add jetstack https://charts.jetstack.io >/dev/null 2>&1 || true
# startupapicheck creates a resource through the webhook. It would fail (correctly) without
# the gateway and make the install hang, so it is disabled here.
helm upgrade --install cert-manager jetstack/cert-manager --kube-context "$CONTEXT" \
  --version "$CERT_MANAGER_VERSION" --namespace cert-manager --create-namespace \
  --set crds.enabled=true --set startupapicheck.enabled=false \
  --wait --timeout 5m
