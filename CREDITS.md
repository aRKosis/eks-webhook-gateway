# Credits

## Original design inspiration: Jean-Francois Nadeau

This project is a Go implementation of the approach described by **Jean-Francois Nadeau**
in the article:

> **EKS: Cilium as the only CNI driver with simplified hybrid nodes and admission webhooks routing**
> Jean-Francois Nadeau, *ITNEXT*, first published 2025-02-20 (updated 2026-01-19)
> <https://itnext.io/eks-cilium-as-the-only-cni-driver-with-simplified-hybrid-nodes-and-admission-webhooks-routing-1f351d11f9dd>
> Author profile: <https://medium.com/@the.jfnadeau>

The key idea comes from that article: run the AWS GWLB tunnel handler as a pod that registers
as a Gateway Load Balancer target, so the EKS control plane can reach the Cilium overlay pod
network (and therefore admission webhooks) without BGP, static routes, or changes to every
webhook deployment. The architecture, the policy-routing and masquerade scheme, and the
Cilium settings this project starts from are all the author's work. We have only turned
their lab manifests and shell helpers into a tested Go program.

The article is published under "All rights reserved". This repository does **not** copy its
text, diagrams or scripts. It re-implements the described behaviour and links to the original.
Please read the article. It is the best explanation of *why* this works.

## gwlbtun: AWS Gateway Load Balancer Tunnel Handler

The container image builds and ships **gwlbtun** unmodified:

- <https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler>
- Copyright Amazon.com, Inc. or its affiliates. Licensed **MIT-0**.
- Vendored dependencies shipped in the binary: Boost (BSL-1.0), nlohmann/json (MIT), libyaml (MIT).
- License files are installed in the image under `/usr/share/doc/gwlbtun/`.

The planned fake GWLB (see the roadmap) will port gwlbtun's GENEVE/GWLB test sender
(`tests/lib/geneve.py`, MIT-0) to Go. Ported files must keep an attribution header.

## Further references

- AWS blog: *How to integrate Linux instances with AWS Gateway Load Balancer*:
  <https://aws.amazon.com/blogs/networking-and-content-delivery/how-to-integrate-linux-instances-with-aws-gateway-load-balancer/>
- Cilium installation docs (EKS webhook caveats): <https://docs.cilium.io/en/latest/installation/k8s-install-helm/>
- Kubernetes Konnectivity: <https://kubernetes.io/docs/tasks/extend-kubernetes/setup-konnectivity/>
- EKS roadmap issue requesting Konnectivity-style webhook proxying: <https://github.com/aws/containers-roadmap/issues/2227>
