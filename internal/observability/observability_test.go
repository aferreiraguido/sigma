package observability

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegistryRender(t *testing.T) {
	r := NewRegistry()
	r.Describe("sigma_test_total", "Test counter")
	r.Inc("sigma_test_total", map[string]string{"node": "smsc"})
	r.SetGauge("sigma_test_active", nil, 3)
	r.Observe("sigma_test_duration_seconds", map[string]string{"node": "smsc"}, 0.02)

	out := r.Render()
	for _, want := range []string{
		`# TYPE sigma_test_total counter`,
		`sigma_test_total{node="smsc"} 1`,
		`sigma_test_active 3`,
		`sigma_test_duration_seconds_count{node="smsc"} 1`,
		`sigma_test_duration_seconds_bucket{node="smsc",le="0.05"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}

func TestHandler(t *testing.T) {
	r := NewRegistry()
	r.Inc("sigma_http_requests_total", nil)
	srv := NewServer("127.0.0.1:0", r, func() error { return nil })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "sigma_http_requests_total 1") {
		t.Fatalf("metrics handler: %d %s", rec.Code, rec.Body.String())
	}
}
