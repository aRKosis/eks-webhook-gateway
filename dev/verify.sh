#!/usr/bin/env bash
# Check the local environment behaves like EKS + Cilium overlay.
#
#   dev/verify.sh                          # before the gateway: pod-network webhooks must FAIL
#   EXPECT_PODNET=reachable dev/verify.sh  # after the gateway: they must succeed
#
# Exit code 0 means every check matched expectations.
set -uo pipefail
source "$(dirname "$0")/env.sh"
require docker kubectl

EXPECT_PODNET="${EXPECT_PODNET:-unreachable}"
[[ "$EXPECT_PODNET" == unreachable || "$EXPECT_PODNET" == reachable ]] ||
  die "EXPECT_PODNET must be 'unreachable' or 'reachable'"

failures=0
pass() { printf '  \033[32mPASS\033[0m  %s\n' "$*"; }
fail() { printf '  \033[31mFAIL\033[0m  %s\n' "$*"; failures=$((failures + 1)); }
detail() { sed 's/^/          /' <<<"$1" | head -n "${2:-4}"; }

# Dry-run create a labelled ConfigMap through the API server. Prints stdout+stderr, which
# includes the webhook's "reached from <ip>" warning.
probe_cm() { # $1 = via (podnet|hostnet), $2 = deny (true|false)
  kc create --dry-run=server -o jsonpath='{.metadata.annotations.ewg\.dev/mutated-by}' -f - 2>&1 <<EOF
apiVersion: v1
kind: ConfigMap
metadata:
  generateName: probe-
  namespace: ${WEBHOOK_TARGET_NS}
  labels: {ewg.dev/via: "$1", ewg.dev/deny: "$2"}
data: {probe: "true"}
EOF
}

echo "Topology"
cp_agents=$(kc -n kube-system get pods -l k8s-app=cilium --field-selector "spec.nodeName=$CP_NODE" -o name 2>/dev/null | wc -l)
((cp_agents == 0)) && pass "no Cilium agent on the control plane ($CP_NODE)" || fail "Cilium agent found on $CP_NODE"

cp_sched=$(kc get node "$CP_NODE" -o jsonpath='{.spec.taints[?(@.key=="node-role.kubernetes.io/control-plane")].effect}')
[[ "$cp_sched" == NoSchedule ]] && pass "control plane is tainted NoSchedule" || fail "control plane taint is '$cp_sched'"

POD_IP=$(kc -n "$WEBHOOK_SERVER_NS" get pod -l app=podnet -o jsonpath='{.items[0].status.podIP}')
POD_NODE=$(kc -n "$WEBHOOK_SERVER_NS" get pod -l app=podnet -o jsonpath='{.items[0].spec.nodeName}')
[[ -n "$POD_IP" ]] || die "podnet webhook pod not found; run dev/webhooks.sh"
echo "  info  podnet webhook pod $POD_IP on $POD_NODE (compute-type=$(kc get node "$POD_NODE" -o jsonpath='{.metadata.labels.eks\.amazonaws\.com/compute-type}'))"

route=$(docker exec "$CP_NODE" ip route get "$POD_IP" 2>&1)
if [[ "$EXPECT_PODNET" == unreachable ]]; then
  grep -qiE 'unreachable|no route' <<<"$route" && pass "control plane has no route to the pod CIDR" ||
    { fail "control plane CAN route to $POD_IP"; detail "$route"; }
else
  grep -qiE 'unreachable|no route' <<<"$route" && { fail "control plane still has no route to $POD_IP"; detail "$route"; } ||
    pass "control plane routes the pod CIDR: $route"
fi

worker=$(kc get node -l eks.amazonaws.com/compute-type=ec2 -o jsonpath='{.items[0].metadata.name}')
if out=$(docker exec "$worker" curl -sk --max-time 3 "https://$POD_IP:8443/healthz" 2>&1) && [[ "$out" == ok* ]]; then
  pass "overlay works: $worker -> $POD_IP (VXLAN to $POD_NODE)"
else
  fail "overlay broken: $worker cannot reach $POD_IP"; detail "$out"
fi

echo "Control: hostNetwork webhook (reachable via node IP, like the VPC)"
out=$(probe_cm hostnet false)
grep -q '^hostnet/' <<<"$(tail -n1 <<<"$out")" && pass "mutating webhook reached" || { fail "mutating webhook not reached"; detail "$out"; }
grep -o 'reached from [0-9.]*' <<<"$out" | head -1 | sed 's/^/  info  hostnet webhook /'
out=$(probe_cm hostnet true)
grep -q 'denied by hostnet' <<<"$out" && pass "validating webhook reached (denied as designed)" || { fail "validating webhook not reached"; detail "$out"; }

echo "Subject: pod-network webhook (expect: $EXPECT_PODNET)"
out=$(probe_cm podnet false)
if [[ "$EXPECT_PODNET" == unreachable ]]; then
  grep -q 'failed calling webhook "podnet.mutate.ewg.dev"' <<<"$out" &&
    pass "API server cannot reach the pod-network webhook (the problem the gateway solves)" ||
    { fail "expected the pod-network webhook call to fail"; detail "$out"; }
  detail "$(grep -o 'failed calling webhook.*' <<<"$out")" 2
else
  grep -q '^podnet/' <<<"$(tail -n1 <<<"$out")" && pass "pod-network mutating webhook reached" ||
    { fail "pod-network mutating webhook not reached"; detail "$out"; }
  grep -o 'reached from [0-9.]*' <<<"$out" | head -1 | sed 's/^/  info  podnet webhook /'
  out=$(probe_cm podnet true)
  grep -q 'denied by podnet' <<<"$out" && pass "pod-network validating webhook reached" ||
    { fail "pod-network validating webhook not reached"; detail "$out"; }
fi

if kc get ns cert-manager >/dev/null 2>&1; then
  echo "Real-world: cert-manager webhook (expect: $EXPECT_PODNET)"
  out=$(kc create --dry-run=server -f - 2>&1 <<EOF
apiVersion: cert-manager.io/v1
kind: Issuer
metadata: {name: probe, namespace: ${WEBHOOK_TARGET_NS}}
spec: {selfSigned: {}}
EOF
)
  if [[ "$EXPECT_PODNET" == unreachable ]]; then
    grep -q 'failed calling webhook' <<<"$out" && pass "cert-manager webhook unreachable, as expected" ||
      { fail "expected cert-manager webhook call to fail"; detail "$out"; }
  else
    grep -q 'created (server dry run)' <<<"$out" && pass "cert-manager webhook reached" ||
      { fail "cert-manager webhook not reached"; detail "$out"; }
  fi
fi

echo
if ((failures == 0)); then
  printf '\033[32mAll checks matched expectations (EXPECT_PODNET=%s).\033[0m\n' "$EXPECT_PODNET"
else
  printf '\033[31m%d check(s) did not match expectations.\033[0m\n' "$failures"
  exit 1
fi
