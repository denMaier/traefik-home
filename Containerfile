FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/traefik-home . \
    && mkdir -p /out/data

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /out/traefik-home /traefik-home
COPY --from=builder --chown=65532:65532 /out/data /data

USER 65532:65532
ENV DATA_DIR=/data \
    LISTEN_ADDR=127.0.0.1:8099 \
    TRAEFIK_API_URL=http://127.0.0.1:8080

VOLUME ["/data"]
ENTRYPOINT ["/traefik-home"]
