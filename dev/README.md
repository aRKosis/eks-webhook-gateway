# Local EKS-like environment

Reproduces the network conditions of EKS + Cilium overlay on one Linux machine. There's no AWS
account, no EKS cluster and nothing to bill. Use it to see the webhook problem, and (once the
gateway and fake GWLB exist) to test the fix end to end.

```sh
dev/up.sh                       # ~3-5 min the first time (image pulls)
WITH_CERT_MANAGER=1 dev/up.sh   # also install cert-manager as a real-world webhook
dev/verify.sh                   # checks; pod-network webhooks are expected to FAIL today
dev/down.sh                     # delete everything
```

Requirements: Linux, docker, kind (≥ 0.27), kubectl, helm, openssl. Roughly 4 GB RAM free.
Host inotify limits must be raised for four kind nodes (`up.sh` checks and prints the command):
`sudo sysctl -w fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288`.
It uses its own kind cluster (`ewg`, context `kind-ewg`) and docker network (`ewg-vpc`), so it
doesn't touch other kind clusters.

## What maps to what

| AWS / EKS | Local stand-in | How it is enforced |
|---|---|---|
| VPC (`10.251.0.0/16` in the blog) | docker network `ewg-vpc`, `10.251.0.0/16` | node IPs come from it |
| EKS managed control plane (ENIs in the VPC, not a node, no CNI) | kind `control-plane` node | tainted `NoSchedule`; Cilium affinity keeps **every** Cilium pod off it, so it has no overlay routes |
| Control plane dials webhook pod IPs | `kube-apiserver --enable-aggregator-routing=true` | API server dials Service **endpoints**, not ClusterIPs |
| VPC route table has no route for the pod CIDR | `ip route unreachable 10.35.0.0/16` in the control-plane container | set by `up.sh`. The fake GWLB endpoint will replace it (see below) |
| EC2 worker nodes | kind workers labelled `eks.amazonaws.com/compute-type=ec2`, zones `local-1a/1b` | |
| EKS Hybrid Node | kind worker labelled `eks.amazonaws.com/compute-type=hybrid` | **same L2 network** for now (see limitations) |
| Cilium cluster-pool overlay (`10.35.0.0/16`), VXLAN, KPR | same, Cilium 1.20 via Helm (`cilium-values.yaml`) | |
| Admission webhooks on the overlay (cert-manager, Kyverno, LBC...) | `podnet` test webhook on the "hybrid" node; optional real cert-manager | |
| Control: something the control plane *can* reach | `hostnet` test webhook (hostNetwork on an EC2 worker) | |
| Gateway Load Balancer + endpoint | **not yet**: fake GWLB container (roadmap M5) | |
| ELBv2 API (RegisterTargets...) | **not yet**: moto server (roadmap M6) | |

## The test webhooks

`test/webhook` is one small Go binary (stdlib only, unit tested) deployed twice:

- `podnet`: an ordinary pod on the overlay, pinned to the hybrid node. **The subject.**
- `hostnet`: `hostNetwork: true` on an EC2 worker. **The control.** If this fails, the environment is
  broken, not the pod network.

They only intercept ConfigMaps in namespace `ewg-test` labelled `ewg.dev/via=podnet|hostnet`, with
`failurePolicy: Fail` and a 3s timeout. A broken webhook can't wedge the rest of the cluster.

- Mutating: adds annotation `ewg.dev/mutated-by=<server>/<pod>`.
- Validating: denies objects labelled `ewg.dev/deny=true` with `denied by <server>/<pod>`.
- Every response carries a warning `ewg-test-webhook <server> reached from <source-ip>`, which kubectl
  prints. Today the hostnet source is the control-plane IP. Once the gateway is in place, the podnet
  source should be the **gateway pod's IP** (masquerade working).

Try it by hand:

```sh
kubectl --context kind-ewg -n ewg-test create --dry-run=server -o yaml -f - <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata: {generateName: try-, labels: {ewg.dev/via: hostnet}}
EOF
```

## Where the gateway plugs in (roadmap M5/M6)

```
control-plane container            ewg-vpc docker network                  workers
  ip route 10.35/16 via FAKE  ──▶  fake-gwlb container (Go)  ──GENEVE/UDP 6081──▶  gateway pod (hostPort 6081)
                                    • TUN for pod-CIDR traffic                       gwlbtun + eks-webhook-gateway hook
                                    • GENEVE + GWLB TLVs (endpoint id, flow cookie)  masquerade -> Cilium VXLAN -> webhook
                                    • targets from moto's ELBv2 DescribeTargetHealth
                                    • health checks TCP 6081 like GWLB
```

Swapping `unreachable` for `via <fake-gwlb-ip>` in the control-plane container is the local version
of "add a route for the pod CIDR to the GWLB endpoint" in the VPC route table. After that,
`EXPECT_PODNET=reachable dev/verify.sh` is the acceptance test.

## Limitations (honest list)

- **Hybrid node on the same L2.** Real hybrid nodes sit behind a router/VPN with their own CIDR.
  A routed `onprem` network with a router container is a planned improvement (roadmap).
- **The control plane is still a Node object.** EKS's isn't. The taint and affinity make it inert, but
  `kubectl get nodes` shows it (NotReady, as it has no CNI). Using k3s `--disable-agent` would remove
  it, but k3s's egress-selector would have to be disabled so it doesn't tunnel webhook traffic the way
  Konnectivity does. Kind was chosen because it is the best-tested Cilium path.
- **Failure mode differs.** The `unreachable` route fails fast (`no route to host`). On AWS the same
  call usually times out. Use `ip route replace blackhole ...` instead to see silent drops.
- **Cilium in kind** shares the host kernel. Per-host settings (sysctls, BPF maps) are shared with
  other clusters, so keep one Cilium kind cluster per host.
