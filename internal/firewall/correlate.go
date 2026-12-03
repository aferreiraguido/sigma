package firewall

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// CorrelationCondition constrains one protocol's events.
type CorrelationCondition struct {
	Protocol string      `json:"protocol" yaml:"protocol"`
	Field    string      `json:"field" yaml:"field"`
	Operator string      `json:"operator" yaml:"operator"`
	Value    interface{} `json:"value" yaml:"value"`
}

// CorrelationRule detects a sequence of events across protocols within a time
// window for the same key.
type CorrelationRule struct {
	ID          string                 `json:"id" yaml:"id"`
	Name        string                 `json:"name" yaml:"name"`
	Description string                 `json:"description" yaml:"description"`
	Protocols   []string               `json:"protocols" yaml:"protocols"`
	TimeWindow  Duration               `json:"time_window" yaml:"time_window"`
	KeyFields   []string               `json:"key_fields" yaml:"key_fields"`
	Conditions  []CorrelationCondition `json:"conditions" yaml:"conditions"`
	Action      Action                 `json:"action" yaml:"action"`
	Tags        []string               `json:"tags" yaml:"tags"`
}

// CorrelationMatch is a detected correlation.
type CorrelationMatch struct {
	Rule   *CorrelationRule     `json:"rule"`
	Key    string               `json:"key"`
	Events []*InspectionContext `json:"events"`
}

type correlationEvent struct {
	ctx  *InspectionContext
	when time.Time
}

// CorrelationEngine stores recent events and evaluates correlation rules.
type CorrelationEngine struct {
	mu      sync.Mutex
	rules   []*CorrelationRule
	events  []correlationEvent
	alerted map[string]time.Time
	max     int
	now     func() time.Time
}

// NewCorrelationEngine creates an empty correlation engine.
func NewCorrelationEngine() *CorrelationEngine {
	return &CorrelationEngine{
		alerted: make(map[string]time.Time),
		max:     100000,
		now:     time.Now,
	}
}

// SetClock overrides the engine clock (used by tests).
func (e *CorrelationEngine) SetClock(now func() time.Time) { e.now = now }

// AddRule adds or replaces a correlation rule.
func (e *CorrelationEngine) AddRule(rule *CorrelationRule) error {
	if rule == nil || rule.ID == "" {
		return fmt.Errorf("firewall: correlation rule id is required")
	}
	if len(rule.Protocols) < 2 {
		return fmt.Errorf("firewall: correlation rule %q needs at least two protocols", rule.ID)
	}
	if rule.TimeWindow.Duration() <= 0 {
		rule.TimeWindow = Duration(5 * time.Minute)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, existing := range e.rules {
		if existing.ID == rule.ID {
			e.rules[i] = rule
			return nil
		}
	}
	e.rules = append(e.rules, rule)
	return nil
}

// Rules returns the configured correlation rules.
func (e *CorrelationEngine) Rules() []*CorrelationRule {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]*CorrelationRule(nil), e.rules...)
}

// Evaluate records the context and returns any correlations it completes.
func (e *CorrelationEngine) Evaluate(ctx *InspectionContext) []*CorrelationMatch {
	if ctx == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	e.events = append(e.events, correlationEvent{ctx: ctx, when: now})
	window := e.maxWindowLocked()
	e.pruneLocked(now.Add(-window))
	if len(e.events) > e.max {
		e.events = e.events[len(e.events)-e.max:]
	}

	var matches []*CorrelationMatch
	for _, rule := range e.rules {
		match := e.evaluateRuleLocked(rule, ctx, now)
		if match != nil {
			matches = append(matches, match)
		}
	}
	return matches
}

func (e *CorrelationEngine) evaluateRuleLocked(rule *CorrelationRule, latest *InspectionContext, now time.Time) *CorrelationMatch {
	window := rule.TimeWindow.Duration()
	if window <= 0 {
		window = 5 * time.Minute
	}
	cutoff := now.Add(-window)
	groups := make(map[string][]*InspectionContext)
	protosByKey := make(map[string]map[string]bool)

	for _, event := range e.events {
		if event.when.Before(cutoff) || !containsString(rule.Protocols, event.ctx.Protocol) {
			continue
		}
		if !matchesProtocolConditions(rule, event.ctx) {
			continue
		}
		key := correlationKey(event.ctx, rule.KeyFields)
		groups[key] = append(groups[key], event.ctx)
		if protosByKey[key] == nil {
			protosByKey[key] = make(map[string]bool)
		}
		protosByKey[key][event.ctx.Protocol] = true
	}

	latestKey := correlationKey(latest, rule.KeyFields)
	group, ok := groups[latestKey]
	if !ok {
		return nil
	}
	seen := protosByKey[latestKey]
	for _, protocol := range rule.Protocols {
		if !seen[protocol] {
			return nil
		}
	}
	alertKey := rule.ID + "|" + latestKey
	if at, ok := e.alerted[alertKey]; ok && now.Sub(at) < window {
		return nil
	}
	e.alerted[alertKey] = now
	return &CorrelationMatch{Rule: rule, Key: latestKey, Events: group}
}

func (e *CorrelationEngine) pruneLocked(cutoff time.Time) {
	idx := 0
	for idx < len(e.events) && e.events[idx].when.Before(cutoff) {
		idx++
	}
	if idx > 0 {
		e.events = e.events[idx:]
	}
	for key, at := range e.alerted {
		if at.Before(cutoff) {
			delete(e.alerted, key)
		}
	}
}

func (e *CorrelationEngine) maxWindowLocked() time.Duration {
	window := 5 * time.Minute
	for _, rule := range e.rules {
		if d := rule.TimeWindow.Duration(); d > window {
			window = d
		}
	}
	return window
}

func matchesProtocolConditions(rule *CorrelationRule, ctx *InspectionContext) bool {
	for _, condition := range rule.Conditions {
		if condition.Protocol != "" && condition.Protocol != ctx.Protocol {
			continue
		}
		if !MatchCondition(Condition{Field: condition.Field, Operator: condition.Operator, Value: condition.Value}, ctx) {
			return false
		}
	}
	return true
}

func correlationKey(ctx *InspectionContext, fields []string) string {
	if len(fields) == 0 {
		return "global"
	}
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		value := ctx.StringField(field)
		if value != "" {
			parts = append(parts, field+"="+value)
		}
	}
	if len(parts) == 0 {
		return "global"
	}
	return strings.Join(parts, "|")
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// DefaultCorrelationRules returns the baseline cross-protocol rules.
func DefaultCorrelationRules() []*CorrelationRule {
	return []*CorrelationRule{
		{
			ID: "corr-ati-udr-location", Name: "SS7 ATI + Diameter Sh UDR",
			Protocols: []string{"ss7", "diameter"}, TimeWindow: Duration(5 * time.Minute),
			KeyFields: []string{"IMSI"},
			Conditions: []CorrelationCondition{
				{Protocol: "ss7", Field: "MAPOpCode", Operator: "eq", Value: 19},
				{Protocol: "diameter", Field: "DiameterAppID", Operator: "eq", Value: 16777217},
				{Protocol: "diameter", Field: "DiameterCmdCode", Operator: "eq", Value: 306},
			},
			Action: ActionAlertOnly, Tags: []string{"location_tracking", "correlation", "privacy"},
		},
		{
			ID: "corr-sri-udr-enum", Name: "SS7 SRI-SM + Diameter Sh UDR",
			Protocols: []string{"ss7", "diameter"}, TimeWindow: Duration(time.Minute),
			KeyFields: []string{"MSISDN"},
			Conditions: []CorrelationCondition{
				{Protocol: "ss7", Field: "MAPOpCode", Operator: "eq", Value: 42},
				{Protocol: "diameter", Field: "DiameterAppID", Operator: "eq", Value: 16777217},
			},
			Action: ActionAlertOnly, Tags: []string{"sms_enum", "correlation"},
		},
		{
			ID: "corr-sba-ss7-mapping", Name: "SBA N16 + SS7 SRI-SM",
			Protocols: []string{"sba", "ss7"}, TimeWindow: Duration(2 * time.Minute),
			KeyFields: []string{"MSISDN"},
			Conditions: []CorrelationCondition{
				{Protocol: "sba", Field: "SBAPath", Operator: "prefix", Value: "/nudm-sdm/v1/"},
				{Protocol: "ss7", Field: "MAPOpCode", Operator: "eq", Value: 42},
			},
			Action: ActionAlertOnly, Tags: []string{"identity_mapping", "cross_protocol"},
		},
	}
}
