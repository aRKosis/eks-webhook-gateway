# eks-webhook-gateway

![Version: 0.1.0-alpha.1](https://img.shields.io/badge/Version-0.1.0--alpha.1-informational?style=flat-square) ![Type: application](https://img.shields.io/badge/Type-application-informational?style=flat-square) ![AppVersion: 0.1.0-alpha.1](https://img.shields.io/badge/AppVersion-0.1.0--alpha.1-informational?style=flat-square)

Lets the EKS control plane reach admission webhooks on a BYOCNI overlay, through an AWS Gateway Load Balancer.

Based on the design by Jean-Francois Nadeau; see the project's [CREDITS.md](../../CREDITS.md).

## Install

```sh
helm install eks-webhook-gateway oci://ghcr.io/arkosis/charts/eks-webhook-gateway \
  --version 0.1.0-alpha.1 \
  --namespace eks-webhook-gateway --create-namespace \
  --set 'podCIDRs={10.35.0.0/16}'
```

Then register the gateways with your Gateway Load Balancer through a `TargetGroupBinding`:
[docs/targetgroupbinding.md](../../docs/targetgroupbinding.md).

## Choosing `kind`

- `Deployment` runs `replicas` gateways, one per node while `defaultAffinities` is on.
- `DaemonSet` runs one gateway on every node that `nodeSelector` and `affinity` allow.

Gateways use the host network, so at most one fits on a node either way.

## Configuring gwlbtun

`gwlbtun.config` becomes gwlbtun's configuration file, mounted from a ConfigMap. Its keys and
defaults follow the `OPTIONS` table in [`GwlbtunConfig.cpp`](https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler/blob/fe06d56a4fef40899aa5351f71559a46d52bbb8a/GwlbtunConfig.cpp)
at the commit the image is built from. An option left unset keeps gwlbtun's default.

The gateway owns some options, so neither the chart nor the gateway accepts them:

- `cmdnew` and `cmddel`: they run commands as root, and the gateway sets its own hook.
- `interface`: the gateway receives GENEVE on all interfaces.
- `port`: set by `ports.health`.
- `config`, `show-config` and `help`: command-line only.

## Ports

| Value | Protocol | Default | Use |
|---|---|---|---|
| `ports.tunnel` | UDP | 6081 | GENEVE from the load balancer. Fixed by gwlbtun and the load balancer. |
| `ports.health` | TCP | 6081 | gwlbtun's health check. Must match the target group's health check port. |

Both are on the container and the Service. A `TargetGroupBinding` references the tunnel port.

## The Service

A `ClusterIP` Service, for a `TargetGroupBinding` to reference. The binding registers the
Service's endpoints, which are node IPs because the gateway uses the host network, so no
load balancer type or node ports are needed.

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{}` | Pod affinity, merged with `defaultAffinities`. |
| defaultAffinities.enabled | bool | `true` | Keep gateways off EKS Hybrid Nodes, which the load balancer can't reach, and one per node. Merged with `affinity`: the hybrid exclusion is added to each of your required node terms. |
| fullnameOverride | string | `""` | Override the full resource name. |
| fwmark | string | `"0x40"` | Mark on tunnel connections and their replies, decimal or hex. Must not collide with the CNI's marks (Cilium uses 0xf00). |
| gwlbtun.config.busypoll | int | `0` | Busy-poll time per receive, in microseconds; `0` turns it off (`busyPollUsec`). |
| gwlbtun.config.idle | int | `350` | Idle timeout for TCP flows, in seconds (`tcpCacheTimeout`). Keep it equal to the load balancer's TCP idle timeout. |
| gwlbtun.config.json | bool | `false` | Report health check details as JSON (`jsonHealth`). |
| gwlbtun.config.logging | string | `info` everywhere | Log levels by section, for example `all=debug` or `core=info,geneve=debug` (`logging`). |
| gwlbtun.config.rcvbuf | int | `128` | Receive buffer per UDP socket, in MB (`rcvBufSizeMB`). Needs `net.core.rmem_max` at least this large. |
| gwlbtun.config.reserve | list | `16384,16384,1024,1024,1024,1024` | Flow cache sizes, as `v4TCP,v4UDP,v4Other,v6TCP,v6UDP,v6Other`; prefix one with `vpce-<id>:` for that endpoint (`defaultReserve`, `perEndpointReserve`). |
| gwlbtun.config.simple | bool | `false` | Answer health checks with only a status code (clears `detailedHealth`). |
| gwlbtun.config.sndbuf | int | `16` | Send buffer per return socket, in MB (`sndBufSizeMB`). |
| gwlbtun.config.timeout | int | `0` | Seconds without traffic before an endpoint's tunnel is removed; `0` never removes it (`tunnelTimeout`). |
| gwlbtun.config.tunaffinity | string | unpinned | CPUs for the tunnel threads; takes precedence over `tunthreads` (`tunThreads`). |
| gwlbtun.config.tunthreads | int | one per core | Number of tunnel threads (`tunThreads`). |
| gwlbtun.config.udpaffinity | string | `nearest`: each thread pinned near its receive queue | CPUs for the UDP receiver threads, for example `1-2,4`; takes precedence over `udpthreads` (`udpPlan`). |
| gwlbtun.config.udpthreads | int | one per network receive queue | Number of UDP receiver threads (`udpPlan`). |
| image.pullPolicy | string | `"IfNotPresent"` | Image pull policy. |
| image.registry | string | `"ghcr.io"` | Image registry. Leave empty for an image already on the nodes. |
| image.repository | string | `"arkosis/eks-webhook-gateway"` | Image repository. |
| image.tag | string | the chart's `appVersion` | Image tag. |
| imagePullSecrets | list | `[]` | Secrets for pulling the image. |
| kind | string | `"Deployment"` | Workload type: `Deployment` (a fixed number of gateways) or `DaemonSet` (one per matching node). |
| nameOverride | string | `""` | Override the chart name. |
| nodeSelector | object | `{}` | Node selector, for example to pick the nodes a `DaemonSet` runs on. |
| podAnnotations | object | `{}` | Pod annotations. |
| podCIDRs | list | `[]` | Overlay pod CIDRs. Required: the only destinations tunnel traffic may reach. |
| podDisruptionBudget.enabled | bool | `true` | Create a PodDisruptionBudget. `Deployment` only. |
| podDisruptionBudget.maxUnavailable | int | `1` | Gateways that may be down at once. |
| podLabels | object | `{}` | Extra pod labels. |
| podSecurityContext | object | `{}` | Pod security context. |
| ports.health | int | `6081` | gwlbtun's health check, over TCP. Must match the target group's health check port. |
| ports.tunnel | int | `6081` | GENEVE from the load balancer, over UDP. Fixed: gwlbtun and the load balancer both use 6081. |
| priorityClassName | string | `"system-cluster-critical"` | Priority class. Webhooks depend on the gateway, so consider `system-cluster-critical`. |
| replicas | int | `2` | Number of gateways. `Deployment` only. |
| resources | object | `{}` | Container resources. |
| routeTable | int | `100` | Private routing table for the gateway's own replies to the load balancer. The node's main table is never touched. |
| securityContext | object | `{"privileged":true}` | Container security context. The gateway sets sysctls and needs `privileged`. |
| service.annotations | object | `{}` | Service annotations. |
| service.enabled | bool | `true` | Create a Service for the gateway pods. A `TargetGroupBinding` needs one; see docs/targetgroupbinding.md. |
| serviceAccount.annotations | object | `{}` | Service account annotations, for example an IAM role. |
| serviceAccount.automount | bool | `false` | Mount the service account token. The gateway doesn't use the Kubernetes API. |
| serviceAccount.create | bool | `true` | Create a service account. |
| serviceAccount.name | string | the full resource name if `create` is true, else `default` | Service account name. |
| sourceCIDRs | list | `[]` | Source CIDRs tunnel traffic may come from, normally the subnets of the control plane's network interfaces. Empty allows any source the VPC routes to the gateway. |
| terminationGracePeriodSeconds | int | `30` | Time allowed to remove tunnel rules on shutdown. |
| tolerations | list | `[{"effect":"NoSchedule","operator":"Exists"}]` | Tolerations. |
| updateStrategy | object | `RollingUpdate` replacing one gateway at a time | Update strategy. |

