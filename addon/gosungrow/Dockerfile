ARG BUILD_FROM=ghcr.io/home-assistant/amd64-base:latest
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS builder

ARG TARGETARCH

RUN apk add --no-cache ca-certificates git tzdata

WORKDIR /src/GoSungrow
COPY go.mod go.sum ./
RUN go mod download

COPY main.go ./
COPY cmd ./cmd
COPY cmdHassio ./cmdHassio
COPY defaults ./defaults
COPY iSolarCloud ./iSolarCloud

RUN set -eux; \
    export GOOS=linux; \
    case "${TARGETARCH}" in \
      amd64) export GOARCH=amd64 ;; \
      arm64) export GOARCH=arm64 ;; \
      *) echo "unsupported TARGETARCH: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/GoSungrow .

FROM ${BUILD_FROM}

ARG BUILD_ARCH
ARG BUILD_DESCRIPTION="Sungrow iSolarCloud MQTT bridge for Home Assistant"
ARG BUILD_NAME="GoSungrow"
ARG BUILD_VERSION
ARG BUILD_REVISION

LABEL \
  org.opencontainers.image.revision="${BUILD_REVISION}" \
  org.opencontainers.image.version="${BUILD_VERSION}" \
  io.hass.name="${BUILD_NAME}" \
  io.hass.description="${BUILD_DESCRIPTION}" \
  io.hass.arch="${BUILD_ARCH}" \
  io.hass.type="addon" \
  io.hass.version="${BUILD_VERSION}" \
  org.opencontainers.image.source="https://github.com/roth-andreas/gosungrow-home-assistant"

ENV HOME=/data \
    GOSUNGROW_CONFIG=/data/.GoSungrow/config.json \
    GOSUNGROW_ASSET_DIR=/opt/gosungrow/assets

COPY --from=builder /out/GoSungrow /usr/local/bin/GoSungrow
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY --chmod=755 addon/gosungrow/run.sh /run.sh
COPY addon/gosungrow/recovery_policy.sh /usr/local/lib/gosungrow/recovery_policy.sh
COPY addon/gosungrow/configuration.sh /usr/local/lib/gosungrow/configuration.sh
COPY addon/gosungrow/assets /opt/gosungrow/assets

WORKDIR /data
CMD ["/run.sh"]
