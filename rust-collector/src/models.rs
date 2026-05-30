use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

/// A single metric sample emitted as NDJSON on stdout.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct MetricSample {
    /// ISO-8601 timestamp
    pub timestamp: DateTime<Utc>,
    /// Dotted metric name, e.g. "system.cpu.usage_pct"
    pub name: String,
    /// Numeric value
    pub value: f64,
    /// Metric kind for downstream routing
    pub kind: MetricKind,
    /// Optional key=value labels
    #[serde(skip_serializing_if = "Vec::is_empty", default)]
    pub labels: Vec<Label>,
    /// Source host/service
    pub source: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum MetricKind {
    Gauge,
    Counter,
    Histogram,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct Label {
    pub key: String,
    pub value: String,
}

impl Label {
    pub fn new(key: impl Into<String>, value: impl Into<String>) -> Self {
        Self { key: key.into(), value: value.into() }
    }
}

/// Collector-level summary printed at exit.
#[derive(Debug, Serialize)]
pub struct CollectorSummary {
    pub total_samples: u64,
    pub collection_rounds: u64,
    pub errors: u64,
    pub duration_secs: f64,
}
