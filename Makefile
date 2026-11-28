IMAGE   ?= eks-webhook-gateway
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: all fmt vet test test-integration build image image-debug clean dev-up dev-down dev-verify dev-webhooks dev-gateway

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
