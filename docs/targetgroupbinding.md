# Registering the gateway with a TargetGroupBinding

The gateway never calls AWS. The [AWS Load Balancer Controller](https://kubernetes-sigs.github.io/aws-load-balancer-controller/latest/guide/targetgroupbinding/targetgroupbinding/)
keeps the Gateway Load Balancer's target group in step with the gateway pods, through a
`TargetGroupBinding` you create.

> Not yet run against AWS. The dev cluster proves the gateway works on the host network, but
> it has no AWS API, so the binding itself is untested here.

## What you need

- **Load Balancer Controller v3.7.0 or later.** Earlier versions reject GENEVE target groups.
- **The controller on the host network** (`--set hostNetwork=true` in its Helm chart). Creating a
  `TargetGroupBinding` goes through the controller's own webhook, and the control plane can't
  reach webhooks on the overlay until the gateway is registered. Allow TCP 9443 from the
  control plane to the nodes.
- **A Gateway Load Balancer and target group, made outside Kubernetes.** The target group uses
  protocol GENEVE, port 6081, target type `ip`, and a TCP health check on port 6081 (the
  chart's `ports.health`).
- **The load balancer enabled in every zone that runs a gateway.** Targets in other zones stay
  `unused`.
- **Gateway pods with `hostNetwork: true`.** The controller registers pod IPs, and only the
  node's IP is reachable from the VPC.

## The Service

The binding finds the gateway pods through a Service. The [Helm chart](../charts/eks-webhook-gateway)
creates one named after the release, a `ClusterIP` Service whose endpoints are the gateways'
node IPs, with the tunnel port (6081/UDP) and the health port
(6081/TCP by default). Installed as below, it is
`eks-webhook-gateway` in namespace `eks-webhook-gateway`:

```sh
helm install eks-webhook-gateway oci://ghcr.io/arkosis/charts/eks-webhook-gateway --version <version> \
  --namespace eks-webhook-gateway --create-namespace \
  --set 'podCIDRs={10.35.0.0/16}'
```

## The binding

```yaml
apiVersion: elbv2.k8s.aws/v1beta1
kind: TargetGroupBinding
metadata:
  name: eks-webhook-gateway
  namespace: eks-webhook-gateway
spec:
  targetGroupARN: <GENEVE target group ARN>
  targetType: ip
  serviceRef:
    name: eks-webhook-gateway
    port: tunnel # by name: the health port can share the number
  networking:
    ingress:
      - from:
          - ipBlock:
              cidr: <Gateway Load Balancer subnet CIDR>
        ports:
          - protocol: UDP # GENEVE
            port: 6081
          - protocol: TCP # health check, the chart's ports.health
            port: 6081
```

`networking` lets the controller open the node security group for you. Leave it out if you
manage those rules yourself.

## Check it

```sh
kubectl -n eks-webhook-gateway get targetgroupbinding
aws elbv2 describe-target-health --target-group-arn <GENEVE target group ARN>
```

Each gateway's node IP should be listed on port 6081 and turn `healthy`.
