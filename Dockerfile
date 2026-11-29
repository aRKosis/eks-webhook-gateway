# syntax=docker/dockerfile:1
# eks-webhook-gateway plus gwlbtun (MIT-0), built from a pinned commit.
# The final image is built from scratch and holds only what the two programs need at run time.

ARG GO_VERSION=1.27
ARG DEBIAN_RELEASE=trixie
# Bump together; the build fails if the tag no longer points at the commit.
ARG GWLBTUN_URL=https://github.com/aws-samples/aws-gateway-load-balancer-tunnel-handler.git
ARG GWLBTUN_REF=v3.3
ARG GWLBTUN_COMMIT=fe06d56a4fef40899aa5351f71559a46d52bbb8a

FROM debian:${DEBIAN_RELEASE} AS gwlbtun
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates cmake g++ git make \
 && rm -rf /var/lib/apt/lists/*
ARG GWLBTUN_REF
ARG GWLBTUN_COMMIT
ARG GWLBTUN_URL
RUN git clone --depth 1 --branch "${GWLBTUN_REF}" \
      "${GWLBTUN_URL}" /src \
 && test "$(git -C /src rev-parse HEAD)" = "${GWLBTUN_COMMIT}"
WORKDIR /src
RUN cmake -DCMAKE_BUILD_TYPE=Release . && make -j"$(nproc)" \
 && mkdir -p /out/doc \
 && cp gwlbtun /out/ \
 && cp LICENSE NOTICE /out/doc/ \
 && cp third_party/boost/LICENSE_1_0.txt /out/doc/boost-LICENSE_1_0.txt \
 && cp third_party/json/LICENSE.MIT /out/doc/nlohmann-json-LICENSE.MIT \
 && cp third_party/libyaml/License /out/doc/libyaml-License

# Go cross-compiles, so only gwlbtun is built under emulation for other platforms.
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-${DEBIAN_RELEASE} AS build
WORKDIR /src
COPY go.* ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
      go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/eks-webhook-gateway ./cmd/eks-webhook-gateway

# Gather the final image's files in /rootfs, then prove both programs start from it alone.
FROM gwlbtun AS rootfs
COPY --from=build /out/eks-webhook-gateway /rootfs/usr/local/bin/eks-webhook-gateway
COPY CREDITS.md LICENSE /rootfs/usr/share/doc/eks-webhook-gateway/
RUN set -eu; r=/rootfs; \
    install -D -m 0755 /out/gwlbtun "$r/usr/local/bin/gwlbtun"; \
    install -d "$r/usr/share/doc/gwlbtun" && cp /out/doc/* "$r/usr/share/doc/gwlbtun/"; \
    # gwlbtun runs its hooks with /bin/sh. dash is a plain POSIX shell with no built-in tools.
    install -D -m 0755 /bin/dash "$r/bin/sh"; \
    # Shared libraries of both, as the loader resolves them on this platform.
    for lib in $(for f in /out/gwlbtun /bin/dash; do ldd "$f"; done | grep -o '/[^ ]*' | sort -u); do \
      cp --parents -L "$lib" "$r"; \
    done; \
    for pkg in libc6 libstdc++6 libgcc-s1 dash; do \
      install -D -m 0644 "/usr/share/doc/$pkg/copyright" "$r/usr/share/doc/$pkg/copyright"; \
    done; \
    # Package records, laid out as distroless does, so image scanners see the copied libraries.
    # Scanners name the distribution from os-release (Grype) or debian_version (Trivy).
    install -d "$r/var/lib/dpkg/status.d" "$r/etc"; \
    for pkg in libc6 libstdc++6 libgcc-s1 dash; do \
      dpkg-query -s "$pkg" > "$r/var/lib/dpkg/status.d/$pkg"; \
    done; \
    cp -L /etc/os-release /etc/debian_version "$r/etc/"; \
    install -d -m 1777 "$r/tmp"; \
    chroot "$r" /bin/sh -c 'ulimit -S -n 1024 && /usr/local/bin/eks-webhook-gateway version' >/dev/null; \
    chroot "$r" /usr/local/bin/gwlbtun --show-config >/dev/null

FROM scratch AS runtime
COPY --from=rootfs /rootfs/ /
EXPOSE 6081/udp 6081/tcp
ENTRYPOINT ["/usr/local/bin/eks-webhook-gateway"]

# Troubleshooting image with networking tools: docker build --target debug
FROM debian:${DEBIAN_RELEASE}-slim AS debug
RUN apt-get update \
 && apt-get install -y --no-install-recommends libstdc++6 iproute2 nftables tcpdump procps curl \
 && rm -rf /var/lib/apt/lists/*
COPY --from=rootfs /rootfs/usr/local/bin/ /usr/local/bin/
COPY --from=rootfs /rootfs/usr/share/doc/gwlbtun/ /usr/share/doc/gwlbtun/
COPY --from=rootfs /rootfs/usr/share/doc/eks-webhook-gateway/ /usr/share/doc/eks-webhook-gateway/
ENTRYPOINT ["/usr/local/bin/eks-webhook-gateway"]

FROM runtime
