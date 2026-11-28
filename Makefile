IMAGE   ?= eks-webhook-gateway
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GO      ?= go

.PHONY: all test test-integration test-e2e vet fmt lint build image image-debug clean \
        dev-up dev-down dev-verify dev-webhooks

all: fmt vet test build

## Unit tests: no root, no network, no AWS. Must always pass.
test:
	$(GO) test -race -count=1 ./...

## Netns-based tests for netlink/nftables code. Needs root (or CAP_NET_ADMIN).
## Each test creates its own throwaway network namespace.
test-integration:
	$(GO) test -c -tags integration -o bin/ ./internal/... && \
	for t in bin/*.test; do sudo $$t -test.v -test.count=1 || exit 1; done

## Local end-to-end: real gwlbtun + fake GWLB GENEVE sender across netns (milestone M5).
test-e2e: image
	$(GO) test -tags e2e -count=1 -v ./test/e2e/...

vet:
	$(GO) vet ./...
	$(GO) vet -tags integration ./...

fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

lint:
	golangci-lint run ./...

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/eks-webhook-gateway ./cmd/eks-webhook-gateway

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) .

image-debug:
	docker build --build-arg VERSION=$(VERSION) --target debug -t $(IMAGE):$(VERSION)-debug .

clean:
	rm -rf bin/

## Local EKS-like environment (kind + Cilium overlay + test webhooks). See dev/README.md.
dev-up:
	dev/up.sh

dev-down:
	dev/down.sh

dev-verify:
	dev/verify.sh

dev-webhooks:
	dev/webhooks.sh
