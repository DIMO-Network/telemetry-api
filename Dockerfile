FROM golang:1.27 AS build

WORKDIR /build
COPY . ./

RUN make tidy
RUN make build

FROM gcr.io/distroless/cc-debian13:nonroot AS final

LABEL maintainer="DIMO <hello@dimo.zone>"

USER nonroot:nonroot

COPY --from=build --chown=nonroot:nonroot /build/bin/telemetry-api /

EXPOSE 8080
EXPOSE 8888

ENTRYPOINT ["/telemetry-api"]

