package firewall

import (
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"
)

// Action is the action taken when a rule matches.
type Action string

// Actions supported by the engine.
const (
	ActionAllow      Action = "allow"
	ActionDrop       Action = "drop"
	ActionAlertOnly  Action = "alert_only"
	ActionQuarantine Action = "quarantine"
)

// Condition is a single rule predicate.
type Condition struct {
	Field    string      `json:"field" yaml:"field"`
	Operator string      `json:"operator" yaml:"operator"`
	Value    interface{} `json:"value" yaml:"value"`
}

// Duration wraps time.Duration with YAML string support ("60s").
type Duration time.Duration

// Duration returns the underlying time.Duration.
func (d Duration) Duration() time.Duration { return time.Duration(d) }

// UnmarshalYAML decodes either a duration string or an integer (nanoseconds).
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode {
		return fmt.Errorf("firewall: invalid duration node")
	}
	if node.Tag == "!!int" {
		var v int64
		if err := node.Decode(&v); err != nil {
			return err
		}
		*d = Duration(v)
		return nil
	}
	parsed, err := time.ParseDuration(node.Value)
	if err != nil {
		return err
	}
	*d = Duration(parsed)
	return nil
}

// MarshalYAML encodes the duration as a string.
func (d Duration) MarshalYAML() (interface{}, error) {
	return time.Duration(d).String(), nil
}

// RateLimitConfig configures per-rule rate limiting.
type RateLimitConfig struct {
	MaxRequests    int      `json:"max_requests" yaml:"max_requests"`
	Window         Duration `json:"window" yaml:"window"`
	KeyFields      []string `json:"key_fields" yaml:"key_fields"`
	BurstAllowance int      `json:"burst_allowance,omitempty" yaml:"burst_allowance,omitempty"`
}

// Rule is a firewall rule.
type Rule struct {
	ID          string           `json:"id" yaml:"id"`
	Name        string           `json:"name" yaml:"name"`
	Description string           `json:"description" yaml:"description"`
	Enabled     bool             `json:"enabled" yaml:"enabled"`
	Priority    int              `json:"priority" yaml:"priority"`
	Protocols   []string         `json:"protocol" yaml:"protocol"`
	Conditions  []Condition      `json:"conditions" yaml:"conditions"`
	Action      Action           `json:"action" yaml:"action"`
	RateLimit   *RateLimitConfig `json:"rate_limit,omitempty" yaml:"rate_limit,omitempty"`
	Tags        []string         `json:"tags" yaml:"tags"`
	CreatedAt   time.Time        `json:"created_at" yaml:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at" yaml:"updated_at"`
}

// RuleResult is the outcome of evaluating the rule chain.
type RuleResult struct {
	Matched         bool          `json:"matched"`
	Rule            *Rule         `json:"rule,omitempty"`
	Action          Action        `json:"action"`
	RateLimited     bool          `json:"rate_limited"`
	RateLimitKey    string        `json:"rate_limit_key,omitempty"`
	AnomalyScore    int           `json:"anomaly_score"`
	Tags            []string      `json:"tags,omitempty"`
	CorrelatedIDs   []string      `json:"correlated_ids,omitempty"`
	Quarantined     bool          `json:"quarantined"`
	Duration        time.Duration `json:"duration"`
	MatchedAt       time.Time     `json:"matched_at"`
	CorrelationTags []string      `json:"correlation_tags,omitempty"`
}

// EngineConfig configures the rule engine.
type EngineConfig struct {
	DefaultAction  Action
	RateLimit      bool
	Anomaly        *AnomalyDetector
	Correlation    *CorrelationEngine
	Quarantine     *QuarantineManager
	RulesFile      string
	ReloadInterval time.Duration
}

// Engine evaluates firewall rules against inspection contexts.
type Engine struct {
	mu            sync.RWMutex
	rules         []*Rule
	defaultAction Action
	rateLimit     bool
	rateLimiter   *RateLimiter
	anomaly       *AnomalyDetector
	correlation   *CorrelationEngine
	quarantine    *QuarantineManager
	rulesFile     string
	reload        time.Duration
	now           func() time.Time
}

// NewEngine creates a rule engine.
func NewEngine(cfg EngineConfig) *Engine {
	if cfg.DefaultAction == "" {
		cfg.DefaultAction = ActionAllow
	}
	e := &Engine{
		defaultAction: cfg.DefaultAction,
		rateLimit:     cfg.RateLimit,
		rateLimiter:   NewRateLimiter(10000),
		anomaly:       cfg.Anomaly,
		correlation:   cfg.Correlation,
		quarantine:    cfg.Quarantine,
		rulesFile:     cfg.RulesFile,
		reload:        cfg.ReloadInterval,
		now:           time.Now,
	}
	if e.anomaly == nil {
		e.anomaly = NewAnomalyDetector(AnomalyConfig{})
	}
	if e.correlation == nil {
		e.correlation = NewCorrelationEngine()
	}
	return e
}

// SetClock overrides the engine clock (used by tests).
func (e *Engine) SetClock(now func() time.Time) { e.now = now }

// AddRule adds or replaces a rule and keeps priority ordering.
func (e *Engine) AddRule(rule *Rule) error {
	if rule == nil || rule.ID == "" {
		return fmt.Errorf("firewall: rule id is required")
	}
	rule.UpdatedAt = e.now().UTC()
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = rule.UpdatedAt
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	replaced := false
	for i, existing := range e.rules {
		if existing.ID == rule.ID {
			e.rules[i] = rule
			replaced = true
			break
		}
	}
	if !replaced {
		e.rules = append(e.rules, rule)
	}
	sort.SliceStable(e.rules, func(i, j int) bool { return e.rules[i].Priority < e.rules[j].Priority })
	return nil
}

// RemoveRule deletes a rule by id.
func (e *Engine) RemoveRule(ruleID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, rule := range e.rules {
		if rule.ID == ruleID {
			e.rules = append(e.rules[:i], e.rules[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("firewall: rule %q not found", ruleID)
}

// GetRules returns a copy of the current rules.
func (e *Engine) GetRules() []*Rule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*Rule, len(e.rules))
	copy(out, e.rules)
	return out
}

// SetRules replaces the rule set.
func (e *Engine) SetRules(rules []*Rule) {
	e.mu.Lock()
	e.rules = nil
	e.mu.Unlock()
	for _, rule := range rules {
		if err := e.AddRule(rule); err != nil {
			log.Error().Err(err).Msg("firewall: invalid rule")
		}
	}
}

// ReloadRules loads rules from the configured file.
func (e *Engine) ReloadRules() error {
	if e.rulesFile == "" {
		return fmt.Errorf("firewall: no rules file configured")
	}
	rules, err := LoadRules(e.rulesFile)
	if err != nil {
		return err
	}
	e.SetRules(rules)
	log.Info().Int("rules", len(rules)).Str("file", e.rulesFile).Msg("firewall rules reloaded")
	return nil
}

// StartReload watches the rules file until the context is cancelled.
func (e *Engine) StartReload(ctx context.Context) {
	if e.rulesFile == "" || e.reload <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(e.reload)
		defer ticker.Stop()
		var lastMod time.Time
		if info, err := os.Stat(e.rulesFile); err == nil {
			lastMod = info.ModTime()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				info, err := os.Stat(e.rulesFile)
				if err != nil || !info.ModTime().After(lastMod) {
					continue
				}
				lastMod = info.ModTime()
				if err := e.ReloadRules(); err != nil {
					log.Error().Err(err).Msg("firewall: rules reload failed")
				}
			}
		}
	}()
}

// Evaluate runs the full pipeline for a context.
func (e *Engine) Evaluate(ctx *InspectionContext) *RuleResult {
	start := e.now()
	if ctx == nil {
		return &RuleResult{Action: e.defaultAction, Duration: time.Since(start)}
	}
	ctx.Timestamp = start.UTC()
	anomalyScore := e.anomaly.Observe(ctx)
	ctx.RiskScore = anomalyScore

	result := &RuleResult{
		Action:       e.defaultAction,
		AnomalyScore: anomalyScore,
		MatchedAt:    start,
	}

	if e.quarantine != nil && e.quarantine.IsQuarantined(ctx) {
		result.Matched = true
		result.Quarantined = true
		result.Action = ActionQuarantine
		result.Tags = append(result.Tags, "quarantined")
		result.Duration = e.now().Sub(start)
		return result
	}

	e.mu.RLock()
	rules := e.rules
	e.mu.RUnlock()
	for _, rule := range rules {
		if !rule.Enabled || !protocolMatches(rule, ctx.Protocol) {
			continue
		}
		if !MatchConditions(rule.Conditions, ctx) {
			continue
		}
		result.Matched = true
		result.Rule = rule
		result.Action = rule.Action
		result.Tags = append(result.Tags, rule.Tags...)
		if rule.RateLimit != nil && e.rateLimit {
			key := ExtractRateLimitKey(ctx, rule.RateLimit.KeyFields)
			allowed, remaining := e.rateLimiter.Allow(rule, key)
			result.RateLimitKey = key
			if !allowed {
				result.RateLimited = true
				result.Action = ActionDrop
				result.Tags = append(result.Tags, "rate_limited")
				log.Warn().Str("rule", rule.ID).Str("key", key).Int("remaining", remaining).Msg("firewall: rate limit exceeded")
			}
		}
		break
	}

	matches := e.correlation.Evaluate(ctx)
	for _, match := range matches {
		result.CorrelatedIDs = append(result.CorrelatedIDs, match.Rule.ID+":"+match.Key)
		result.CorrelationTags = append(result.CorrelationTags, match.Rule.Tags...)
		result.Tags = append(result.Tags, "correlation_"+match.Rule.ID)
		if result.Action == ActionAllow {
			result.Action = ActionAlertOnly
		}
	}
	result.Duration = e.now().Sub(start)
	return result
}

// EvaluateDiameter adapts the engine to the Diameter dispatcher firewall hook.
func (e *Engine) EvaluateDiameter(_ context.Context, msg *base.Message) error {
	if msg == nil {
		return nil
	}
	normalizer := &Normalizer{}
	result := e.Evaluate(normalizer.NormalizeDiameter(msg))
	if result.Action == ActionDrop || result.Action == ActionQuarantine {
		return fmt.Errorf("firewall: app %d rejected by %s", msg.ApplicationID, ruleName(result.Rule))
	}
	return nil
}

func ruleName(rule *Rule) string {
	if rule == nil {
		return "default"
	}
	return rule.ID
}

func protocolMatches(rule *Rule, protocol string) bool {
	if len(rule.Protocols) == 0 {
		return true
	}
	for _, p := range rule.Protocols {
		if p == "*" || p == protocol {
			return true
		}
	}
	return false
}

type rulesFile struct {
	Rules []*Rule `yaml:"rules"`
}

// LoadRules loads a rule file.
func LoadRules(path string) ([]*Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseRules(data)
}

// ParseRules parses YAML rule documents.
func ParseRules(data []byte) ([]*Rule, error) {
	var doc rulesFile
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("firewall: parse rules: %w", err)
	}
	if doc.Rules == nil {
		// Also accept a bare list of rules.
		var list []*Rule
		if err := yaml.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("firewall: parse rules: %w", err)
		}
		doc.Rules = list
	}
	for _, rule := range doc.Rules {
		if rule.Action == "" {
			rule.Action = ActionAllow
		}
	}
	return doc.Rules, nil
}

// DefaultRules returns a useful baseline rule set for SIGMA.
func DefaultRules() []*Rule {
	return []*Rule{
		{
			ID: "ss7-ati-block", Name: "Block AnyTimeInterrogation", Enabled: true, Priority: 10,
			Protocols: []string{"ss7"}, Action: ActionDrop,
			Conditions: []Condition{{Field: "MAPOpCode", Operator: "eq", Value: 19}},
			Tags:       []string{"location_tracking", "privacy", "ati"},
		},
		{
			ID: "ss7-sri-sm-rate-limit", Name: "Rate limit SRI-SM", Enabled: true, Priority: 20,
			Protocols: []string{"ss7"}, Action: ActionAllow,
			Conditions: []Condition{{Field: "MAPOpCode", Operator: "eq", Value: 42}},
			RateLimit:  &RateLimitConfig{MaxRequests: 100, Window: Duration(time.Minute), KeyFields: []string{"CallingParty.GlobalTitle", "OPC"}},
			Tags:       []string{"sms", "rate_limit", "enumeration"},
		},
		{
			ID: "diameter-gx-overload", Name: "Gx overload protection", Enabled: true, Priority: 10,
			Protocols: []string{"diameter"}, Action: ActionAllow,
			Conditions: []Condition{
				{Field: "DiameterAppID", Operator: "eq", Value: 16777238},
				{Field: "DiameterCmdCode", Operator: "eq", Value: 272},
			},
			RateLimit: &RateLimitConfig{MaxRequests: 1000, Window: Duration(time.Second), KeyFields: []string{"OriginHost", "SessionID"}},
			Tags:      []string{"gx", "overload", "rate_limit"},
		},
		{
			ID: "sba-nrf-unauthorized", Name: "Unauthorized NRF access", Enabled: true, Priority: 5,
			Protocols: []string{"sba"}, Action: ActionDrop,
			Conditions: []Condition{
				{Field: "SBAPath", Operator: "prefix", Value: "/nnrf-"},
				{Field: "Authorization", Operator: "not_regex", Value: `^Bearer\s+.+`},
			},
			Tags: []string{"nrf", "auth", "unauthorized"},
		},
	}
}
