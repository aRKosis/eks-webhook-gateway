#!/usr/bin/env bash
# Build and deploy the test webhooks (test/webhook):
#   podnet   on the overlay, on the hybrid node: the case the gateway must fix
#   hostnet  on the host network: the control, reachable without the gateway
# They only intercept ConfigMaps in $WEBHOOK_TARGET_NS labelled ewg.dev/via=<name>.
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kind kubectl openssl

log "building $WEBHOOK_IMAGE"
docker build -q -f "$REPO_ROOT/test/webhook/Dockerfile" -t "$WEBHOOK_IMAGE" "$REPO_ROOT" >/dev/null
kind load docker-image "$WEBHOOK_IMAGE" --name "$CLUSTER" >/dev/null

# The API server checks the certificate against <service>.<namespace>.svc.
tls="$STATE_DIR/webhook-tls"
if [[ ! -f "$tls/tls.crt" ]]; then
  log "generating webhook certificates"
  mkdir -p "$tls"
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=ewg-test-webhook-ca" \
    -keyout "$tls/ca.key" -out "$tls/ca.crt" 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -subj "/CN=ewg-test-webhook" \
    -keyout "$tls/tls.key" -out "$tls/tls.csr" 2>/dev/null
  openssl x509 -req -in "$tls/tls.csr" -CA "$tls/ca.crt" -CAkey "$tls/ca.key" -CAcreateserial -days 365 \
    -extfile <(echo "subjectAltName=DNS:podnet.$WEBHOOK_SERVER_NS.svc,DNS:hostnet.$WEBHOOK_SERVER_NS.svc") \
    -out "$tls/tls.crt" 2>/dev/null
fi
ca_bundle="$(base64 -w0 <"$tls/ca.crt")"

apply() { kc apply -f - >/dev/null; }

for ns in "$WEBHOOK_SERVER_NS" "$WEBHOOK_TARGET_NS"; do
  kc create namespace "$ns" --dry-run=client -o yaml | apply
done
kc -n "$WEBHOOK_SERVER_NS" create secret tls webhook-tls \
  --cert="$tls/tls.crt" --key="$tls/tls.key" --dry-run=client -o yaml | apply

# server NAME COMPUTE_TYPE HOST_NETWORK PORT
server() {
  cat <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: $1, namespace: $WEBHOOK_SERVER_NS}
spec:
  selector: {matchLabels: {app: $1}}
  template:
    metadata: {labels: {app: $1}}
    spec:
      hostNetwork: $3
      nodeSelector: {eks.amazonaws.com/compute-type: $2}
      containers:
        - name: webhook
          image: $WEBHOOK_IMAGE
          args: ["-addr=:$4"]
          env:
            - {name: POD_NAME, valueFrom: {fieldRef: {fieldPath: metadata.name}}}
            - {name: WEBHOOK_NAME, value: "$1/\$(POD_NAME)"}
          ports: [{containerPort: $4, name: https}]
          readinessProbe: {httpGet: {path: /healthz, port: https, scheme: HTTPS}}
          volumeMounts: [{name: tls, mountPath: /tls, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: webhook-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: $1, namespace: $WEBHOOK_SERVER_NS}
spec:
  selector: {app: $1}
  ports: [{port: 443, targetPort: https}]
---
EOF
}

# webhooks ACTION, one entry per server
webhooks() {
  local via
  for via in podnet hostnet; do
    cat <<EOF
  - name: $via.$1.ewg.dev
    admissionReviewVersions: [v1]
    sideEffects: None
    timeoutSeconds: 3
    clientConfig:
      service: {name: $via, namespace: $WEBHOOK_SERVER_NS, path: /$1}
      caBundle: $ca_bundle
    rules:
      - {apiGroups: [""], apiVersions: [v1], operations: [CREATE, UPDATE], resources: [configmaps]}
    namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: $WEBHOOK_TARGET_NS}}
    objectSelector: {matchLabels: {ewg.dev/via: $via}}
EOF
  done
}

log "deploying test webhooks"
{ server podnet hybrid false 8443; server hostnet ec2 true 18443; } | apply
for d in podnet hostnet; do kc -n "$WEBHOOK_SERVER_NS" rollout status "deploy/$d" --timeout=3m; done

apply <<EOF
apiVersion: admissionregistration.k8s.io/v1
kind: MutatingWebhookConfiguration
metadata: {name: ewg-test}
webhooks:
$(webhooks mutate)
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingWebhookConfiguration
metadata: {name: ewg-test}
webhooks:
$(webhooks validate)
EOF
