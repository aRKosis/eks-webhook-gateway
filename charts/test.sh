#!/usr/bin/env bash
# Lint and render the chart, and check what it accepts and produces.
set -euo pipefail
chart="$(dirname "$0")/eks-webhook-gateway"
failures=0

render() { helm template t "$chart" --set 'podCIDRs={10.35.0.0/16}' "$@" 2>&1; }
ok() { printf '  ok    %s\n' "$1"; }
bad() { printf '  FAIL  %s\n' "$1"; failures=$((failures + 1)); }
# has DESC PATTERN ARGS...: rendering with ARGS contains PATTERN.
has() { local d=$1 p=$2; shift 2; if grep -qE "$p" <<<"$(render "$@")"; then ok "$d"; else bad "$d"; fi; }
lacks() { local d=$1 p=$2; shift 2; if grep -qE "$p" <<<"$(render "$@")"; then bad "$d"; else ok "$d"; fi; }
# rejects DESC ARGS...: the schema refuses these values.
rejects() { local d=$1; shift; if render "$@" >/dev/null; then bad "$d"; else ok "$d"; fi; }

echo "lint"
for f in "$chart"/ci/*.yaml; do
  if helm lint "$chart" -f "$f" >/dev/null; then ok "$(basename "$f")"; else bad "$(basename "$f")"; fi
done

echo "render"
has "Deployment by default" '^kind: Deployment'
has "DaemonSet on request" '^kind: DaemonSet' --set kind=DaemonSet
has "PodDisruptionBudget with a Deployment" '^kind: PodDisruptionBudget'
lacks "no PodDisruptionBudget with a DaemonSet" '^kind: PodDisruptionBudget' --set kind=DaemonSet
has "host network" 'hostNetwork: true'
# aff ARGS...: the rendered workload's affinity as compact JSON.
aff() {
  helm template t "$chart" --set 'podCIDRs={10.35.0.0/16}' --show-only templates/workload.yaml "$@" |
    python3 -Ic 'import json,sys,yaml; print(json.dumps(yaml.safe_load(sys.stdin)["spec"]["template"]["spec"].get("affinity"), separators=(",",":"), sort_keys=True))'
}
same() { local d=$1 want=$2; shift 2; if [[ "$(aff "$@")" == "$want" ]]; then ok "$d"; else bad "$d: got $(aff "$@")"; fi; }
hybrid='{"key":"eks.amazonaws.com/compute-type","operator":"NotIn","values":["hybrid"]}'
spread='{"labelSelector":{"matchLabels":{"app.kubernetes.io/instance":"t","app.kubernetes.io/name":"eks-webhook-gateway"}},"topologyKey":"kubernetes.io/hostname"}'
zone='{"labelSelector":{},"topologyKey":"topology.kubernetes.io/zone"}'
same "default affinities" \
  "{\"nodeAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":{\"nodeSelectorTerms\":[{\"matchExpressions\":[$hybrid]}]}},\"podAntiAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":[$spread]}}"
same "no affinity when defaults are off" "null" --set defaultAffinities.enabled=false
same "user affinity alone when defaults are off" "{\"podAntiAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":[$zone]}}" \
  --set defaultAffinities.enabled=false --set-json "affinity={\"podAntiAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":[$zone]}}"
same "user anti-affinity terms kept alongside the default" "{\"nodeAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":{\"nodeSelectorTerms\":[{\"matchExpressions\":[$hybrid]}]}},\"podAntiAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":[$zone,$spread]}}" \
  --set-json "affinity={\"podAntiAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":[$zone]}}"
gpu='{"key":"gpu","operator":"DoesNotExist"}'
arm='{"key":"kubernetes.io/arch","operator":"In","values":["arm64"]}'
same "hybrid exclusion added to every user node term" \
  "{\"nodeAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":{\"nodeSelectorTerms\":[{\"matchExpressions\":[$gpu,$hybrid]},{\"matchExpressions\":[$arm,$hybrid]}]}},\"podAntiAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":[$spread]}}" \
  --set-json "affinity={\"nodeAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":{\"nodeSelectorTerms\":[{\"matchExpressions\":[$gpu]},{\"matchExpressions\":[$arm]}]}}}"
pref='{"preference":{"matchExpressions":[{"key":"spot","operator":"DoesNotExist"}]},"weight":10}'
same "user preferred node affinity kept" \
  "{\"nodeAffinity\":{\"preferredDuringSchedulingIgnoredDuringExecution\":[$pref],\"requiredDuringSchedulingIgnoredDuringExecution\":{\"nodeSelectorTerms\":[{\"matchExpressions\":[$hybrid]}]}},\"podAntiAffinity\":{\"requiredDuringSchedulingIgnoredDuringExecution\":[$spread]}}" \
  --set-json "affinity={\"nodeAffinity\":{\"preferredDuringSchedulingIgnoredDuringExecution\":[$pref]}}"
has "service account" '^kind: ServiceAccount'
has "named service account" 'serviceAccountName: existing' --set serviceAccount.create=false --set serviceAccount.name=existing
lacks "no service account when not created" '^kind: ServiceAccount' --set serviceAccount.create=false
has "pod CIDRs joined" 'value: "10.35.0.0/16,10.36.0.0/16"' --set 'podCIDRs={10.35.0.0/16,10.36.0.0/16}'
has "image tag defaults to appVersion" 'image: "eks-webhook-gateway:0.1.0"'

echo "schema"
rejects "missing podCIDRs" --set 'podCIDRs=null'
rejects "StatefulSet" --set kind=StatefulSet
rejects "bad CIDR" --set 'podCIDRs={10.35.0.0}'
rejects "zero fwmark" --set fwmark=0x0
rejects "reserved route table" --set routeTable=254
rejects "unknown value" --set replica=3
rejects "old podAntiAffinity key" --set podAntiAffinity.type=hard

((failures == 0)) || { echo "$failures check(s) failed"; exit 1; }
echo "all chart checks passed"
