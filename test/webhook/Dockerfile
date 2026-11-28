# syntax=docker/dockerfile:1
# Build from the repo root:  docker build -f test/webhook/Dockerfile -t ewg-test-webhook:dev .
ARG GO_VERSION=1.27
FROM golang:${GO_VERSION} AS build
WORKDIR /src
COPY go.* ./
COPY test/webhook/ ./test/webhook/
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/ewg-test-webhook ./test/webhook

FROM scratch
COPY --from=build /out/ewg-test-webhook /ewg-test-webhook
USER 65532:65532
ENTRYPOINT ["/ewg-test-webhook"]
