# syntax=docker/dockerfile:1
# eks-webhook-gateway plus gwlbtun (MIT-0), built from a pinned commit.

ARG GO_VERSION=1.27
ARG DEBIAN_RELEASE=trixie
# Bump together; the build fails if the tag no longer points at the commit.
ARG GWLBTUN_REF=v3.3
ARG GWLBTUN_COMMIT=fe06d56a4fef40899aa5351f71559a46d52bbb8a

FROM debian:${DEBIAN_RELEASE} AS gwlbtun
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates cmake g++ git make \
 && rm -rf /var/lib/apt/lists/*
ARG GWLBTUN_REF
ARG GWLBTUN_COMMIT
RUN git clone --depth 1 --branch "${GWLBTUN_REF}" \
      https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler.git /src \
 && test "$(git -C /src rev-parse HEAD)" = "${GWLBTUN_COMMIT}"
WORKDIR /src
RUN cmake -DCMAKE_BUILD_TYPE=Release . && make -j"$(nproc)" \
 && mkdir -p /out/doc \
 && cp gwlbtun /out/ \
 && cp LICENSE NOTICE /out/doc/ \
 && cp third_party/boost/LICENSE_1_0.txt /out/doc/boost-LICENSE_1_0.txt \
 && cp third_party/json/LICENSE.MIT /out/doc/nlohmann-json-LICENSE.MIT \
 && cp third_party/libyaml/License /out/doc/libyaml-License

FROM golang:${GO_VERSION}-${DEBIAN_RELEASE} AS build
WORKDIR /src
COPY go.* ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/eks-webhook-gateway ./cmd/eks-webhook-gateway

# gwlbtun needs libstdc++, and /bin/sh to run its hooks.
FROM debian:${DEBIAN_RELEASE}-slim AS runtime
RUN apt-get update \
 && apt-get install -y --no-install-recommends libstdc++6 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=gwlbtun /out/gwlbtun /usr/local/bin/gwlbtun
COPY --from=gwlbtun /out/doc/ /usr/share/doc/gwlbtun/
COPY --from=build /out/eks-webhook-gateway /usr/local/bin/eks-webhook-gateway
COPY CREDITS.md LICENSE /usr/share/doc/eks-webhook-gateway/
EXPOSE 6081/udp 6081/tcp
ENTRYPOINT ["/usr/local/bin/eks-webhook-gateway"]

# Troubleshooting image: docker build --target debug
FROM runtime AS debug
RUN apt-get update \
 && apt-get install -y --no-install-recommends iproute2 nftables tcpdump procps curl \
 && rm -rf /var/lib/apt/lists/*

FROM runtime
