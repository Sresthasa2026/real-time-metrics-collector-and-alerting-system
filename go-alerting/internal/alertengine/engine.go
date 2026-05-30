package alertengine

import (
	"fmt"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/yourorg/metrics-alerting/internal/models"
	"github.com/yourorg/metrics-alerting/internal/store"
)

// pendingBreach tracks how long a rule has been in breach (for "for duration").
type pendingBreach struct {
	since time.Time
	value float64
}

// Engine evaluates alert rules against the metrics store on a ticker.
type Engine struct {
	mu       sync.RWMutex
	rules    []*models.AlertRule
	active   map[string]*models.AlertEvent  // ruleID -> firing event
	history  []*models.AlertEvent           // last 100 resolved/fired events
	pending  map[string]*pendingBreach       // ruleID -> breach start
	store    *store.Store
	interval time.Duration
	sources  []string
}

// New creates an alert engine with default rules.
func New(s *store.Store, sources []string) *Engine {
	e := &Engine{
		store:    s,
		active:   make(map[string]*models.AlertEvent),
		pending:  make(map[string]*pendingBreach),
		interval: 5 * time.Second,
		sources:  sources,
	}
	e.loadDefaultRules()
	return e
}

func (e *Engine) loadDefaultRules() {
	e.rules = []*models.AlertRule{
		{
			ID: "cpu-high", Name: "High CPU Usage",
			MetricName: "system.cpu.usage_pct", Condition: "gt", Threshold: 85,
			ForDuration: 30 * time.Second, Severity: models.SeverityCritical,
			Annotations: map[string]string{
				"summary":     "CPU usage is critically high",
				"description": "system.cpu.usage_pct exceeded 85% for 30s",
				"runbook":     "https://wiki.example.com/runbooks/high-cpu",
			},
		},
		{
			ID: "cpu-warm", Name: "Elevated CPU Usage",
			MetricName: "system.cpu.usage_pct", Condition: "gt", Threshold: 70,
			ForDuration: 60 * time.Second, Severity: models.SeverityWarning,
			Annotations: map[string]string{
				"summary": "CPU usage is elevated above 70%",
			},
		},
		{
			ID: "mem-high", Name: "High Memory Usage",
			MetricName: "system.memory.usage_pct", Condition: "gt", Threshold: 90,
			ForDuration: 20 * time.Second, Severity: models.SeverityCritical,
			Annotations: map[string]string{
				"summary":     "Memory usage is critically high",
				"description": "system.memory.usage_pct exceeded 90% for 20s",
			},
		},
		{
			ID: "mem-warn", Name: "Elevated Memory Usage",
			MetricName: "system.memory.usage_pct", Condition: "gt", Threshold: 75,
			ForDuration: 60 * time.Second, Severity: models.SeverityWarning,
			Annotations: map[string]string{"summary": "Memory usage above 75%"},
		},
		{
			ID: "disk-warn", Name: "Disk Usage Warning",
			MetricName: "system.disk.usage_pct", Condition: "gt", Threshold: 80,
			ForDuration: 0, Severity: models.SeverityWarning,
			Annotations: map[string]string{"summary": "Disk usage above 80%"},
		},
		{
			ID: "disk-crit", Name: "Disk Usage Critical",
			MetricName: "system.disk.usage_pct", Condition: "gt", Threshold: 95,
			ForDuration: 0, Severity: models.SeverityCritical,
			Annotations: map[string]string{"summary": "Disk usage above 95% — action required"},
		},
		{
			ID: "http-error-warn", Name: "HTTP Error Rate Warning",
			MetricName: "app.http.error_rate_pct", Condition: "gt", Threshold: 5,
			ForDuration: 30 * time.Second, Severity: models.SeverityWarning,
			Annotations: map[string]string{
				"summary": "HTTP error rate exceeded 5%",
				"runbook": "https://wiki.example.com/runbooks/error-rate",
			},
		},
		{
			ID: "http-error-crit", Name: "HTTP Error Rate Critical",
			MetricName: "app.http.error_rate_pct", Condition: "gt", Threshold: 15,
			ForDuration: 15 * time.Second, Severity: models.SeverityCritical,
			Annotations: map[string]string{
				"summary": "HTTP error rate exceeded 15% — service degraded",
			},
		},
		{
			ID: "latency-p99-warn", Name: "P99 Latency Warning",
			MetricName: "app.http.latency_ms", Condition: "gt", Threshold: 500,
			ForDuration: 30 * time.Second, Severity: models.SeverityWarning,
			Labels: []models.Label{{Key: "percentile", Value: "p99"}},
			Annotations: map[string]string{"summary": "P99 latency exceeded 500ms"},
		},
		{
			ID: "latency-p99-crit", Name: "P99 Latency Critical",
			MetricName: "app.http.latency_ms", Condition: "gt", Threshold: 1500,
			ForDuration: 15 * time.Second, Severity: models.SeverityCritical,
			Labels: []models.Label{{Key: "percentile", Value: "p99"}},
			Annotations: map[string]string{"summary": "P99 latency exceeded 1500ms — SLO breach"},
		},
		{
			ID: "low-rps", Name: "Low Request Rate",
			MetricName: "app.http.requests_per_sec", Condition: "lt", Threshold: 10,
			ForDuration: 30 * time.Second, Severity: models.SeverityWarning,
			Annotations: map[string]string{"summary": "Request rate dropped below 10 rps"},
		},
		{
			ID: "db-pool-high", Name: "DB Pool Saturation",
			MetricName: "app.db.pool_usage_pct", Condition: "gt", Threshold: 80,
			ForDuration: 20 * time.Second, Severity: models.SeverityWarning,
			Annotations: map[string]string{"summary": "DB connection pool above 80% utilized"},
		},
	}
}

// Run starts the evaluation loop. It blocks until stop is closed.
func (e *Engine) Run(stop <-chan struct{}) {
	ticker := time.NewTicker(e.interval)
	defer ticker.Stop()
	log.Info().Dur("interval", e.interval).Msg("alert engine started")
	for {
		select {
		case <-ticker.C:
			e.evaluate()
		case <-stop:
			log.Info().Msg("alert engine stopped")
			return
		}
	}
}

func (e *Engine) evaluate() {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()

	for _, rule := range e.rules {
		// Try each known source
		for _, src := range e.sources {
			val, ok := e.store.LastValue(rule.MetricName, src)
			if !ok {
				continue
			}
			breaching := testCondition(rule.Condition, val, rule.Threshold)
			pendingKey := rule.ID + "|" + src

			if breaching {
				pb, exists := e.pending[pendingKey]
				if !exists {
					e.pending[pendingKey] = &pendingBreach{since: now, value: val}
					pb = e.pending[pendingKey]
				}
				pb.value = val
				// Check if already firing
				if _, firing := e.active[pendingKey]; firing {
					e.active[pendingKey].Value = val
					continue
				}
				// Check for_duration
				if now.Sub(pb.since) >= rule.ForDuration {
					ev := &models.AlertEvent{
						ID:          fmt.Sprintf("%s-%d", pendingKey, now.UnixNano()),
						RuleID:      rule.ID,
						RuleName:    rule.Name,
						MetricName:  rule.MetricName,
						Value:       val,
						Threshold:   rule.Threshold,
						Severity:    rule.Severity,
						State:       models.AlertFiring,
						FiredAt:     now,
						Source:      src,
						Labels:      rule.Labels,
						Annotations: rule.Annotations,
					}
					e.active[pendingKey] = ev
					e.appendHistory(ev)
					log.Warn().
						Str("rule", rule.Name).
						Str("severity", string(rule.Severity)).
						Float64("value", val).
						Float64("threshold", rule.Threshold).
						Str("source", src).
						Msg("ALERT FIRING")
				}
			} else {
				// Condition cleared
				delete(e.pending, pendingKey)
				if ev, firing := e.active[pendingKey]; firing {
					t := now
					ev.State = models.AlertResolved
					ev.ResolvedAt = &t
					e.appendHistory(ev)
					delete(e.active, pendingKey)
					log.Info().
						Str("rule", rule.Name).
						Str("source", src).
						Msg("alert resolved")
				}
			}
		}
	}
}

func (e *Engine) appendHistory(ev *models.AlertEvent) {
	cp := *ev
	e.history = append(e.history, &cp)
	if len(e.history) > 100 {
		e.history = e.history[len(e.history)-100:]
	}
}

func testCondition(cond string, val, threshold float64) bool {
	switch cond {
	case "gt":
		return val > threshold
	case "gte":
		return val >= threshold
	case "lt":
		return val < threshold
	case "lte":
		return val <= threshold
	case "eq":
		return val == threshold
	}
	return false
}

// ActiveAlerts returns a copy of currently firing alerts.
func (e *Engine) ActiveAlerts() []*models.AlertEvent {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*models.AlertEvent, 0, len(e.active))
	for _, v := range e.active {
		cp := *v
		out = append(out, &cp)
	}
	return out
}

// RecentAlerts returns the last N alert events.
func (e *Engine) RecentAlerts(n int) []*models.AlertEvent {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if n <= 0 || n > len(e.history) {
		n = len(e.history)
	}
	out := make([]*models.AlertEvent, n)
	copy(out, e.history[len(e.history)-n:])
	return out
}

// Rules returns a copy of configured alert rules.
func (e *Engine) Rules() []*models.AlertRule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*models.AlertRule, len(e.rules))
	copy(out, e.rules)
	return out
}
