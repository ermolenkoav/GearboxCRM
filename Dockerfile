# syntax=docker/dockerfile:1
# Local container run (prod on t4g.nano runs the binary under systemd, see deploy/).
FROM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/gearboxcrm ./cmd/gearboxcrm

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/gearboxcrm /gearboxcrm
ENV GB_ADDR=0.0.0.0:8090 GB_ENV=prod
EXPOSE 8090
HEALTHCHECK --interval=15s --timeout=3s --retries=3 CMD ["/gearboxcrm", "health"]
ENTRYPOINT ["/gearboxcrm"]
CMD ["serve"]
