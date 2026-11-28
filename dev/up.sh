#!/usr/bin/env bash
# Create the local EKS-like cluster. See dev/README.md.
#   WITH_CERT_MANAGER=1 dev/up.sh   also installs cert-manager
#   WITHOUT_GATEWAY=1 dev/up.sh     leaves the gateway out, so pod-network webhooks fail
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kind kubectl helm openssl jq

# Four kind nodes exhaust the default inotify limits.
# https://kind.sigs.k8s.io/docs/user/known-issues/#pod-errors-due-to-too-many-open-files
if (($(sysctl -n fs.inotify.max_user_instances) < 512 || $(sysctl -n fs.inotify.max_user_watches) < 524288)); then
  die "inotify limits too low. Run:
    sudo sysctl -w fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288"
fi

if ! docker network inspect "$VPC_NETWORK" >/dev/null 2>&1; then
  log "creating docker network $VPC_NETWORK ($VPC_CIDR)"
  docker network create --subnet "$VPC_CIDR" "$VPC_NETWORK" >/dev/null
fi

if kind get clusters 2>/dev/null | grep -qx "$CLUSTER"; then
  log "reusing kind cluster $CLUSTER"
else
  log "creating kind cluster $CLUSTER"
  KIND_EXPERIMENTAL_DOCKER_NETWORK="$VPC_NETWORK" \
    kind create cluster --name "$CLUSTER" --image "$KIND_NODE_IMAGE" --config - <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
networking:
  disableDefaultCNI: true
  kubeProxyMode: none
  podSubnet: $POD_CIDR
  serviceSubnet: $SERVICE_CIDR
nodes:
  - role: control-plane
    kubeadmConfigPatches:
      - |
        kind: ClusterConfiguration
        apiServer:
          extraArgs:
            # Call webhooks at their pod IPs, as EKS does.
            enable-aggregator-routing: "true"
  - role: worker
    labels: {eks.amazonaws.com/compute-type: ec2, topology.kubernetes.io/zone: local-1a}
  - role: worker
    labels: {eks.amazonaws.com/compute-type: ec2, topology.kubernetes.io/zone: local-1b}
  - role: worker
    labels: {eks.amazonaws.com/compute-type: hybrid, topology.kubernetes.io/zone: onprem}
EOF
fi

# Like the VPC route table, the control plane has no route to the pods.
# The metric lets the egress route win while it exists.
docker exec "$CP_NODE" ip route replace unreachable "$POD_CIDR" metric 1000
if docker exec "$CP_NODE" ip route show type unreachable | grep "^unreachable $POD_CIDR" | grep -qv metric; then
  docker exec "$CP_NODE" ip route del unreachable "$POD_CIDR" # from before the metric
fi

log "installing Cilium $CILIUM_VERSION"
helm repo add cilium https://helm.cilium.io >/dev/null 2>&1 || true
helm_cilium() { helm --kube-context "$CONTEXT" -n kube-system "$@"; }
# An interrupted run leaves the release pending, which blocks upgrades.
case "$(helm_cilium status cilium -o json 2>/dev/null | jq -r '.info.status // empty')" in
  pending-install) helm_cilium uninstall cilium --wait ;;
  pending-*) helm_cilium rollback cilium --wait ;;
esac
if ! helm_cilium upgrade --install cilium cilium/cilium --version "$CILIUM_VERSION" \
  --values "$DEV_DIR/cilium-values.yaml" \
  --set k8sServiceHost="$CP_NODE" \
  --set "ipam.operator.clusterPoolIPv4PodCIDRList={$POD_CIDR}" \
  --wait --timeout 5m; then
  kc -n kube-system get pods -o wide | grep -vE 'Running|Completed' >&2 || true
  die "Cilium did not become ready"
fi

kc wait node -l '!node-role.kubernetes.io/control-plane' --for=condition=Ready --timeout=5m
kc -n kube-system rollout status deploy/coredns --timeout=5m

[[ "${WITHOUT_GATEWAY:-0}" == 1 ]] || "$DEV_DIR/gateway.sh"
"$DEV_DIR/webhooks.sh"
[[ "${WITH_CERT_MANAGER:-0}" != 1 ]] || "$DEV_DIR/addons/cert-manager.sh"

log "done. Next: dev/verify.sh"
