# syntax=docker/dockerfile:1

ARG NODE_IMAGE=node:24-alpine
ARG GO_IMAGE=golang:1.27-bookworm
ARG RUNTIME_IMAGE=alpine:3.20

FROM ${NODE_IMAGE} AS web-builder
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build && touch dist/.gitkeep

FROM ${GO_IMAGE} AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=web-builder /src/web/dist ./web/dist
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/abench ./cmd/abench

FROM ${RUNTIME_IMAGE} AS runtime
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 1000 -g agent-bench agent-bench \
 && mkdir -p /app /data \
 && chown -R 1000:1000 /app /data

COPY --from=go-builder --chmod=0755 /out/abench /app/abench

ENV ABENCH_LISTEN=0.0.0.0:4173 \
    ABENCH_DATA_DIR=/data \
    ABENCH_CONFIG_DIR=/data

EXPOSE 4173
USER 1000:1000
WORKDIR /data

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["/app/abench", "healthcheck"]

ENTRYPOINT ["/app/abench"]
CMD ["serve"]
