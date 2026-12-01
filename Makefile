IMAGE   ?= eks-webhook-gateway
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
HELM_DOCS = go run github.com/norwoodj/helm-docs/cmd/helm-docs@v1.14.2
GOLANGCI_LINT = go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 # and in golangci-lint.yml
GOVULNCHECK = go run golang.org/x/vuln/cmd/govulncheck@v1.10.0
ACTIONLINT  = go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
CHART     = charts/eks-webhook-gateway
ARCHES    = amd64 arm64

.PHONY: all fmt vet lint lint-go lint-scripts vuln test test-integration build image image-debug clean chart-docs chart-test check-version dist dev-up dev-down dev-verify dev-webhooks dev-gateway dev-route

all: fmt vet test build

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

# Needs shellcheck, and the network the first time.
lint: lint-go lint-scripts

# Settings in .golangci.yml.
lint-go:
	$(GOLANGCI_LINT) run

lint-scripts:
	$(ACTIONLINT)
	shellcheck -x -P SCRIPTDIR $(filter-out dev/env.sh,$(wildcard dev/*.sh)) dev/addons/*.sh

# Known vulnerabilities in code the binaries can reach.
vuln:
	$(GOVULNCHECK) ./...

test:
	go test -race -count=1 ./...

# Kernel-touching tests, as root in a throwaway container.
test-integration:
	docker run --rm --privileged -v "$(CURDIR)":/src -w /src \
		-v ewg-go-cache:/cache -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build \
		golang:1.27 go test -tags integration -count=1 ./...

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/eks-webhook-gateway ./cmd/eks-webhook-gateway

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) .

image-debug:
	docker build --build-arg VERSION=$(VERSION) --target debug -t $(IMAGE):$(VERSION)-debug .

clean:
	rm -rf bin/ dist/

# A release tag must be v<chart version>, and the chart's appVersion must equal its version.
check-version:
	@v=$$(sed -n 's/^version: *//p' $(CHART)/Chart.yaml); \
	a=$$(sed -n 's/^appVersion: *"\{0,1\}\([^"]*\)"\{0,1\}$$/\1/p' $(CHART)/Chart.yaml); \
	test "$(TAG)" = "v$$v" && test "$$v" = "$$a" || \
	{ echo "tag '$(TAG)' must be v$$v, and appVersion ($$a) must equal version ($$v)"; exit 1; }

# Release files in dist/: a tarball per platform, the packaged chart, and checksums.
dist:
	mkdir -p dist
	for arch in $(ARCHES); do \
		name=eks-webhook-gateway_$(VERSION)_linux_$$arch; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" \
			-o bin/$$arch/eks-webhook-gateway ./cmd/eks-webhook-gateway || exit 1; \
		tar -czf dist/$$name.tar.gz --transform "s|^|$$name/|" \
			-C bin/$$arch eks-webhook-gateway -C $(CURDIR) LICENSE CREDITS.md README.md || exit 1; \
	done
	helm package $(CHART) -d dist >/dev/null
	cd dist && sha256sum eks-webhook-gateway_$(VERSION)_linux_*.tar.gz eks-webhook-gateway-$(VERSION).tgz > checksums.txt

# Regenerate charts/*/README.md from values.yaml comments.
chart-docs:
	$(HELM_DOCS) --chart-search-root charts

# Lint the chart with each ci/ values file, and fail if its README needed regenerating.
chart-test:
	for f in $(CHART)/ci/*.yaml; do helm lint $(CHART) -f $$f || exit 1; done
	@before=$$(sha256sum charts/*/README.md); $(HELM_DOCS) --chart-search-root charts 2>/dev/null; \
	test "$$before" = "$$(sha256sum charts/*/README.md)" || { echo "chart README was stale and has been regenerated; commit it"; exit 1; }

# Local EKS-like cluster; see dev/README.md.
dev-up:
	dev/up.sh

dev-down:
	dev/down.sh

dev-verify:
	dev/verify.sh

dev-webhooks:
	dev/webhooks.sh

dev-gateway:
	dev/gateway.sh

dev-route:
	dev/route.sh
