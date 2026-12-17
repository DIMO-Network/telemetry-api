FROM --platform=$BUILDPLATFORM tonistiigi/xx:1.10.0@sha256:40fe21f44bb8cddf1eb1226db190d0a984118f62ee02a91b77d99448d28264a6 AS xx
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
# Runs on the build machine and cross-compiles for the target platform.
# h3-go needs cgo, so xx provides the target's C toolchain and wraps `go`
# to set GOOS, GOARCH and CC.
COPY --from=xx / /
RUN apt-get update && apt-get install -y --no-install-recommends clang lld \
 && rm -rf /var/lib/apt/lists/*
ARG TARGETPLATFORM
RUN xx-apt-get update && xx-apt-get install -y --no-install-recommends gcc libc6-dev \
 && rm -rf /var/lib/apt/lists/* && xx-go --wrap
WORKDIR /build
COPY . ./

RUN make tidy
RUN make build

FROM gcr.io/distroless/cc-debian13:nonroot AS final

# The :nonroot base defaults to /home/nonroot (0700, uid 65532); the chart runs as
# uid 1000, which cannot enter it. Work from / like the previous base image did.
WORKDIR /

LABEL maintainer="DIMO <hello@dimo.zone>"

USER nonroot:nonroot

COPY --from=build --chown=nonroot:nonroot /build/bin/telemetry-api /

EXPOSE 8080
EXPOSE 8888

ENTRYPOINT ["/telemetry-api"]

