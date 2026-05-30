package models

import "time"

// MetricSample mirrors the Rust collector output.
type MetricSample struct {
	Timestamp time.Time `json:"timestamp"`
	Name      string    `json:"name"`
	Value     float64   `json:"value"`
	Kind      string    `json:"kind"`
	Labels    []Label   `json:"labels,omitempty"`
	Source    string    `json:"source"`
}

// Label is a key=value pair attached to a metric.
type Label struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// AlertSeverity represents how critical a triggered alert is.
type AlertSeverity string

const (
	SeverityInfo     AlertSeverity = "info"
	SeverityWarning  AlertSeverity = "warning"
	SeverityCritical AlertSeverity = "critical"
)

// AlertState is the current lifecycle state of an alert instance.
type AlertState string

const (
	AlertFiring   AlertState = "firing"
	AlertResolved AlertState = "resolved"
)

// AlertRule defines a threshold-based alert.
type AlertRule struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	MetricName  string        `json:"metric_name"`
	Condition   string        `json:"condition"` // "gt", "lt", "gte", "lte", "eq"
	Threshold   float64       `json:"threshold"`
	ForDuration time.Duration `json:"for_duration"` // must be breached for this long
	Severity    AlertSeverity `json:"severity"`
	Labels      []Label       `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

// AlertEvent is a fired or resolved alert instance.
type AlertEvent struct {
	ID          string            `json:"id"`
	RuleID      string            `json:"rule_id"`
	RuleName    string            `json:"rule_name"`
	MetricName  string            `json:"metric_name"`
	Value       float64           `json:"value"`
	Threshold   float64           `json:"threshold"`
	Severity    AlertSeverity     `json:"severity"`
	State       AlertState        `json:"state"`
	FiredAt     time.Time         `json:"fired_at"`
	ResolvedAt  *time.Time        `json:"resolved_at,omitempty"`
	Source      string            `json:"source"`
	Labels      []Label           `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

// MetricWindow is a rolling aggregate over a time window.
type MetricWindow struct {
	Name      string    `json:"name"`
	Source    string    `json:"source"`
	WindowEnd time.Time `json:"window_end"`
	Count     int64     `json:"count"`
	Min       float64   `json:"min"`
	Max       float64   `json:"max"`
	Avg       float64   `json:"avg"`
	Last      float64   `json:"last"`
	Sum       float64   `json:"sum"`
}

// DashboardSnapshot is the full state served by /api/v1/status.
type DashboardSnapshot struct {
	GeneratedAt    time.Time               `json:"generated_at"`
	TotalSamples   int64                   `json:"total_samples"`
	ActiveAlerts   []*AlertEvent           `json:"active_alerts"`
	RecentAlerts   []*AlertEvent           `json:"recent_alerts"`
	MetricSummary  map[string]*MetricWindow `json:"metric_summary"`
	AlertRules     []*AlertRule            `json:"alert_rules"`
	UptimeSecs     float64                 `json:"uptime_secs"`
}
