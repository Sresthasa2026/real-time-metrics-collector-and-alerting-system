use anyhow::Result;
use chrono::Utc;
use rand::Rng;

use crate::models::{Label, MetricKind, MetricSample};

/// Simulates application-level metrics that a real instrumented service would emit.
/// In production this would read from a StatsD socket, Prometheus endpoint, or shared
/// memory ring buffer.  Here we generate plausible time-correlated values so the
/// alert engine has something meaningful to fire against.
pub struct AppCollector {
    service: String,
    source: String,
    // State for time-correlated drift
    base_rps: f64,
    latency_ms: f64,
    error_rate: f64,
    active_connections: f64,
    request_counter: u64,
}

impl AppCollector {
    pub fn new(service: impl Into<String>, source: impl Into<String>) -> Self {
        Self {
            service: service.into(),
            source: source.into(),
            base_rps: 320.0,
            latency_ms: 45.0,
            error_rate: 0.8,
            active_connections: 28.0,
            request_counter: 0,
        }
    }

    pub fn collect(&mut self) -> Result<Vec<MetricSample>> {
        let now = Utc::now();
        let mut rng = rand::thread_rng();
        let svc = self.service.clone();
        let src = self.source.clone();
        let mut samples = Vec::new();

        // Slowly drift values to create realistic spikes / recoveries
        self.latency_ms += rng.gen_range(-4.0..5.0);
        self.latency_ms = self.latency_ms.clamp(10.0, 2500.0);

        self.error_rate += rng.gen_range(-0.3..0.4);
        self.error_rate = self.error_rate.clamp(0.0, 35.0);

        self.base_rps += rng.gen_range(-20.0..22.0);
        self.base_rps = self.base_rps.clamp(0.0, 1200.0);

        self.active_connections += rng.gen_range(-3.0..4.0);
        self.active_connections = self.active_connections.clamp(0.0, 500.0);

        let rps = self.base_rps;
        self.request_counter += rps as u64;

        // ── Throughput ───────────────────────────────────────────────────
        samples.push(metric(now, "app.http.requests_per_sec", rps,
            MetricKind::Gauge, &svc, &src, vec![]));

        samples.push(metric(now, "app.http.request_total", self.request_counter as f64,
            MetricKind::Counter, &svc, &src, vec![]));

        // ── Latency percentiles (simulated) ──────────────────────────────
        let p50 = self.latency_ms;
        let p95 = p50 * rng.gen_range(1.5..2.2);
        let p99 = p50 * rng.gen_range(2.5..4.5);
        let p999 = p50 * rng.gen_range(5.0..10.0);

        for (pct, val) in [("p50", p50), ("p95", p95), ("p99", p99), ("p999", p999)] {
            samples.push(metric(now, "app.http.latency_ms", round2(val),
                MetricKind::Gauge, &svc, &src,
                vec![Label::new("percentile", pct)]));
        }

        // ── Error rate ───────────────────────────────────────────────────
        samples.push(metric(now, "app.http.error_rate_pct", round2(self.error_rate),
            MetricKind::Gauge, &svc, &src, vec![]));

        // Status code distribution
        let ok = (rps * (1.0 - self.error_rate / 100.0)) as u64;
        let srv_err = (rps * (self.error_rate / 100.0) * 0.6) as u64;
        let cli_err = (rps * (self.error_rate / 100.0) * 0.4) as u64;
        for (code, count) in [("2xx", ok), ("4xx", cli_err), ("5xx", srv_err)] {
            samples.push(metric(now, "app.http.status_codes", count as f64,
                MetricKind::Counter, &svc, &src,
                vec![Label::new("status", code)]));
        }

        // ── Connections ──────────────────────────────────────────────────
        samples.push(metric(now, "app.connections.active",
            self.active_connections.round(), MetricKind::Gauge, &svc, &src, vec![]));

        // ── Queue depth ──────────────────────────────────────────────────
        let queue = (self.active_connections * rng.gen_range(0.0..0.4)).round();
        samples.push(metric(now, "app.queue.depth", queue,
            MetricKind::Gauge, &svc, &src, vec![]));

        // ── DB pool ──────────────────────────────────────────────────────
        let db_pool_used = (self.active_connections * 0.6 + rng.gen_range(0.0..5.0)).round();
        let db_pool_size = 50.0_f64;
        samples.push(metric(now, "app.db.pool_used", db_pool_used,
            MetricKind::Gauge, &svc, &src, vec![]));
        samples.push(metric(now, "app.db.pool_usage_pct",
            round2(db_pool_used / db_pool_size * 100.0),
            MetricKind::Gauge, &svc, &src, vec![]));
        samples.push(metric(now, "app.db.query_latency_ms",
            round2(rng.gen_range(1.0..80.0)),
            MetricKind::Gauge, &svc, &src,
            vec![Label::new("percentile", "p99")]));

        Ok(samples)
    }
}

fn metric(
    now: chrono::DateTime<chrono::Utc>,
    name: &str,
    value: f64,
    kind: MetricKind,
    svc: &str,
    src: &str,
    labels: Vec<Label>,
) -> MetricSample {
    let mut all_labels = vec![Label::new("service", svc)];
    all_labels.extend(labels);
    MetricSample {
        timestamp: now,
        name: name.into(),
        value,
        kind,
        labels: all_labels,
        source: src.into(),
    }
}

fn round2(v: f64) -> f64 {
    (v * 100.0).round() / 100.0
}
