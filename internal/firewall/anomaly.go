package firewall

import (
	"math"
	"sync"
	"time"
)

// AnomalyConfig configures the statistical detector.
type AnomalyConfig struct {
	Window      time.Duration // history window (default 5m)
	Sensitivity float64       // z-score multiplier (default 3.0)
	MinSamples  int           // minimum samples before scoring (default 20)
	MaxSamples  int           // ring buffer size (default 300)
}

// TimeSeriesModel keeps a circular buffer and computes mean/stddev.
type TimeSeriesModel struct {
	mu     sync.RWMutex
	values []float64
	next   int
	count  int
	sum    float64
	sumSq  float64
}

// NewTimeSeriesModel creates a model with the given buffer size.
func NewTimeSeriesModel(size int) *TimeSeriesModel {
	if size <= 0 {
		size = 300
	}
	return &TimeSeriesModel{values: make([]float64, size)}
}

// Add appends a sample.
func (m *TimeSeriesModel) Add(value float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.count == len(m.values) {
		old := m.values[m.next]
		m.sum -= old
		m.sumSq -= old * old
	} else {
		m.count++
	}
	m.values[m.next] = value
	m.next = (m.next + 1) % len(m.values)
	m.sum += value
	m.sumSq += value * value
}

// Mean returns the sample mean.
func (m *TimeSeriesModel) Mean() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.count == 0 {
		return 0
	}
	return m.sum / float64(m.count)
}

// StdDev returns the population standard deviation.
func (m *TimeSeriesModel) StdDev() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.count < 2 {
		return 0
	}
	mean := m.sum / float64(m.count)
	variance := m.sumSq/float64(m.count) - mean*mean
	if variance < 0 {
		variance = 0
	}
	return math.Sqrt(variance)
}

// Score returns the absolute z-score of value against the model.
func (m *TimeSeriesModel) Score(value float64) float64 {
	std := m.StdDev()
	if std == 0 {
		return 0
	}
	return math.Abs(value-m.Mean()) / std
}

// Samples returns the number of samples.
func (m *TimeSeriesModel) Samples() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.count
}

type rateCounter struct {
	start time.Time
	count int
	last  float64
}

// AnomalyDetector tracks traffic rates and originator cardinality and scores
// each inspected message.
type AnomalyDetector struct {
	mu           sync.Mutex
	cfg          AnomalyConfig
	series       map[string]*TimeSeriesModel
	counts       map[string]*rateCounter
	origins      map[string]map[string]time.Time
	originUpdate map[string]time.Time
	scores       map[string]int
	now          func() time.Time
}

// NewAnomalyDetector creates a detector.
func NewAnomalyDetector(cfg AnomalyConfig) *AnomalyDetector {
	if cfg.Window <= 0 {
		cfg.Window = 5 * time.Minute
	}
	if cfg.Sensitivity <= 0 {
		cfg.Sensitivity = 3.0
	}
	if cfg.MinSamples <= 0 {
		cfg.MinSamples = 20
	}
	if cfg.MaxSamples <= 0 {
		cfg.MaxSamples = int(cfg.Window / time.Second)
		if cfg.MaxSamples < 60 {
			cfg.MaxSamples = 60
		}
	}
	return &AnomalyDetector{
		cfg:          cfg,
		series:       make(map[string]*TimeSeriesModel),
		counts:       make(map[string]*rateCounter),
		origins:      make(map[string]map[string]time.Time),
		originUpdate: make(map[string]time.Time),
		scores:       make(map[string]int),
		now:          time.Now,
	}
}

// SetClock overrides the detector clock (used by tests).
func (d *AnomalyDetector) SetClock(now func() time.Time) { d.now = now }

// Observe records an event and returns the current anomaly score for its
// protocol.
func (d *AnomalyDetector) Observe(ctx *InspectionContext) int {
	if ctx == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	d.observeLocked(ctx.Protocol, now)
	d.observeOriginsLocked(ctx, now)
	return d.scoreLocked(ctx.Protocol)
}

// Score returns the last computed score without observing a new event.
func (d *AnomalyDetector) Score(ctx *InspectionContext) int {
	if ctx == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.scoreLocked(ctx.Protocol)
}

func (d *AnomalyDetector) observeLocked(protocol string, now time.Time) {
	for _, key := range []string{protocol, "all"} {
		counter, ok := d.counts[key]
		if !ok {
			counter = &rateCounter{start: now}
			d.counts[key] = counter
		}
		counter.count++
		elapsed := now.Sub(counter.start)
		if elapsed >= time.Second {
			rate := float64(counter.count) / elapsed.Seconds()
			counter.last = rate
			d.modelLocked("messages_per_second:" + key).Add(rate)
			counter.count = 0
			counter.start = now
		}
	}
}

func (d *AnomalyDetector) observeOriginsLocked(ctx *InspectionContext, now time.Time) {
	origin := ctx.OriginHost
	if origin == "" {
		origin = ctx.SBAPath
	}
	if origin == "" && ctx.OPC != 0 {
		origin = asString(ctx.OPC)
	}
	if origin == "" {
		origin = ctx.SourceIP
	}
	if origin == "" {
		return
	}
	seen, ok := d.origins[ctx.Protocol]
	if !ok {
		seen = make(map[string]time.Time)
		d.origins[ctx.Protocol] = seen
	}
	seen[origin] = now
	for value, at := range seen {
		if now.Sub(at) > time.Minute {
			delete(seen, value)
		}
	}
	if last, ok := d.originUpdate[ctx.Protocol]; !ok || now.Sub(last) >= time.Second {
		d.modelLocked("unique_originators_per_minute:" + ctx.Protocol).Add(float64(len(seen)))
		d.originUpdate[ctx.Protocol] = now
	}
}

func (d *AnomalyDetector) scoreLocked(protocol string) int {
	score := 0
	for _, key := range []string{protocol, "all"} {
		counter := d.counts[key]
		if counter == nil {
			continue
		}
		model := d.modelLocked("messages_per_second:" + key)
		if model.Samples() < d.cfg.MinSamples || counter.last == 0 {
			continue
		}
		z := model.Score(counter.last)
		if z >= d.cfg.Sensitivity {
			score += int(z * 10)
		}
	}
	if origins := d.origins[protocol]; origins != nil {
		model := d.modelLocked("unique_originators_per_minute:" + protocol)
		if model.Samples() >= d.cfg.MinSamples {
			if z := model.Score(float64(len(origins))); z >= d.cfg.Sensitivity {
				score += int(z * 5)
			}
		}
	}
	if score > 100 {
		score = 100
	}
	d.scores[protocol] = score
	return score
}

func (d *AnomalyDetector) modelLocked(key string) *TimeSeriesModel {
	model, ok := d.series[key]
	if !ok {
		model = NewTimeSeriesModel(d.cfg.MaxSamples)
		d.series[key] = model
	}
	return model
}

// AddSample injects a historical rate sample for a protocol. It is primarily
// used by tests and warm-up jobs.
func (d *AnomalyDetector) AddSample(protocol string, rate float64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.modelLocked("messages_per_second:" + protocol).Add(rate)
}

// Config returns the detector configuration.
func (d *AnomalyDetector) Config() AnomalyConfig { return d.cfg }
