IMAGE   ?= eks-webhook-gateway
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
HELM_DOCS = go run github.com/norwoodj/helm-docs/cmd/helm-docs@v1.14.2

.PHONY: all fmt vet test test-integration build image image-debug clean chart-docs chart-test dev-up dev-down dev-verify dev-webhooks dev-gateway dev-route

all: fmt vet test build

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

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
	rm -rf bin/

# Regenerate charts/*/README.md from values.yaml comments.
chart-docs:
	$(HELM_DOCS) --chart-search-root charts

# Lint and test the chart, and fail if its README needed regenerating.
chart-test:
	charts/test.sh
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
