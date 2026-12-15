# syntax=docker/dockerfile:1
# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# Uptime Kuma Topstatus, Go service (production image).
#
# The build stage runs on the build platform and cross-compiles, so a
# multi-arch build (linux/amd64, linux/arm64) needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN mkdir -p /out/app/logs /out/app/config /out/app/data \
    && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
       go build -trimpath -ldflags="-s -w -X main.Version=${VERSION}" \
       -o /out/uptime-kuma-topstatus ./cmd/uptime-kuma-topstatus

# Minimal runtime image: no shell, no package manager.
FROM gcr.io/distroless/static-debian13:nonroot

# Same paths as the Node.js image, so the volumes of docker-compose.yml
# (./volumes/topstatus/logs:/app/logs, ./config/pfsense.json:/app/config/
# pfsense.json) keep working. Owned by UID 1000 like the node user before.
COPY --from=build --chown=1000:1000 /out/app /app
COPY --from=build /out/uptime-kuma-topstatus /uptime-kuma-topstatus

WORKDIR /app
# TZ works without extra packages: the base image ships /usr/share/zoneinfo
USER 1000:1000

# Web GUI, REST API and WebSocket
EXPOSE 5000/tcp

# The binary queries its own /api/health (no shell or curl in the image).
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/uptime-kuma-topstatus", "healthcheck"]

ENTRYPOINT ["/uptime-kuma-topstatus"]
