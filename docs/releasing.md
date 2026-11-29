# Releasing

1. Set `version` and `appVersion` in `charts/eks-webhook-gateway/Chart.yaml` to the new version,
   for example `0.1.0-alpha.2`. Run `make chart-docs` and commit.
2. Tag and push: `git tag v0.1.0-alpha.2 && git push origin v0.1.0-alpha.2`.

The `publish` workflow then:

- checks the tag is `v` plus the chart's version (`make check-version`),
- pushes the image `ghcr.io/arkosis/eks-webhook-gateway:<version>` for amd64 and arm64,
- pushes the chart to `oci://ghcr.io/arkosis/charts/eks-webhook-gateway`,
- creates a GitHub release with the binaries, the chart and `checksums.txt`. A version with a
  `-` (such as `-alpha.1`) is marked as a pre-release.

Every artifact carries a signed build provenance attestation. Check one with
`gh attestation verify <file> --repo aRKosis/eks-webhook-gateway`, or
`gh attestation verify oci://ghcr.io/arkosis/eks-webhook-gateway:<version> --repo aRKosis/eks-webhook-gateway`.

Only the repository owner can publish. `make dist VERSION=<version>` builds the release files
locally, in `dist/`, without publishing anything.
