package firewall

import (
	"net"
	"regexp"
	"strings"
)

// MatchConditions reports whether every condition matches the context.
func MatchConditions(conditions []Condition, ctx *InspectionContext) bool {
	for _, condition := range conditions {
		if !MatchCondition(condition, ctx) {
			return false
		}
	}
	return true
}

// MatchCondition evaluates one condition.
func MatchCondition(condition Condition, ctx *InspectionContext) bool {
	actual, exists := ctx.Field(condition.Field)
	operator := strings.ToLower(strings.TrimSpace(condition.Operator))
	switch operator {
	case "exists":
		return exists && asString(actual) != ""
	case "not_exists":
		return !exists || asString(actual) == ""
	}
	if !exists {
		return false
	}
	switch operator {
	case "eq", "==", "equals":
		return equalValues(actual, condition.Value)
	case "ne", "!=", "not_equals":
		return !equalValues(actual, condition.Value)
	case "in":
		return matchList(actual, condition.Value, equalOrGlob)
	case "nin", "not_in", "not-in":
		return !matchList(actual, condition.Value, equalOrGlob)
	case "gt", ">":
		a, aok := asFloat(actual)
		b, bok := asFloat(condition.Value)
		return aok && bok && a > b
	case "gte", ">=":
		a, aok := asFloat(actual)
		b, bok := asFloat(condition.Value)
		return aok && bok && a >= b
	case "lt", "<":
		a, aok := asFloat(actual)
		b, bok := asFloat(condition.Value)
		return aok && bok && a < b
	case "lte", "<=":
		a, aok := asFloat(actual)
		b, bok := asFloat(condition.Value)
		return aok && bok && a <= b
	case "regex", "matches":
		re, err := regexp.Compile(asString(condition.Value))
		return err == nil && re.MatchString(asString(actual))
	case "not_regex", "not_matches":
		re, err := regexp.Compile(asString(condition.Value))
		return err == nil && !re.MatchString(asString(actual))
	case "prefix", "starts_with":
		return strings.HasPrefix(asString(actual), asString(condition.Value))
	case "suffix", "ends_with":
		return strings.HasSuffix(asString(actual), asString(condition.Value))
	case "contains":
		return strings.Contains(asString(actual), asString(condition.Value))
	case "not_contains":
		return !strings.Contains(asString(actual), asString(condition.Value))
	case "cidr":
		return matchCIDR(asString(actual), condition.Value, true)
	case "not_cidr":
		return matchCIDR(asString(actual), condition.Value, false)
	default:
		return false
	}
}

func equalValues(actual, expected interface{}) bool {
	if a, ok := asFloat(actual); ok {
		if b, ok := asFloat(expected); ok {
			return a == b
		}
	}
	if ab, ok := actual.(bool); ok {
		if eb, ok := expected.(bool); ok {
			return ab == eb
		}
	}
	return asString(actual) == asString(expected)
}

func equalOrGlob(actual, expected interface{}) bool {
	want := asString(expected)
	got := asString(actual)
	if strings.ContainsAny(want, "*?") {
		return globMatch(want, got)
	}
	return equalValues(actual, expected)
}

func matchList(actual interface{}, raw interface{}, matcher func(interface{}, interface{}) bool) bool {
	values, ok := raw.([]interface{})
	if !ok {
		switch list := raw.(type) {
		case []string:
			for _, item := range list {
				if matcher(actual, item) {
					return true
				}
			}
			return false
		default:
			return matcher(actual, raw)
		}
	}
	for _, item := range values {
		if matcher(actual, item) {
			return true
		}
	}
	return false
}

// globMatch matches '*' and '?' wildcards without treating '/' specially.
func globMatch(pattern, value string) bool {
	// Iterative backtracking matcher.
	var pi, vi int
	star, mark := -1, 0
	for vi < len(value) {
		switch {
		case pi < len(pattern) && (pattern[pi] == '?' || pattern[pi] == value[vi]):
			pi++
			vi++
		case pi < len(pattern) && pattern[pi] == '*':
			star = pi
			mark = vi
			pi++
		case star != -1:
			pi = star + 1
			mark++
			vi = mark
		default:
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}

func matchCIDR(actual string, expected interface{}, positive bool) bool {
	ip := net.ParseIP(actual)
	if ip == nil {
		return false
	}
	match := false
	switch list := expected.(type) {
	case []interface{}:
		for _, item := range list {
			if cidrContains(asString(item), ip) {
				match = true
				break
			}
		}
	case []string:
		for _, item := range list {
			if cidrContains(item, ip) {
				match = true
				break
			}
		}
	default:
		match = cidrContains(asString(expected), ip)
	}
	if positive {
		return match
	}
	return !match
}

func cidrContains(cidr string, ip net.IP) bool {
	if !strings.Contains(cidr, "/") {
		// Allow a bare IP to mean a /32 or /128 host match.
		other := net.ParseIP(cidr)
		return other != nil && other.Equal(ip)
	}
	_, network, err := net.ParseCIDR(cidr)
	if err != nil {
		return false
	}
	return network.Contains(ip)
}
