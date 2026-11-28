#!/usr/bin/env bash
# Build and deploy the gateway and the GWLB stand-in:
#   ingress  the gateway, on one EC2 worker's host network
#   egress   plays the GWLB on the control-plane node's host network
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kind kubectl

log "building $GATEWAY_IMAGE"
# Without provenance the ID changes only with the image, so pods restart only then.
image_id=$(docker build -q --provenance=false -t "$GATEWAY_IMAGE" "$REPO_ROOT")
kind load docker-image "$GATEWAY_IMAGE" --name "$CLUSTER" >/dev/null

gateway_node() { kc get node -l ewg.dev/gateway=true -o name | head -1; }
if [[ -z "$(gateway_node)" ]]; then
  first=$(kc get node -l eks.amazonaws.com/compute-type=ec2 -o name | sort | head -1)
  [[ -n "$first" ]] || die "no EC2 worker to run the gateway on"
  kc label "$first" ewg.dev/gateway=true >/dev/null
fi
target=$(kc get "$(gateway_node)" -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')
[[ -n "$target" ]] || die "gateway node has no InternalIP"

log "deploying gateway (GWLB target $target)"
kc create namespace "$GATEWAY_NS" --dry-run=client -o yaml | kc apply -f - >/dev/null
kc apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: ingress, namespace: $GATEWAY_NS}
spec:
  strategy: {type: Recreate} # two copies can't share UDP 6081 on the host
  selector: {matchLabels: {app: ingress}}
  template:
    metadata: {labels: {app: ingress}, annotations: {ewg.dev/image-id: "$image_id"}}
    spec:
      hostNetwork: true # pod IP = node IP, which is what a TargetGroupBinding registers
      nodeSelector: {ewg.dev/gateway: "true"}
      containers:
        - name: gateway
          image: $GATEWAY_IMAGE
          args: [ingress]
          env: [{name: EWG_POD_CIDRS, value: "$POD_CIDR"}]
          securityContext: {privileged: true}
          ports:
            - {containerPort: 6081, protocol: UDP, name: geneve}
            - {containerPort: 6081, protocol: TCP, name: health}
          readinessProbe: {tcpSocket: {port: health}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: egress, namespace: $GATEWAY_NS}
spec:
  strategy: {type: Recreate} # two copies can't share UDP 6081 on the host
  selector: {matchLabels: {app: egress}}
  template:
    metadata: {labels: {app: egress}, annotations: {ewg.dev/image-id: "$image_id"}}
    spec:
      hostNetwork: true
      nodeSelector: {node-role.kubernetes.io/control-plane: ""}
      tolerations: [{operator: Exists}] # the node is tainted and, without a CNI, NotReady
      containers:
        - name: egress
          image: $GATEWAY_IMAGE
          args: [egress]
          env:
            - {name: EWG_POD_CIDRS, value: "$POD_CIDR"}
            - {name: EWG_GWLB_TARGETS, value: "$target"}
          securityContext: {privileged: true}
EOF
for d in ingress egress; do kc -n "$GATEWAY_NS" rollout status "deploy/$d" --timeout=3m; done
