#!/usr/bin/env bash
# Route the pod CIDR on the control-plane node: the dev stand-in for the VPC route table.
# The gateway binary never does this; on AWS it is a VPC route to the GWLB endpoint.
set -euo pipefail
source "$(dirname "$0")/env.sh"
require docker kubectl

tun=ewg-gwlb0 # created by the egress pod
node() { docker exec "$CP_NODE" "$@"; }

# Fallback: no route to the pods, like a VPC without the GWLB endpoint route.
node ip route replace unreachable "$POD_CIDR" metric 1000
# Drop replies that skip the tunnel, as a VPC drops packets from addresses it doesn't know.
node sysctl -qw net.ipv4.conf.eth0.rp_filter=1

kc -n "$GATEWAY_NS" get deploy egress >/dev/null 2>&1 || exit 0

for _ in {1..20}; do
  node ip link show "$tun" >/dev/null 2>&1 && break
  sleep 0.5
done
node ip route replace "$POD_CIDR" dev "$tun" || die "no $tun on $CP_NODE; is the egress pod running?"
log "pod CIDR $POD_CIDR routed into $tun on $CP_NODE"
