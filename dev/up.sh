#!/usr/bin/env bash
# Create the local EKS-like cluster: an externally managed (unschedulable, CNI-less) control
# plane on a "VPC" docker network, Cilium VXLAN overlay on the workers, then the test webhooks.
#
#   dev/up.sh                     # cluster + cilium + test webhooks
#   WITH_CERT_MANAGER=1 dev/up.sh # also install cert-manager as a real-world webhook
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kind kubectl helm openssl jq

mkdir -p "$STATE_DIR"

# ---------- preflight ----------
# Every kind node runs its own kubelet + containerd and they share the host's inotify limits.
# With the common default of 128 instances, the 3rd/4th node fails with "too many open files".
# https://kind.sigs.k8s.io/docs/user/known-issues/#pod-errors-due-to-too-many-open-files
inst=$(sysctl -n fs.inotify.max_user_instances)
watches=$(sysctl -n fs.inotify.max_user_watches)
if ((inst < 512 || watches < 524288)); then
  die "host inotify limits too low for a 4-node kind cluster (instances=$inst, watches=$watches). Run:
    sudo sysctl -w fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288
  (persist: echo -e 'fs.inotify.max_user_instances=512\nfs.inotify.max_user_watches=524288' | sudo tee /etc/sysctl.d/99-kind.conf)"
fi

# ---------- "VPC" ----------
if ! docker network inspect "$VPC_NETWORK" >/dev/null 2>&1; then
  log "creating docker network $VPC_NETWORK ($VPC_CIDR), the stand-in for the VPC"
  docker network create --driver bridge --subnet "$VPC_CIDR" --gateway "$VPC_GATEWAY" \
    --opt com.docker.network.bridge.name=ewg-vpc0 "$VPC_NETWORK" >/dev/null
fi

# ---------- cluster ----------
if kind get clusters 2>/dev/null | grep -qx "$CLUSTER"; then
  log "kind cluster $CLUSTER already exists; reusing"
else
  log "creating kind cluster $CLUSTER"
  cat >"$STATE_DIR/kind-config.yaml" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
name: ${CLUSTER}
networking:
  disableDefaultCNI: true     # Cilium is the only CNI
  kubeProxyMode: none         # Cilium kube-proxy replacement
  podSubnet: ${POD_CIDR}
  serviceSubnet: ${SERVICE_CIDR}
nodes:
  # Plays the EKS control plane: tainted NoSchedule (kind default) and gets no CNI.
  - role: control-plane
    image: ${KIND_NODE_IMAGE}
    kubeadmConfigPatches:
      - |
        kind: ClusterConfiguration
        apiServer:
          extraArgs:
            # Dial webhook Service *endpoints* (pod IPs) instead of ClusterIPs, matching
            # EKS's documented requirement that the control plane reach pod IPs.
            enable-aggregator-routing: "true"
  - role: worker
    image: ${KIND_NODE_IMAGE}
    labels:
      eks.amazonaws.com/compute-type: ec2
      topology.kubernetes.io/zone: local-1a
  - role: worker
    image: ${KIND_NODE_IMAGE}
    labels:
      eks.amazonaws.com/compute-type: ec2
      topology.kubernetes.io/zone: local-1b
  # Stands in for an EKS Hybrid Node. Same L2 network for now (see dev/README.md).
  - role: worker
    image: ${KIND_NODE_IMAGE}
    labels:
      eks.amazonaws.com/compute-type: hybrid
      topology.kubernetes.io/zone: onprem
EOF
  KIND_EXPERIMENTAL_DOCKER_NETWORK="$VPC_NETWORK" \
    kind create cluster --name "$CLUSTER" --config "$STATE_DIR/kind-config.yaml"
fi

# ---------- "VPC route table" ----------
# The control plane's view of the VPC has no route for the pod CIDR. Make that explicit
# (and stop the packets leaking to the host's default route) with an unreachable route.
# Later, a fake GWLB endpoint replaces this with: ip route replace $POD_CIDR via <gwlbe-ip>
log "control plane: no route to the pod CIDR ($POD_CIDR); this mimics the VPC route table"
docker exec "$CP_NODE" ip route replace unreachable "$POD_CIDR"

# ---------- Cilium ----------
log "installing Cilium $CILIUM_VERSION (VXLAN overlay, KPR, not on the control plane)"
helm repo add cilium https://helm.cilium.io >/dev/null 2>&1 || true
# An interrupted previous run leaves the release "pending-*", which blocks every later upgrade.
status=$(helm status cilium --kube-context "$CONTEXT" -n kube-system -o json 2>/dev/null | jq -r '.info.status // empty')
case "$status" in
  pending-install) log "clearing interrupted Cilium install"; helm uninstall cilium --kube-context "$CONTEXT" -n kube-system --wait ;;
  pending-*) log "clearing interrupted Cilium $status"; helm rollback cilium --kube-context "$CONTEXT" -n kube-system --wait ;;
esac
if ! helm upgrade --install cilium cilium/cilium --kube-context "$CONTEXT" \
  --version "$CILIUM_VERSION" --namespace kube-system \
  --values "$DEV_DIR/cilium-values.yaml" \
  --set k8sServiceHost="$CP_NODE" \
  --set "ipam.operator.clusterPoolIPv4PodCIDRList={$POD_CIDR}" \
  --wait --timeout 5m; then
  kc -n kube-system get pods -o wide | grep -vE 'Running|Completed' >&2 || true
  die "Cilium did not become ready (non-running pods above)"
fi

log "waiting for worker nodes and CoreDNS"
kc wait node -l '!node-role.kubernetes.io/control-plane' --for=condition=Ready --timeout=5m
kc -n kube-system rollout status deploy/coredns --timeout=5m

# ---------- webhooks ----------
"$DEV_DIR/webhooks.sh"

if [[ "${WITH_CERT_MANAGER:-0}" == 1 ]]; then
  "$DEV_DIR/addons/cert-manager.sh"
fi

log "done. Next: dev/verify.sh"
