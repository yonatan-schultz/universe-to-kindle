# ── Build stage ──────────────────────────────────────────────────────────────
FROM golang:1.25-bookworm AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /universe-to-kindle ./cmd/main.go

# ── Runtime stage ─────────────────────────────────────────────────────────────
FROM debian:bookworm-slim

# Install Calibre (provides ebook-convert) and its runtime deps
RUN apt-get update && apt-get install -y --no-install-recommends \
      calibre \
      ca-certificates \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

COPY --from=builder /universe-to-kindle /app/universe-to-kindle

# Default config location — mount your own config.yaml over this at runtime
COPY config.yaml /app/config.yaml

EXPOSE 8080

VOLUME ["/data"]

ENTRYPOINT ["/app/universe-to-kindle", "/app/config.yaml"]
