FROM golang:1.27 AS build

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

