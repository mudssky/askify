# syntax=docker/dockerfile:1

ARG NODE_IMAGE=node:24-alpine
ARG GO_IMAGE=golang:1.27-bookworm
ARG RUNTIME_IMAGE=alpine:3.20

# Run frontend and pure-Go cross-compilation stages on native BUILDPLATFORM so
# multi-arch builds (linux/amd64, linux/arm64) avoid QEMU emulation overhead.
FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web-builder
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN --mount=type=cache,id=askify-pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build && touch dist/.gitkeep

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,id=askify-gomod,target=/go/pkg/mod \
    go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY skills/ ./skills/
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=0.5.0-dev
RUN --mount=type=cache,id=askify-gomod,target=/go/pkg/mod \
    --mount=type=cache,id=askify-gobuild,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/askify ./cmd/askify

FROM ${RUNTIME_IMAGE} AS runtime
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 1000 -g askify askify \
 && mkdir -p /app /data \
 && chown -R 1000:1000 /app /data

COPY --from=go-builder --chmod=0755 /out/askify /app/askify

ENV ASKIFY_LISTEN=0.0.0.0:4173 \
    ASKIFY_DATA_DIR=/data \
    ASKIFY_CONFIG_DIR=/data

EXPOSE 4173
USER 1000:1000
WORKDIR /data

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["/app/askify", "healthcheck"]

ENTRYPOINT ["/app/askify"]
CMD ["serve"]
