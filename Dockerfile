# syntax=docker/dockerfile:1

# ---- Stage 1: build frontend ----
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build   # writes to ../internal/api/static/dist (per vite.config.ts)

# ---- Stage 2: build Go binary (static, pure-Go sqlite) ----
FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod
COPY go.mod go.sum ./
RUN go mod download
# Bring the built frontend so go:embed picks it up:
COPY --from=web /src/internal/api/static/dist ./internal/api/static/dist
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/agent-context-insights ./cmd/auditd

# ---- Stage 3: runtime (minimal) ----
FROM alpine:3.20
# tzdata for correct local-time output; ca-certificates for any HTTPS call.
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -u 10001 app
COPY --from=build /out/agent-context-insights /app/agent-context-insights
ENV TZ=Asia/Jakarta \
    AGENT_CONTEXT_INSIGHTS_DB=/data/insights.db \
    AGENT_CONTEXT_INSIGHTS_PRICING=/data/pricing.json \
    AGENT_CONTEXT_INSIGHTS_PORT=9120
WORKDIR /data
USER app
EXPOSE 9120
# Snapshot server: sync once at startup (safe/idempotent), then serve; no watcher.
CMD ["/app/agent-context-insights", "--host", "0.0.0.0", "--port", "9120", "--db-path", "/data/insights.db", "--pricing", "/data/pricing.json", "--no-watch"]
