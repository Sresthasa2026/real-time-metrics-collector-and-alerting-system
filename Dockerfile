# ══════════════════════════════════════════════════════════════════
#  Stage 1 — Build Rust metrics collector
# ══════════════════════════════════════════════════════════════════
FROM rust:1.78-slim-bookworm AS rust-builder

RUN apt-get update && apt-get install -y --no-install-recommends \
    pkg-config libssl-dev ca-certificates \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /build

# Cache dependency compilation by copying manifests first
COPY rust-collector/Cargo.toml ./Cargo.toml
RUN mkdir -p src && echo 'fn main(){}' > src/main.rs && \
    cargo build --release && rm -f target/release/metrics-collector

# Full build
COPY rust-collector/src ./src
RUN touch src/main.rs && cargo build --release


# ══════════════════════════════════════════════════════════════════
#  Stage 2 — Build Go alerting engine
# ══════════════════════════════════════════════════════════════════
FROM golang:1.22-bookworm AS go-builder

WORKDIR /build

COPY go-alerting/go.mod go-alerting/go.sum ./
RUN go mod download

COPY go-alerting/ ./
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -o alerting-engine \
    ./cmd/alerting


# ══════════════════════════════════════════════════════════════════
#  Stage 3 — Minimal runtime image
# ══════════════════════════════════════════════════════════════════
FROM debian:bookworm-slim AS runtime

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/*

# Non-root user
RUN groupadd -r metrics && useradd -r -g metrics metrics

COPY --from=rust-builder /build/target/release/metrics-collector /usr/local/bin/
COPY --from=go-builder   /build/alerting-engine                  /usr/local/bin/

COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

USER metrics

# Dashboard port
EXPOSE 8080

# Health check
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 \
  CMD curl -f http://localhost:8080/health || exit 1

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
