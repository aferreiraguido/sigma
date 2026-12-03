package firewall

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
)

func TestConditionOperators(t *testing.T) {
	ctx := &InspectionContext{
		Protocol: "ss7", MAPOpCode: 19, SourceIP: "10.1.2.3", IMSI: "123456789012345",
		CallingParty: SCCPAddress{GlobalTitle: "15551234567"},
		Headers:      map[string]string{"Authorization": "Bearer token"},
	}
	cases := []struct {
		cond Condition
		want bool
	}{
		{Condition{Field: "MAPOpCode", Operator: "eq", Value: 19}, true},
		{Condition{Field: "MAPOpCode", Operator: "ne", Value: 20}, true},
		{Condition{Field: "MAPOpCode", Operator: "in", Value: []interface{}{1, 19}}, true},
		{Condition{Field: "MAPOpCode", Operator: "not_in", Value: []interface{}{1, 2}}, true},
		{Condition{Field: "MAPOpCode", Operator: "gt", Value: 10}, true},
		{Condition{Field: "MAPOpCode", Operator: "lte", Value: 19}, true},
		{Condition{Field: "CallingParty.GlobalTitle", Operator: "prefix", Value: "1555"}, true},
		{Condition{Field: "CallingParty.GlobalTitle", Operator: "in", Value: []interface{}{"1555*"}}, true},
		{Condition{Field: "IMSI", Operator: "regex", Value: `^\d{15}$`}, true},
		{Condition{Field: "SourceIP", Operator: "cidr", Value: "10.0.0.0/8"}, true},
		{Condition{Field: "SourceIP", Operator: "not_cidr", Value: "192.168.0.0/16"}, true},
		{Condition{Field: "Authorization", Operator: "regex", Value: `^Bearer\s+.+`}, true},
		{Condition{Field: "Missing", Operator: "eq", Value: "x"}, false},
		{Condition{Field: "IMSI", Operator: "suffix", Value: "345"}, true},
	}
	for _, c := range cases {
		if got := MatchCondition(c.cond, ctx); got != c.want {
			t.Fatalf("%+v = %v, want %v", c.cond, got, c.want)
		}
	}
}

func TestEngineRulePriorityAndAction(t *testing.T) {
	engine := NewEngine(EngineConfig{DefaultAction: ActionAllow})
	if err := engine.AddRule(&Rule{
		ID: "block-ati", Enabled: true, Priority: 10, Protocols: []string{"ss7"}, Action: ActionDrop,
		Conditions: []Condition{{Field: "MAPOpCode", Operator: "eq", Value: 19}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := engine.AddRule(&Rule{
		ID: "alert-ati", Enabled: true, Priority: 20, Protocols: []string{"ss7"}, Action: ActionAlertOnly,
		Conditions: []Condition{{Field: "MAPOpCode", Operator: "eq", Value: 19}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	ctx := &InspectionContext{Protocol: "ss7", MAPOpCode: 19}
	result := engine.Evaluate(ctx)
	if result.Rule == nil || result.Rule.ID != "block-ati" {
		t.Fatalf("matched rule = %+v", result.Rule)
	}
	if result.Action != ActionDrop {
		t.Fatalf("action = %s", result.Action)
	}
	allow := engine.Evaluate(&InspectionContext{Protocol: "ss7", MAPOpCode: 42})
	if allow.Matched || allow.Action != ActionAllow {
		t.Fatalf("unexpected match: %+v", allow)
	}
}

func TestRateLimit(t *testing.T) {
	limiter := NewRateLimiter(100)
	now := time.Unix(1000, 0)
	limiter.SetClock(func() time.Time { return now })
	rule := &Rule{ID: "r", RateLimit: &RateLimitConfig{MaxRequests: 2, Window: Duration(time.Second), KeyFields: []string{"IMSI"}}}
	ctx := &InspectionContext{IMSI: "123"}
	key := ExtractRateLimitKey(ctx, rule.RateLimit.KeyFields)
	for i := 0; i < 2; i++ {
		if allowed, _ := limiter.Allow(rule, key); !allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	if allowed, _ := limiter.Allow(rule, key); allowed {
		t.Fatal("third request should be limited")
	}
	now = now.Add(1100 * time.Millisecond)
	if allowed, _ := limiter.Allow(rule, key); !allowed {
		t.Fatal("request after refill should be allowed")
	}
}

func TestEngineRateLimitDrops(t *testing.T) {
	engine := NewEngine(EngineConfig{DefaultAction: ActionAllow, RateLimit: true})
	limiter := NewRateLimiter(100)
	fixed := time.Unix(2000, 0)
	limiter.SetClock(func() time.Time { return fixed })
	engine.rateLimiter = limiter
	_ = engine.AddRule(&Rule{
		ID: "sri", Enabled: true, Priority: 1, Protocols: []string{"ss7"}, Action: ActionAllow,
		Conditions: []Condition{{Field: "MAPOpCode", Operator: "eq", Value: 42}},
		RateLimit:  &RateLimitConfig{MaxRequests: 1, Window: Duration(time.Minute), KeyFields: []string{"IMSI"}},
	})
	first := engine.Evaluate(&InspectionContext{Protocol: "ss7", MAPOpCode: 42, IMSI: "123"})
	if first.RateLimited {
		t.Fatal("first request should not be limited")
	}
	second := engine.Evaluate(&InspectionContext{Protocol: "ss7", MAPOpCode: 42, IMSI: "123"})
	if !second.RateLimited || second.Action != ActionDrop {
		t.Fatalf("second request = %+v", second)
	}
}

func TestAnomalyDetector(t *testing.T) {
	detector := NewAnomalyDetector(AnomalyConfig{MinSamples: 5, Sensitivity: 3})
	for i := 0; i < 20; i++ {
		detector.AddSample("ss7", float64(90+i%21))
	}
	if score := detector.Score(&InspectionContext{Protocol: "ss7"}); score != 0 {
		t.Fatalf("score = %d", score)
	}
	now := time.Unix(3000, 0)
	detector.SetClock(func() time.Time { return now })
	for i := 0; i < 100; i++ {
		detector.Observe(&InspectionContext{Protocol: "ss7"})
	}
	now = now.Add(2 * time.Second)
	score := detector.Observe(&InspectionContext{Protocol: "ss7"})
	if score == 0 {
		t.Fatal("expected a non-zero anomaly score for a traffic spike")
	}
}

func TestCorrelation(t *testing.T) {
	engine := NewCorrelationEngine()
	now := time.Unix(4000, 0)
	engine.SetClock(func() time.Time { return now })
	_ = engine.AddRule(&CorrelationRule{
		ID: "corr", Name: "ati+udr", Protocols: []string{"ss7", "diameter"},
		TimeWindow: Duration(5 * time.Minute), KeyFields: []string{"IMSI"},
		Conditions: []CorrelationCondition{
			{Protocol: "ss7", Field: "MAPOpCode", Operator: "eq", Value: 19},
			{Protocol: "diameter", Field: "DiameterAppID", Operator: "eq", Value: 16777217},
		},
		Action: ActionAlertOnly, Tags: []string{"location_tracking"},
	})
	if matches := engine.Evaluate(&InspectionContext{Protocol: "ss7", MAPOpCode: 19, IMSI: "123"}); len(matches) != 0 {
		t.Fatalf("unexpected match: %+v", matches)
	}
	now = now.Add(30 * time.Second)
	matches := engine.Evaluate(&InspectionContext{Protocol: "diameter", DiameterAppID: 16777217, IMSI: "123"})
	if len(matches) != 1 {
		t.Fatalf("matches = %d", len(matches))
	}
	// A second identical hit inside the window is suppressed.
	matches = engine.Evaluate(&InspectionContext{Protocol: "diameter", DiameterAppID: 16777217, IMSI: "123"})
	if len(matches) != 0 {
		t.Fatalf("expected suppressed duplicate, got %d", len(matches))
	}
}

func TestQuarantine(t *testing.T) {
	manager := NewQuarantineManager(10, time.Minute)
	now := time.Unix(5000, 0)
	manager.SetClock(func() time.Time { return now })
	ctx := &InspectionContext{Protocol: "ss7", SourceIP: "10.0.0.9", IMSI: "123"}
	if manager.IsQuarantined(ctx) {
		t.Fatal("should not start quarantined")
	}
	if err := manager.QuarantineContext(ctx, "test", "rule"); err != nil {
		t.Fatalf("quarantine: %v", err)
	}
	if !manager.IsQuarantined(ctx) {
		t.Fatal("expected quarantine")
	}
	if manager.Count() != 1 {
		t.Fatalf("count = %d", manager.Count())
	}
	now = now.Add(2 * time.Minute)
	if manager.IsQuarantined(ctx) {
		t.Fatal("expected expiry")
	}
}

func TestParseRulesYAML(t *testing.T) {
	data := []byte(`
rules:
  - id: test-rule
    name: Test
    enabled: true
    priority: 5
    protocol: ["ss7"]
    conditions:
      - field: MAPOpCode
        operator: eq
        value: 19
    action: drop
    rate_limit:
      max_requests: 10
      window: "60s"
      key_fields: ["IMSI"]
    tags: ["test"]
`)
	rules, err := ParseRules(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(rules) != 1 || rules[0].RateLimit.Window.Duration() != time.Minute {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestNormalizeSBA(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/nudm-sdm/v1/imsi-123456789012345/sm-data?dnn=internet", nil)
	req.Header.Set("Authorization", "Bearer token")
	req.Header.Set("X-NF-Instance-ID", "smf-1")
	ctx := NewNormalizer().NormalizeSBA(req, nil)
	if ctx.Protocol != "sba" || ctx.SUPI != "imsi-123456789012345" || ctx.IMSI != "123456789012345" {
		t.Fatalf("context = %+v", ctx)
	}
	if ctx.Headers["Authorization"] != "Bearer token" {
		t.Fatalf("headers = %+v", ctx.Headers)
	}
}

func TestNormalizeDiameterAndHook(t *testing.T) {
	msg := &base.Message{
		ApplicationID: base.AppIDSh, CommandCode: 306, Flags: base.CmdFlagRequest,
		AVPs: []*avp.AVP{
			{Code: 263, Data: []byte("session-1")},
			{Code: 264, Data: []byte("hss.example.com")},
			{Code: 443, Children: []*avp.AVP{
				{Code: 450, Data: []byte{0, 0, 0, 1}},
				{Code: 444, Data: []byte("123456789012345")},
			}},
		},
	}
	ctx := NewNormalizer().NormalizeDiameter(msg)
	if ctx.SessionID != "session-1" || ctx.OriginHost != "hss.example.com" || ctx.IMSI != "123456789012345" {
		t.Fatalf("context = %+v", ctx)
	}

	engine := NewEngine(EngineConfig{DefaultAction: ActionAllow})
	if err := engine.AddRule(&Rule{
		ID: "block-sh", Enabled: true, Priority: 1, Protocols: []string{"diameter"}, Action: ActionDrop,
		Conditions: []Condition{{Field: "DiameterAppID", Operator: "eq", Value: base.AppIDSh}},
	}); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := engine.EvaluateDiameter(context.Background(), msg); err == nil {
		t.Fatal("expected diameter rejection")
	}
}
