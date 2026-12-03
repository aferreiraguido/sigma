// Package observability provides a dependency-free metrics registry and the
// standard SIGMA health/metrics HTTP endpoints.
package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

var bucketBounds = []float64{0.0001, 0.0005, 0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 5}

type metric struct {
	name    string
	labels  map[string]string
	kind    string // counter, gauge, histogram
	value   float64
	count   uint64
	sum     float64
	buckets []uint64
}

// Registry is a concurrency-safe metrics registry.
type Registry struct {
	mu      sync.RWMutex
	metrics map[string]*metric
	help    map[string]string
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{metrics: make(map[string]*metric), help: make(map[string]string)}
}

// Default is the process-wide registry.
var Default = NewRegistry()

// Describe registers a help string for a metric name.
func (r *Registry) Describe(name, help string) {
	r.mu.Lock()
	r.help[name] = help
	r.mu.Unlock()
}

// Inc increments a counter by one.
func (r *Registry) Inc(name string, labels map[string]string) {
	r.Add(name, labels, 1)
}

// Add increments a counter.
func (r *Registry) Add(name string, labels map[string]string, delta float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.get(name, labels, "counter")
	m.value += delta
}

// SetGauge sets a gauge value.
func (r *Registry) SetGauge(name string, labels map[string]string, value float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.get(name, labels, "gauge")
	m.value = value
}

// Observe records a histogram observation.
func (r *Registry) Observe(name string, labels map[string]string, value float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.get(name, labels, "histogram")
	if m.buckets == nil {
		m.buckets = make([]uint64, len(bucketBounds))
	}
	m.count++
	m.sum += value
	for i, bound := range bucketBounds {
		if value <= bound {
			m.buckets[i]++
		}
	}
}

// Snapshot returns current values keyed by the exposition line prefix.
func (r *Registry) Snapshot() map[string]float64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]float64, len(r.metrics))
	for key, m := range r.metrics {
		out[key] = m.value
	}
	return out
}

func (r *Registry) get(name string, labels map[string]string, kind string) *metric {
	key := metricKey(name, labels)
	m, ok := r.metrics[key]
	if !ok {
		m = &metric{name: name, labels: copyLabels(labels), kind: kind}
		r.metrics[key] = m
	}
	return m
}

func metricKey(name string, labels map[string]string) string {
	if len(labels) == 0 {
		return name
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(name)
	b.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(strconv.Quote(labels[k]))
	}
	b.WriteString("}")
	return b.String()
}

func copyLabels(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	out := make(map[string]string, len(labels))
	for k, v := range labels {
		out[k] = v
	}
	return out
}

// Render writes the registry in Prometheus text exposition format.
func (r *Registry) Render() string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	type nameGroup struct {
		kind    string
		metrics []*metric
	}
	groups := make(map[string]*nameGroup)
	names := make([]string, 0, len(r.metrics))
	for _, m := range r.metrics {
		if _, ok := groups[m.name]; !ok {
			groups[m.name] = &nameGroup{kind: m.kind}
			names = append(names, m.name)
		}
		groups[m.name].metrics = append(groups[m.name].metrics, m)
	}
	sort.Strings(names)

	var b strings.Builder
	for _, name := range names {
		group := groups[name]
		if help := r.help[name]; help != "" {
			fmt.Fprintf(&b, "# HELP %s %s\n", name, help)
		}
		fmt.Fprintf(&b, "# TYPE %s %s\n", name, group.kind)
		sort.Slice(group.metrics, func(i, j int) bool {
			return metricKey(group.metrics[i].name, group.metrics[i].labels) < metricKey(group.metrics[j].name, group.metrics[j].labels)
		})
		for _, m := range group.metrics {
			labels := renderLabels(m.labels, "")
			switch m.kind {
			case "histogram":
				for i, bound := range bucketBounds {
					lb := renderLabels(m.labels, fmt.Sprintf("le=%q", strconv.FormatFloat(bound, 'g', -1, 64)))
					fmt.Fprintf(&b, "%s_bucket%s %d\n", m.name, lb, m.buckets[i])
				}
				lb := renderLabels(m.labels, fmt.Sprintf("le=%q", "+Inf"))
				fmt.Fprintf(&b, "%s_bucket%s %d\n", m.name, lb, m.count)
				fmt.Fprintf(&b, "%s_sum%s %g\n", m.name, labels, m.sum)
				fmt.Fprintf(&b, "%s_count%s %d\n", m.name, labels, m.count)
			default:
				fmt.Fprintf(&b, "%s%s %g\n", m.name, labels, m.value)
			}
		}
	}
	return b.String()
}

func renderLabels(labels map[string]string, extra string) string {
	if len(labels) == 0 && extra == "" {
		return ""
	}
	var parts []string
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%q", k, labels[k]))
	}
	if extra != "" {
		parts = append(parts, extra)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// Handler returns an http.Handler exposing the registry.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = w.Write([]byte(r.Render()))
	})
}

// Server exposes /metrics, /healthz and /readyz.
type Server struct {
	addr     string
	registry *Registry
	health   func() error
	ready    func() error
	started  time.Time
}

// NewServer creates an observability HTTP server.
func NewServer(addr string, registry *Registry, health func() error) *Server {
	if registry == nil {
		registry = Default
	}
	return &Server{addr: addr, registry: registry, health: health, ready: health, started: time.Now()}
}

// SetReadyCheck overrides the readiness probe.
func (s *Server) SetReadyCheck(fn func() error) { s.ready = fn }

// Handler returns the mux used by the server.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/metrics", s.registry.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		if s.health != nil {
			if err := s.health(); err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "error", "error": err.Error()})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if s.ready != nil {
			if err := s.ready(); err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "error": err.Error()})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("/healthz/stats", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"uptime_seconds": time.Since(s.started).Seconds(),
			"metrics":        len(s.registry.Snapshot()),
		})
	})
	return mux
}

// Run starts the HTTP server and shuts it down when ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		return fmt.Errorf("observability: listen %s: %w", s.addr, err)
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Info().Str("addr", ln.Addr().String()).Msg("observability server listening")
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
