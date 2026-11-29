# Working in this repo

eks-webhook-gateway lets the EKS control plane reach admission webhooks on the overlay network
of any BYOCNI cluster, by routing through an AWS Gateway Load Balancer. It is a Go implementation of a design
by Jean-Francois Nadeau. Read [docs/architecture.md](docs/architecture.md) for how it works and
[docs/roadmap.md](docs/roadmap.md) for what comes next.

## Picking up work

Take the next step in the roadmap unless asked for something else. Each step says how to tell
it is done. If a step needs a design choice the architecture doc lists as open, propose the
choice and wait for an answer before building on it.

## Style

The maintainer reads everything here and wants it short.

- Write plain, terse code and prose. Prefer deleting to explaining.
- Comments are hints: one line on why, never a restatement of the code. If something needs a
  paragraph, open a GitHub issue and link it from a one-line comment.
- Add code only when a roadmap step needs it. No stubs, placeholder packages or speculative
  options. An interface earns its place when something calls it.
- Docs describe what exists. Plans belong in the roadmap.

## Testing

Write the failing test first, then the code.

- `make all` runs the format check, vet, unit tests and build. Unit tests need no root,
  network or AWS. Put side effects behind a small interface and fake it by hand in the test.
- Code that touches the kernel is tested in a network namespace the test creates and throws
  away, never the host's.
- CI (`.github/workflows`) pins every action to a commit and gives each job only the
  permissions it needs. Pull requests run only `make all`. Keep it that way.
- `make lint` runs golangci-lint (`.golangci.yml`), actionlint and shellcheck; `make vuln`
  runs govulncheck. CI runs both on pushes, and `security.yml` scans the code and the image
  weekly.
- `make chart-test` lints and tests the Helm chart. After changing `values.yaml`, run
  `make chart-docs` to regenerate the chart's README, and keep `values.schema.json` in step.
- `make dev-up && make dev-verify` checks the whole system on a local cluster
  ([dev/README.md](dev/README.md)). It deploys the gateway, and the pod-network webhook must
  be reachable through it: that is the acceptance test. Don't change what it expects in order
  to pass it.

## Conventions

- Standard library first. A new dependency needs a reason in the commit message.
- Program the kernel through netlink and nftables libraries, not by running `ip` or `iptables`.
- The binary never adds routes that steer traffic to the gateway. On AWS that is a VPC route; in
  the dev cluster it is `dev/route.sh`. The gateway's only routing is a private table for its
  own marked replies.
- Configuration comes from `EWG_*` environment variables in `internal/config`.
- gwlbtun's own options live in its configuration file, the chart's `gwlbtun.config`, which
  follows the `OPTIONS` table in `GwlbtunConfig.cpp` at the pinned gwlbtun commit. The gateway
  owns `cmdnew`, `cmddel` and `interface`; never let a user value reach them. The health port
  is `ports.health`. When bumping gwlbtun, recheck that table.
- Log with `log/slog` to stderr. gwlbtun hides hook output unless the hook fails, so the hook
  must report its own errors clearly.
- IPv4 only for now.

## Things that are easy to get wrong

- The gateway must start without any admission webhook, since it is what makes them reachable.
- The gateway never calls AWS. A user-made `TargetGroupBinding` registers it
  ([docs/targetgroupbinding.md](docs/targetgroupbinding.md)), which is why it runs on the host
  network. Its rules share the node with the CNI: keep them in our own table and mark bit.
- gwlbtun can repeat a CREATE hook after a restart, so setup and teardown must be safe to rerun.
- GWLB always sends GENEVE to UDP 6081. The CNI's overlay must not use it (Cilium: VXLAN).
- Don't assume a CNI in the gateway. The dev cluster uses Cilium, but that is a test choice.
- gwlbtun runs hooks through `/bin/sh`, so the image needs a shell.
- Gateway pods belong on EC2 nodes, not hybrid nodes.

## Credit

- Credit Jean-Francois Nadeau wherever the design is described. Link to the article; don't copy
  its text, diagrams or scripts, which are all rights reserved.
- Code ported from gwlbtun (MIT-0) keeps a header naming its source and Amazon's copyright.
