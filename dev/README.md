# Local EKS-like cluster

Reproduces the EKS + Cilium overlay webhook problem on one Linux machine, with no AWS account.

```sh
make dev-up       # 3-5 minutes the first time
make dev-verify   # the pod-network webhook is expected to fail for now
make dev-down
```

`WITH_CERT_MANAGER=1 make dev-up` also installs cert-manager as a real-world webhook.

Needs docker, kind, kubectl, helm, openssl and jq, and raised inotify limits:

```sh
sudo sysctl -w fs.inotify.max_user_instances=512 fs.inotify.max_user_watches=524288
```

The cluster is `ewg` (context `kind-ewg`) on its own docker network, `ewg-vpc`.

## What stands in for what

| AWS | Here |
|---|---|
| VPC | docker network `ewg-vpc`, `10.251.0.0/16` |
| EKS control plane | kind control-plane node with no Cilium, so no path into the overlay |
| Control plane calls webhooks at pod IPs | `kube-apiserver --enable-aggregator-routing` |
| VPC route table has no route to pods | `unreachable 10.35.0.0/16` route on the control-plane node |
| EC2 nodes | two workers labelled `eks.amazonaws.com/compute-type=ec2` |
| Hybrid node | one worker labelled `eks.amazonaws.com/compute-type=hybrid` |
| Cilium overlay | Cilium with VXLAN and kube-proxy replacement, pods in `10.35.0.0/16` |
| Gateway Load Balancer, ELB API | not yet; see the [roadmap](../docs/roadmap.md) |

## Test webhooks

`test/webhook` is deployed twice:

- `podnet` runs on the overlay, on the hybrid node. This is the case the gateway must fix.
- `hostnet` runs on the host network. It is the control: if it fails, the cluster is broken.

They only see ConfigMaps in namespace `ewg-test` labelled `ewg.dev/via=podnet` or
`ewg.dev/via=hostnet`, so they can't block anything else.

- The mutating webhook adds the annotation `ewg.dev/mutated-by`.
- The validating webhook rejects objects labelled `ewg.dev/deny=true`.
- Each response warns `reached from <ip>`, which shows whether the call came through the gateway.

```sh
kubectl --context kind-ewg -n ewg-test create --dry-run=server -o yaml -f - <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata: {generateName: try-, labels: {ewg.dev/via: hostnet}}
EOF
```

## Limits

- The hybrid node shares the VPC network. A real one sits behind a router.
- The control plane still shows up in `kubectl get nodes`, as NotReady.
- Calls to pods fail fast with "no route to host". On AWS they time out. Swap the route for
  `blackhole` on the control-plane node to see timeouts.
- Cilium in kind shares the host kernel, so run one such cluster per host.
