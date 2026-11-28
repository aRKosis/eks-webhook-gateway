# eks-webhook-gateway

![Version: 0.1.0](https://img.shields.io/badge/Version-0.1.0-informational?style=flat-square) ![Type: application](https://img.shields.io/badge/Type-application-informational?style=flat-square) ![AppVersion: 0.1.0](https://img.shields.io/badge/AppVersion-0.1.0-informational?style=flat-square)

Lets the EKS control plane reach admission webhooks on a Cilium overlay, through an AWS Gateway Load Balancer.

Based on the design by Jean-Francois Nadeau; see the project's [CREDITS.md](../../CREDITS.md).

## Install

```sh
helm install eks-webhook-gateway charts/eks-webhook-gateway \
  --namespace eks-webhook-gateway --create-namespace \
  --set 'podCIDRs={10.35.0.0/16}'
```

Then register the gateways with your Gateway Load Balancer through a `TargetGroupBinding`:
[docs/targetgroupbinding.md](../../docs/targetgroupbinding.md).

## Choosing `kind`

- `Deployment` runs `replicas` gateways, one per node while `defaultAffinities` is on.
- `DaemonSet` runs one gateway on every node that `nodeSelector` and `affinity` allow.

Gateways use the host network, so at most one fits on a node either way.

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| affinity | object | `{}` | Pod affinity, merged with `defaultAffinities`. |
| defaultAffinities.enabled | bool | `true` | Keep gateways off EKS Hybrid Nodes, which the load balancer can't reach, and one per node. Merged with `affinity`: the hybrid exclusion is added to each of your required node terms. |
| fullnameOverride | string | `""` | Override the full resource name. |
| fwmark | string | `"0x40"` | Mark on tunnel connections and their replies, decimal or hex. Must not collide with Cilium's marks (0xf00). |
| image.pullPolicy | string | `"IfNotPresent"` | Image pull policy. |
| image.repository | string | `"eks-webhook-gateway"` | Image repository. No image is published yet; build it with `make image`. |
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
| terminationGracePeriodSeconds | int | `30` | Time allowed to remove tunnel rules on shutdown. |
| tolerations | list | `[]` | Tolerations. |
| updateStrategy | object | `RollingUpdate` replacing one gateway at a time | Update strategy. |

