#!/usr/bin/env bash
# Build, load and deploy the test webhooks:
#
#   podnet   regular pod on the overlay, pinned to the "hybrid" node: the case the gateway must fix
#   hostnet  hostNetwork pod on an EC2 worker: the control, reachable without the gateway
#
# Both serve the same binary (test/webhook). The webhook configurations only intercept
# ConfigMaps in namespace $WEBHOOK_TARGET_NS that carry label ewg.dev/via=<podnet|hostnet>,
# so a broken webhook cannot wedge the cluster.
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kind kubectl openssl

HOSTNET_PORT=18443

# ---------- image ----------
log "building $WEBHOOK_IMAGE"
docker build -q -f "$REPO_ROOT/test/webhook/Dockerfile" -t "$WEBHOOK_IMAGE" "$REPO_ROOT" >/dev/null
kind load docker-image "$WEBHOOK_IMAGE" --name "$CLUSTER" >/dev/null

# ---------- TLS ----------
# The API server verifies the cert against <service>.<namespace>.svc even when it dials the
# endpoint IP directly, so the SANs are service names.
CERT_DIR="$STATE_DIR/webhook-tls"
if [[ ! -f "$CERT_DIR/tls.crt" ]]; then
  log "generating webhook CA and serving certificate"
  mkdir -p "$CERT_DIR"
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=ewg-test-webhook-ca" \
    -keyout "$CERT_DIR/ca.key" -out "$CERT_DIR/ca.crt" 2>/dev/null
  openssl req -newkey rsa:2048 -nodes -subj "/CN=ewg-test-webhook" \
    -keyout "$CERT_DIR/tls.key" -out "$CERT_DIR/tls.csr" 2>/dev/null
  printf 'subjectAltName=DNS:podnet.%s.svc,DNS:hostnet.%s.svc\nextendedKeyUsage=serverAuth\n' \
    "$WEBHOOK_SERVER_NS" "$WEBHOOK_SERVER_NS" >"$CERT_DIR/ext.cnf"
  openssl x509 -req -in "$CERT_DIR/tls.csr" -CA "$CERT_DIR/ca.crt" -CAkey "$CERT_DIR/ca.key" \
    -CAcreateserial -days 365 -extfile "$CERT_DIR/ext.cnf" -out "$CERT_DIR/tls.crt" 2>/dev/null
fi
CA_BUNDLE="$(base64 -w0 <"$CERT_DIR/ca.crt")"

# ---------- namespaces + secret ----------
kc create namespace "$WEBHOOK_SERVER_NS" --dry-run=client -o yaml | kc apply -f - >/dev/null
kc create namespace "$WEBHOOK_TARGET_NS" --dry-run=client -o yaml | kc apply -f - >/dev/null
kc -n "$WEBHOOK_SERVER_NS" create secret tls webhook-tls \
  --cert="$CERT_DIR/tls.crt" --key="$CERT_DIR/tls.key" --dry-run=client -o yaml | kc apply -f - >/dev/null

# ---------- servers ----------
log "deploying webhook servers"
kc apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: podnet, namespace: ${WEBHOOK_SERVER_NS}, labels: {app: podnet}}
spec:
  replicas: 1
  selector: {matchLabels: {app: podnet}}
  template:
    metadata: {labels: {app: podnet}}
    spec:
      # Webhooks on hybrid nodes are the motivating case in the blog.
      nodeSelector: {eks.amazonaws.com/compute-type: hybrid}
      containers:
        - name: webhook
          image: ${WEBHOOK_IMAGE}
          imagePullPolicy: IfNotPresent
          args: ["-addr=:8443"]
          env:
            - {name: POD_NAME, valueFrom: {fieldRef: {fieldPath: metadata.name}}}
            - {name: WEBHOOK_NAME, value: "podnet/\$(POD_NAME)"}
          ports: [{containerPort: 8443, name: https}]
          readinessProbe: {httpGet: {path: /healthz, port: https, scheme: HTTPS}}
          volumeMounts: [{name: tls, mountPath: /tls, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: webhook-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: podnet, namespace: ${WEBHOOK_SERVER_NS}}
spec:
  selector: {app: podnet}
  ports: [{port: 443, targetPort: https}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: hostnet, namespace: ${WEBHOOK_SERVER_NS}, labels: {app: hostnet}}
spec:
  replicas: 1
  selector: {matchLabels: {app: hostnet}}
  template:
    metadata: {labels: {app: hostnet}}
    spec:
      hostNetwork: true
      dnsPolicy: ClusterFirstWithHostNet
      nodeSelector: {eks.amazonaws.com/compute-type: ec2}
      containers:
        - name: webhook
          image: ${WEBHOOK_IMAGE}
          imagePullPolicy: IfNotPresent
          args: ["-addr=:${HOSTNET_PORT}"]
          env:
            - {name: POD_NAME, valueFrom: {fieldRef: {fieldPath: metadata.name}}}
            - {name: WEBHOOK_NAME, value: "hostnet/\$(POD_NAME)"}
          ports: [{containerPort: ${HOSTNET_PORT}, name: https}]
          readinessProbe: {httpGet: {path: /healthz, port: https, scheme: HTTPS}}
          volumeMounts: [{name: tls, mountPath: /tls, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: webhook-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: hostnet, namespace: ${WEBHOOK_SERVER_NS}}
spec:
  selector: {app: hostnet}
  ports: [{port: 443, targetPort: https}]
EOF
kc -n "$WEBHOOK_SERVER_NS" rollout status deploy/podnet --timeout=3m
kc -n "$WEBHOOK_SERVER_NS" rollout status deploy/hostnet --timeout=3m

# ---------- webhook configurations ----------
log "registering webhook configurations (scoped to namespace $WEBHOOK_TARGET_NS)"
webhook_entries() { # $1 = mutate|validate
  for via in podnet hostnet; do
    cat <<EOF
  - name: ${via}.${1}.ewg.dev
    admissionReviewVersions: ["v1"]
    sideEffects: None
    failurePolicy: Fail
    timeoutSeconds: 3
    clientConfig:
      service: {name: ${via}, namespace: ${WEBHOOK_SERVER_NS}, path: /${1}, port: 443}
      caBundle: ${CA_BUNDLE}
    rules:
      - {apiGroups: [""], apiVersions: ["v1"], operations: ["CREATE", "UPDATE"], resources: ["configmaps"]}
    namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: ${WEBHOOK_TARGET_NS}}}
    objectSelector: {matchLabels: {ewg.dev/via: ${via}}}
EOF
  done
}
kc apply -f - >/dev/null <<EOF
apiVersion: admissionregistration.k8s.io/v1
kind: MutatingWebhookConfiguration
metadata: {name: ewg-test}
webhooks:
$(webhook_entries mutate)
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingWebhookConfiguration
metadata: {name: ewg-test}
webhooks:
$(webhook_entries validate)
EOF
log "test webhooks ready"
