package store

import (
	"sync"
	"time"

	"github.com/yourorg/metrics-alerting/internal/models"
)

const (
	defaultRetention  = 10 * time.Minute
	defaultWindowSize = 60 * time.Second
)

// ring is a fixed-capacity circular buffer of float64 samples.
type ring struct {
	mu     sync.RWMutex
	data   []timestampedValue
	cap    int
	head   int
	count  int
}

type timestampedValue struct {
	ts  time.Time
	val float64
}

func newRing(cap int) *ring { return &ring{data: make([]timestampedValue, cap), cap: cap} }

func (r *ring) Push(ts time.Time, v float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data[r.head%r.cap] = timestampedValue{ts, v}
	r.head++
	if r.count < r.cap {
		r.count++
	}
}

// Since returns values newer than the given time.
func (r *ring) Since(since time.Time) []float64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []float64
	start := r.head - r.count
	if start < 0 {
		start = 0
	}
	for i := start; i < r.head; i++ {
		entry := r.data[i%r.cap]
		if entry.ts.After(since) {
			out = append(out, entry.val)
		}
	}
	return out
}

// Store is a thread-safe in-memory time-series store with per-metric ring buffers.
type Store struct {
	mu         sync.RWMutex
	series     map[string]*ring // key: "metric.name|source"
	total      int64
	retention  time.Duration
	ringCap    int
}

func New() *Store {
	return &Store{
		series:    make(map[string]*ring),
		retention: defaultRetention,
		ringCap:   600, // 10 min at 1s interval
	}
}

func seriesKey(name, source string) string {
	return name + "|" + source
}

// Ingest stores a metric sample.
func (s *Store) Ingest(m *models.MetricSample) {
	key := seriesKey(m.Name, m.Source)
	s.mu.Lock()
	r, ok := s.series[key]
	if !ok {
		r = newRing(s.ringCap)
		s.series[key] = r
	}
	s.total++
	s.mu.Unlock()

	r.Push(m.Timestamp, m.Value)
}

// TotalSamples returns the cumulative ingested count.
func (s *Store) TotalSamples() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.total
}

// WindowStats returns a MetricWindow for the given metric over the last windowSize.
func (s *Store) WindowStats(name, source string, window time.Duration) *models.MetricWindow {
	key := seriesKey(name, source)
	s.mu.RLock()
	r, ok := s.series[key]
	s.mu.RUnlock()
	if !ok {
		return nil
	}

	since := time.Now().Add(-window)
	vals := r.Since(since)
	if len(vals) == 0 {
		return nil
	}

	mn, mx, sum := vals[0], vals[0], 0.0
	for _, v := range vals {
		sum += v
		if v < mn {
			mn = v
		}
		if v > mx {
			mx = v
		}
	}

	return &models.MetricWindow{
		Name:      name,
		Source:    source,
		WindowEnd: time.Now(),
		Count:     int64(len(vals)),
		Min:       mn,
		Max:       mx,
		Avg:       sum / float64(len(vals)),
		Last:      vals[len(vals)-1],
		Sum:       sum,
	}
}

// LastValue returns the most recent value for a metric, or (0, false) if unknown.
func (s *Store) LastValue(name, source string) (float64, bool) {
	key := seriesKey(name, source)
	s.mu.RLock()
	r, ok := s.series[key]
	s.mu.RUnlock()
	if !ok || r.count == 0 {
		return 0, false
	}
	r.mu.RLock()
	v := r.data[(r.head-1+r.cap)%r.cap].val
	r.mu.RUnlock()
	return v, true
}

// AllSeriesNames returns unique "name|source" keys.
func (s *Store) AllSeriesNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	keys := make([]string, 0, len(s.series))
	for k := range s.series {
		keys = append(keys, k)
	}
	return keys
}
