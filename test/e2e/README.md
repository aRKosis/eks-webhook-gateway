# Local end-to-end tests (milestone M5)

Not implemented yet. See `docs/roadmap.md` M5.

Plan: run real gwlbtun and our `hook` across three network namespaces on one Linux host, with a Go
port of gwlbtun's fake-GWLB GENEVE sender (`tests/lib/geneve.py` upstream, MIT-0) standing in for
AWS. Tests in this directory use the `e2e` build tag and need root.
