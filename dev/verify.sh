#!/usr/bin/env bash
# Check that the dev cluster behaves like EKS with an overlay CNI (Cilium here).
#   dev/verify.sh                             pod-network webhooks must work if the gateway is deployed, fail if not
#   EXPECT_PODNET=unreachable dev/verify.sh   or =reachable, to say which
set -uo pipefail
source "$(dirname "$0")/env.sh"
require docker kubectl

if [[ -z "${EXPECT_PODNET:-}" ]]; then
  EXPECT_PODNET=unreachable
  ! kc get ns "$GATEWAY_NS" >/dev/null 2>&1 || EXPECT_PODNET=reachable
fi
[[ "$EXPECT_PODNET" =~ ^(un)?reachable$ ]] || die "EXPECT_PODNET must be 'unreachable' or 'reachable'"

failures=0
# check DESCRIPTION COMMAND...: passes when the command succeeds.
check() {
  local desc=$1 out
  shift
  if out=$("$@" 2>&1); then
    printf '  \033[32mPASS\033[0m  %s\n' "$desc"
  else
    printf '  \033[31mFAIL\033[0m  %s\n' "$desc"
    head -4 <<<"$out" | sed 's/^/        /'
    failures=$((failures + 1))
  fi
}
# expect PATTERN TEXT: succeeds when TEXT matches; prints TEXT for check to show on failure.
expect() { grep -qE "$1" <<<"$2" || { echo "$2"; return 1; }; }

# probe VIA [DENY]: dry-run a ConfigMap through the VIA webhooks and print the API server's reply.
probe() {
  kc create --dry-run=server -o jsonpath='{.metadata.annotations.ewg\.dev/mutated-by}' -f - 2>&1 <<EOF
apiVersion: v1
kind: ConfigMap
metadata:
  generateName: probe-
  namespace: $WEBHOOK_TARGET_NS
  labels: {ewg.dev/via: $1, ewg.dev/deny: "${2:-false}"}
EOF
}

# webhook_checks VIA: the mutating and validating webhooks both answer.
webhook_checks() {
  local out
  out=$(probe "$1")
  check "$1 mutating webhook reached" expect "^$1/" "$(tail -n1 <<<"$out")"
  grep -o 'reached from [0-9.]*' <<<"$out" | head -1 | sed "s/^/        $1 /"
  check "$1 validating webhook reached" expect "denied by $1" "$(probe "$1" true)"
}

no_route() { expect 'unreachable|No route' "$(docker exec "$CP_NODE" ip route get "$pod_ip" 2>&1)"; }

pod_ip=$(kc -n "$WEBHOOK_SERVER_NS" get pod -l app=podnet -o jsonpath='{.items[0].status.podIP}')
[[ -n "$pod_ip" ]] || die "podnet webhook not found; run dev/webhooks.sh"
worker=$(kc get node -l eks.amazonaws.com/compute-type=ec2 -o jsonpath='{.items[0].metadata.name}')

echo "Cluster"
check "no Cilium agent on the control plane" \
  expect '^$' "$(kc -n kube-system get pods -l k8s-app=cilium --field-selector "spec.nodeName=$CP_NODE" -o name)"
check "control plane is unschedulable" \
  expect NoSchedule "$(kc get node "$CP_NODE" -o jsonpath='{.spec.taints[*].effect}')"
check "overlay works between nodes ($worker -> $pod_ip)" \
  docker exec "$worker" curl -sfk --max-time 3 "https://$pod_ip:8443/healthz"

echo "Control: host-network webhook"
webhook_checks hostnet

echo "Subject: pod-network webhook (expect $EXPECT_PODNET)"
if [[ "$EXPECT_PODNET" == unreachable ]]; then
  check "control plane has no route to the pod CIDR" no_route
  check "API server cannot call the podnet webhook" expect 'failed calling webhook "podnet' "$(probe podnet)"
else
  check "control plane has a route to the pod CIDR" eval '! no_route'
  webhook_checks podnet
  # On the host network the gateway masquerades to its node's Cilium address.
  node=$(kc -n "$GATEWAY_NS" get pod -l app.kubernetes.io/name=eks-webhook-gateway -o jsonpath='{.items[0].spec.nodeName}')
  nat_ip=$(kc get ciliumnode "$node" -o jsonpath='{.spec.addresses[?(@.type=="CiliumInternalIP")].ip}')
  check "podnet webhook was called through the gateway on $node ($nat_ip)" \
    expect "reached from $nat_ip\$" "$(probe podnet)"
fi

if kc get ns cert-manager >/dev/null 2>&1; then
  echo "cert-manager webhook (expect $EXPECT_PODNET)"
  out=$(kc create --dry-run=server -f - 2>&1 <<EOF
apiVersion: cert-manager.io/v1
kind: Issuer
metadata: {name: probe, namespace: $WEBHOOK_TARGET_NS}
spec: {selfSigned: {}}
EOF
  )
  if [[ "$EXPECT_PODNET" == unreachable ]]; then
    check "API server cannot call the cert-manager webhook" expect 'failed calling webhook' "$out"
  else
    check "cert-manager webhook reached" expect 'created \(server dry run\)' "$out"
  fi
fi

echo
((failures == 0)) || die "$failures check(s) failed"
echo "All checks passed (EXPECT_PODNET=$EXPECT_PODNET)."
