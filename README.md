# ⚡ Real-Time Metrics Collector & Alerting System

A production-grade observability pipeline: **Rust** collects system and application metrics at high frequency, **Go** runs a threshold-based alerting engine and serves a live HTTP dashboard, all packaged in a single **Docker** image and orchestrated with **Kubernetes**.

## Stack

| Component        | Technology                                          |
|-----------------|-----------------------------------------------------|
| Metrics Collector | Rust 1.78 (sysinfo, tokio, serde, clap)           |
| Alerting Engine  | Go 1.22 (gorilla/mux, zerolog)                     |
| Dashboard API    | Go HTTP — JSON REST + embedded HTML UI             |
| Container        | Docker multi-stage (Rust + Go → Debian slim)       |
| Orchestration    | Kubernetes — Deployment, HPA, PDB, NetworkPolicy   |

## Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                        Docker Container                         │
│                                                                 │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │  Rust  metrics-collector                                 │   │
│  │                                                          │   │
│  │  ┌─────────────┐    ┌────────────────┐                  │   │
│  │  │SystemCollect│    │ AppCollector   │                  │   │
│  │  │ CPU / Mem   │    │ RPS / Latency  │                  │   │
│  │  │ Disk / Net  │    │ Errors / DB    │                  │   │
│  │  └──────┬──────┘    └───────┬────────┘                  │   │
│  │         └──────────┬────────┘                           │   │
│  │              NDJSON stream (stdout → stdin pipe)        │   │
│  └──────────────────────────────┬────────────────────────  │   │
│                                 │                           │   │
│  ┌──────────────────────────────▼────────────────────────┐  │   │
│  │  Go   alerting-engine                                 │  │   │
│  │                                                       │  │   │
│  │  ┌──────────────┐  ┌──────────────┐  ┌────────────┐  │  │   │
│  │  │ NDJSON reader│→ │ TimeSeries   │→ │AlertEngine │  │  │   │
│  │  │  (collector) │  │   Store      │  │ (12 rules) │  │  │   │
│  │  └──────────────┘  └──────────────┘  └─────┬──────┘  │  │   │
│  │                                             │         │  │   │
│  │  ┌──────────────────────────────────────────▼──────┐  │  │   │
│  │  │  HTTP Dashboard  :8080                          │  │  │   │
│  │  │  GET /           ← Live HTML dashboard UI       │  │  │   │
│  │  │  GET /api/v1/status      ← Full snapshot        │  │  │   │
│  │  │  GET /api/v1/alerts      ← Alert history        │  │  │   │
│  │  │  GET /api/v1/alerts/active ← Firing now         │  │  │   │
│  │  │  GET /api/v1/rules       ← Configured rules     │  │  │   │
│  │  │  GET /api/v1/metrics     ← All metric names     │  │  │   │
│  │  │  GET /api/v1/metrics/:name ← Per-metric stats   │  │  │   │
│  │  │  GET /health  GET /ready                        │  │  │   │
│  │  └──────────────────────────────────────────────────┘  │  │   │
│  └───────────────────────────────────────────────────────  │   │
└─────────────────────────────────────────────────────────────────┘
              ▼ scaled horizontally via Kubernetes HPA
```

## Project Structure

```
project3-metrics-alerting/
├── rust-collector/
│   ├── src/
│   │   ├── main.rs          # CLI: flags, collection loop, graceful shutdown
│   │   ├── system.rs        # CPU, memory, disk, network via sysinfo
│   │   ├── app_metrics.rs   # Simulated HTTP / DB app metrics
│   │   ├── models.rs        # MetricSample, MetricKind, Label
│   │   └── output.rs        # Buffered NDJSON writer to stdout
│   └── Cargo.toml
├── go-alerting/
│   ├── cmd/alerting/
│   │   └── main.go          # Entry point: wires store, engine, HTTP server
│   ├── internal/
│   │   ├── models/          # Shared structs (MetricSample, AlertEvent, …)
│   │   ├── store/           # Thread-safe ring-buffer time series store
│   │   ├── alertengine/     # Rule evaluation, alert lifecycle, history
│   │   ├── collector/       # NDJSON stdin reader → store ingest
│   │   └── dashboard/       # HTTP handlers + embedded live dashboard UI
│   ├── go.mod
│   └── go.sum
├── k8s/
│   └── metrics-alerting.yaml  # Deployment, Service, HPA, PDB, NetworkPolicy
├── docker/
│   └── entrypoint.sh          # Pipeline glue: collector | engine
├── sample-config/
│   └── alert-rules.yaml       # Alert rule reference config
├── scripts/
│   ├── run-local.sh           # Build + run locally without Docker
│   └── k8s-deploy.sh          # Build, push, deploy to Kubernetes
├── Dockerfile                 # Multi-stage: Rust + Go → Debian slim
├── docker-compose.yml
└── README.md
```

## Metrics Collected

### System metrics (Rust `sysinfo`)

| Metric | Kind | Description |
|--------|------|-------------|
| `system.cpu.usage_pct` | Gauge | Aggregate CPU usage across all cores |
| `system.cpu.core_usage_pct` | Gauge | Per-core CPU usage (labeled `core=N`) |
| `system.memory.usage_pct` | Gauge | RAM utilization percentage |
| `system.memory.used_bytes` | Gauge | Bytes of RAM in use |
| `system.memory.total_bytes` | Gauge | Total RAM |
| `system.swap.usage_pct` | Gauge | Swap utilization |
| `system.disk.usage_pct` | Gauge | Disk usage per mount point |
| `system.disk.available_bytes` | Gauge | Free bytes per mount |
| `system.network.rx_bytes` | Counter | Bytes received per interface |
| `system.network.tx_bytes` | Counter | Bytes transmitted per interface |

### App metrics (simulated; swap for real StatsD/Prometheus in production)

| Metric | Kind | Description |
|--------|------|-------------|
| `app.http.requests_per_sec` | Gauge | Throughput |
| `app.http.request_total` | Counter | Cumulative request count |
| `app.http.latency_ms` | Gauge | p50/p95/p99/p999 latency (labeled) |
| `app.http.error_rate_pct` | Gauge | HTTP error percentage |
| `app.http.status_codes` | Counter | By status bucket (2xx/4xx/5xx) |
| `app.connections.active` | Gauge | Concurrent connections |
| `app.queue.depth` | Gauge | Pending request queue |
| `app.db.pool_used` | Gauge | DB connections in use |
| `app.db.pool_usage_pct` | Gauge | Pool utilization % |
| `app.db.query_latency_ms` | Gauge | DB query p99 latency |

## Alert Rules (built-in, 12 rules)

| Rule | Metric | Condition | For | Severity |
|------|--------|-----------|-----|----------|
| High CPU | `system.cpu.usage_pct` | > 85 | 30s | critical |
| Elevated CPU | `system.cpu.usage_pct` | > 70 | 60s | warning |
| High Memory | `system.memory.usage_pct` | > 90 | 20s | critical |
| Elevated Memory | `system.memory.usage_pct` | > 75 | 60s | warning |
| Disk Warning | `system.disk.usage_pct` | > 80 | immediate | warning |
| Disk Critical | `system.disk.usage_pct` | > 95 | immediate | critical |
| HTTP Error Warning | `app.http.error_rate_pct` | > 5 | 30s | warning |
| HTTP Error Critical | `app.http.error_rate_pct` | > 15 | 15s | critical |
| P99 Latency Warning | `app.http.latency_ms` | > 500ms | 30s | warning |
| P99 Latency Critical | `app.http.latency_ms` | > 1500ms | 15s | critical |
| Low Request Rate | `app.http.requests_per_sec` | < 10 | 30s | warning |
| DB Pool Saturation | `app.db.pool_usage_pct` | > 80 | 20s | warning |

## API Endpoints

| Endpoint | Description |
|----------|-------------|
| `GET /` | Live HTML dashboard UI (auto-refreshes every 5s) |
| `GET /api/v1/status` | Full snapshot: metrics, alerts, rules, uptime |
| `GET /api/v1/alerts` | Last 50 alert events (history) |
| `GET /api/v1/alerts/active` | Currently firing alerts |
| `GET /api/v1/rules` | All configured alert rules |
| `GET /api/v1/metrics` | All known metric name+source pairs |
| `GET /api/v1/metrics/:name` | 1-minute window stats for a metric |
| `GET /health` | Liveness — always 200 |
| `GET /ready` | Readiness — 503 until first sample ingested |

## Local Usage

### Docker (quickest)

```bash
# Build and start
docker compose up --build

# Dashboard: http://localhost:8080
```

### Without Docker

```bash
# Prerequisites: cargo, go 1.22+
bash scripts/run-local.sh
# Dashboard: http://localhost:8080
```

### Components individually (for development)

```bash
# Rust collector → NDJSON on stdout (10 seconds)
cargo run --manifest-path rust-collector/Cargo.toml -- \
  --interval-ms 500 --duration-secs 10

# Full pipeline
cargo run --manifest-path rust-collector/Cargo.toml -- \
  --interval-ms 1000 \
  | go run ./go-alerting/cmd/alerting --addr :8080
```

## Kubernetes Deployment

```bash
# 1. Build and push your image
IMAGE=yourorg/metrics-alerting:latest
docker build -t $IMAGE .
docker push $IMAGE

# 2. Update image in k8s/metrics-alerting.yaml, then:
kubectl apply -f k8s/metrics-alerting.yaml

# 3. Check rollout
kubectl rollout status deployment/metrics-alerting -n metrics-alerting

# 4. Access dashboard
kubectl port-forward svc/metrics-alerting 8080:80 -n metrics-alerting
# → http://localhost:8080

# Or via NodePort
kubectl get nodes -o wide  # grab node IP
# → http://<node-ip>:30808

# Logs
kubectl logs -l app=metrics-alerting -n metrics-alerting --follow

# Scale manually
kubectl scale deployment/metrics-alerting --replicas=4 -n metrics-alerting

# Full teardown
kubectl delete namespace metrics-alerting
```

### Using the helper script

```bash
bash scripts/k8s-deploy.sh deploy       # build + push + apply
bash scripts/k8s-deploy.sh status       # pods, services, HPA
bash scripts/k8s-deploy.sh logs         # follow logs
bash scripts/k8s-deploy.sh port-forward # localhost:8080
bash scripts/k8s-deploy.sh teardown     # delete namespace
```

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `COLLECT_INTERVAL_MS` | `1000` | Collection frequency in ms |
| `COLLECT_DURATION_SECS` | `0` | Run duration (0 = forever) |
| `SERVICE_NAME` | `api-server` | App service tag on metrics |
| `HOSTNAME` | system hostname | Source tag on all metrics |
| `NO_SYSTEM_METRICS` | _(unset)_ | Set to `1` to disable system metrics |
| `NO_APP_METRICS` | _(unset)_ | Set to `1` to disable app metrics |
| `LISTEN_ADDR` | `:8080` | Go HTTP server bind address |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |

## NDJSON Wire Format

Each line emitted by the Rust collector:

```json
{
  "timestamp": "2026-05-30T10:00:01.234Z",
  "name": "app.http.latency_ms",
  "value": 47.82,
  "kind": "gauge",
  "labels": [
    {"key": "service", "value": "api-server"},
    {"key": "percentile", "value": "p99"}
  ],
  "source": "node-01"
}
```

## Performance Notes

- **Rust collector**: buffered I/O + async Tokio runtime; emits ~30–50 samples/tick at 1s interval
- **Go store**: per-metric ring buffers (600-slot, ~10 min at 1s), O(1) write / O(n window) read
- **Alert engine**: evaluates all rules every 5s; uses `sync.RWMutex` for concurrent read/write safety
- **Memory**: ~4 KB per metric series × number of sources; 50 series × 2 sources ≈ 400 KB
- The pipeline is fully streaming — constant memory regardless of uptime
