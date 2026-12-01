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
lacks "no source CIDRs by default" 'EWG_SOURCE_CIDRS'
has "source CIDRs joined" 'value: "10.0.1.0/24,10.0.2.0/24"' --set 'sourceCIDRs={10.0.1.0/24,10.0.2.0/24}'
has "ConfigMap with gwlbtun's configuration" '^  gwlbtun.yaml: \|'
has "default health port in the configuration" '^    port: "6081"$'
lacks "unset gwlbtun options left out" '^    (logging|udpthreads|udpaffinity|tunthreads|tunaffinity|reserve):'
lacks "no options the gateway manages" '^    (cmdnew|cmddel|interface|config|debug):'
has "false and zero options kept" '^    json: false$'
has "gwlbtun option set" '^    timeout: 300$' --set gwlbtun.config.timeout=300
has "gwlbtun list option set" '^    - 1,2,3,4,5,6$' --set-json 'gwlbtun.config.reserve=["1,2,3,4,5,6"]'
has "configuration mounted where the gateway reads it" 'mountPath: /etc/gwlbtun,'
has "pods restart when the configuration changes" 'checksum/gwlbtun-config: [0-9a-f]{64}'
has "tunnel container port is UDP 6081" 'name: tunnel, containerPort: 6081, protocol: UDP'
has "health container port is TCP 6081 by default" 'name: health, containerPort: 6081, protocol: TCP'
has "Service tunnel port is UDP" 'name: tunnel, port: 6081, targetPort: tunnel, protocol: UDP'
has "Service health port is TCP" 'name: health, port: 6081, targetPort: health, protocol: TCP'
has "health port moves the container port" 'name: health, containerPort: 8080, protocol: TCP' --set ports.health=8080
has "health port moves the Service port" 'name: health, port: 8080, targetPort: health, protocol: TCP' --set ports.health=8080
svc() { local d=$1 p=$2; shift 2; has "$d" "$p" --show-only templates/service.yaml "$@"; }
svcno() { local d=$1 p=$2; shift 2; lacks "$d" "$p" --show-only templates/service.yaml "$@"; }
svc "Service is ClusterIP" '^  type: ClusterIP$'
svcno "no load balancer settings" 'loadBalancerClass|allocateLoadBalancerNodePorts|healthcheck'
svc "user annotations kept" 'example.com/team: net' --set-string service.annotations.example\\.com/team=net
has "health port reaches gwlbtun" '^    port: "8080"$' --set ports.health=8080
has "published image by default" 'image: "ghcr.io/arkosis/eks-webhook-gateway:0.1.0-alpha.1"$'
has "own registry" 'image: "registry.example.com/arkosis/eks-webhook-gateway:0.1.0-alpha.1"$' --set image.registry=registry.example.com
has "no registry for a local image" 'image: "eks-webhook-gateway:dev"$' --set image.registry= --set image.repository=eks-webhook-gateway --set image.tag=dev

echo "schema"
rejects "missing podCIDRs" --set 'podCIDRs=null'
rejects "StatefulSet" --set kind=StatefulSet
rejects "bad CIDR" --set 'podCIDRs={10.35.0.0}'
rejects "bad source CIDR" --set 'sourceCIDRs={10.0.1.0}'
rejects "zero fwmark" --set fwmark=0x0
rejects "reserved route table" --set routeTable=254
rejects "unknown value" --set replica=3
rejects "gwlbtun cmdnew" --set gwlbtun.config.cmdnew=/bin/evil
rejects "gwlbtun cmddel" --set gwlbtun.config.cmddel=/bin/evil
rejects "gwlbtun interface" --set 'gwlbtun.config.interface={ens5}'
rejects "gwlbtun config file" --set gwlbtun.config.config=/etc/other.yaml
rejects "gwlbtun command-line-only option" --set gwlbtun.config.help=true
rejects "gwlbtun debug shorthand" --set gwlbtun.config.debug=true
rejects "unknown gwlbtun option" --set gwlbtun.config.threads=4
rejects "registry with a scheme" --set image.registry=https://ghcr.io
rejects "repository with a tag" --set image.repository=arkosis/eks-webhook-gateway:latest
rejects "Service type" --set service.type=LoadBalancer
rejects "load balancer class" --set service.loadBalancerClass=kubernetes.io/unmanaged
rejects "tunnel port other than 6081" --set ports.tunnel=7000
rejects "health port 0" --set ports.health=0
rejects "health port out of range" --set ports.health=70000
rejects "gwlbtun port set directly" --set gwlbtun.config.port=6081
rejects "old podAntiAffinity key" --set podAntiAffinity.type=hard

((failures == 0)) || { echo "$failures check(s) failed"; exit 1; }
echo "all chart checks passed"
