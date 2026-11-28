# syntax=docker/dockerfile:1
#
# Image = eks-webhook-gateway (Go, static) + gwlbtun (C++, built from a pinned tag).
#
# gwlbtun: https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler (MIT-0)
# Its license and NOTICE, plus its vendored third-party licenses, are copied into
# /usr/share/doc/gwlbtun/. See docs/adr/0003-container-image.md for base image choices.

ARG GO_VERSION=1.27
ARG DEBIAN_RELEASE=trixie

# Bump both together. The commit check makes a moved/retagged ref fail the build.
ARG GWLBTUN_REF=v3.3
ARG GWLBTUN_COMMIT=fe06d56a4fef40899aa5351f71559a46d52bbb8a

########## gwlbtun ##########
FROM debian:${DEBIAN_RELEASE} AS gwlbtun-build
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates cmake g++ git make \
 && rm -rf /var/lib/apt/lists/*
ARG GWLBTUN_REF
ARG GWLBTUN_COMMIT
RUN git clone --depth 1 --branch "${GWLBTUN_REF}" \
      https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler.git /src \
 && test "$(git -C /src rev-parse HEAD)" = "${GWLBTUN_COMMIT}"
WORKDIR /src
# Boost, libyaml and nlohmann/json are vendored under third_party/ as of v3.3,
# so no extra downloads are needed (unlike older releases).
RUN cmake -DCMAKE_BUILD_TYPE=Release . && make -j"$(nproc)" \
 && mkdir -p /out/doc \
 && cp gwlbtun /out/gwlbtun \
 && cp LICENSE /out/doc/LICENSE \
 && cp NOTICE /out/doc/NOTICE \
 && cp third_party/boost/LICENSE_1_0.txt /out/doc/boost-LICENSE_1_0.txt \
 && cp third_party/json/LICENSE.MIT /out/doc/nlohmann-json-LICENSE.MIT \
 && cp third_party/libyaml/License /out/doc/libyaml-License

########## eks-webhook-gateway ##########
FROM golang:${GO_VERSION}-${DEBIAN_RELEASE} AS go-build
WORKDIR /src
COPY go.* ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/eks-webhook-gateway ./cmd/eks-webhook-gateway

########## runtime ##########
# Needs: glibc + libstdc++ for gwlbtun, and /bin/sh because gwlbtun runs its
# -c/-r hooks via posix_spawn("/bin/sh", ...). That rules out distroless/static.
FROM debian:${DEBIAN_RELEASE}-slim AS runtime
RUN apt-get update \
 && apt-get install -y --no-install-recommends libstdc++6 \
 && rm -rf /var/lib/apt/lists/*
COPY --from=gwlbtun-build /out/gwlbtun /usr/local/bin/gwlbtun
COPY --from=gwlbtun-build /out/doc/ /usr/share/doc/gwlbtun/
COPY --from=go-build /out/eks-webhook-gateway /usr/local/bin/eks-webhook-gateway
COPY CREDITS.md /usr/share/doc/eks-webhook-gateway/CREDITS.md
# GENEVE from GWLB (UDP) and gwlbtun's health check (TCP).
EXPOSE 6081/udp 6081/tcp
ENTRYPOINT ["/usr/local/bin/eks-webhook-gateway"]
CMD ["run"]

########## debug ##########
# `docker build --target debug` for lab troubleshooting; never the default.
FROM runtime AS debug
RUN apt-get update \
 && apt-get install -y --no-install-recommends iproute2 nftables tcpdump procps curl \
 && rm -rf /var/lib/apt/lists/*

# Keep `runtime` the default target.
FROM runtime
