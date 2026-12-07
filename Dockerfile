# syntax=docker/dockerfile:1.7
# SPDX-License-Identifier: Apache-2.0
#
# ghcr.io/melaio/melaio-web-db: the Go server plus the static build of web/.
#   docker build -t ghcr.io/melaio/melaio-web-db .
# Dev build (answers with X-Api-Id): add --build-arg BUILD_TAGS=dev

ARG GO_VERSION=1.26
ARG NODE_VERSION=22

# --- web: build web/ from this repository ---
FROM node:${NODE_VERSION}-bookworm-slim AS web
WORKDIR /src
COPY web/ ./
RUN corepack enable \
 && pnpm install --frozen-lockfile \
 && pnpm build \
 && test -f dist/index.html

# --- server: CGO for mattn/go-sqlite3 (used by dbc too) ---
FROM golang:${GO_VERSION}-bookworm AS server
ARG BUILD_TAGS=""
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=1 go build -trimpath -tags "${BUILD_TAGS}" -ldflags "-s -w" -o /out/melaio-web-db ./cmd/melaio-web-db \
 && mkdir -p /out/data

# --- runtime: distroless with glibc, non-root, no OpenSSL ---
# The binary only links glibc (cgo is used by go-sqlite3 alone) and does TLS
# with Go's crypto/tls, so libssl3 is left out of the image entirely.
FROM gcr.io/distroless/base-nossl-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/melaio/melaio-web-database" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.title="Melaio Web Database"
COPY --from=server /out/melaio-web-db /app/melaio-web-db
COPY --from=web /src/dist /app/web
COPY --from=server --chown=65532:65532 /out/data /data
ENV LISTEN_ADDR=:8083 DATA_DIR=/data WEB_DIR=/app/web
EXPOSE 8083
VOLUME ["/data"]
USER nonroot:nonroot
ENTRYPOINT ["/app/melaio-web-db"]
