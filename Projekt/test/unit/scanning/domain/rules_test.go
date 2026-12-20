package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

// resource builds a resource of the given type with the attributes and nested blocks.
func resource(typ string, attrs map[string]domain.Value, blocks ...domain.Block) domain.Resource {
	return domain.Resource{
		Type: typ, Name: "this", File: "main.tf", Line: 7,
		Body: domain.Body{Attributes: attrs, Blocks: blocks},
	}
}

func block(typ string, line int, attrs map[string]domain.Value) domain.Block {
	return domain.Block{Type: typ, Line: line, Body: domain.Body{Attributes: attrs}}
}

func cidrs(items ...string) domain.Value {
	values := make([]domain.Value, 0, len(items))
	for _, s := range items {
		values = append(values, domain.String(s))
	}
	return domain.List(values)
}

type attrs = map[string]domain.Value

// expectViolation checks that the rule reports exactly one violation at the line.
func expectViolation(t *testing.T, rule domain.Rule, r domain.Resource, line int) {
	t.Helper()
	got := rule.Check(r)
	if len(got) != 1 {
		t.Fatalf("%s on %s: got %d violations, want 1", rule.ID(), r.Type, len(got))
	}
	v := got[0]
	if v.RuleID != rule.ID() || v.Severity != rule.Severity() || v.File != "main.tf" ||
		v.Line != line || v.Resource != r.Address() || v.Message == "" {
		t.Errorf("violation = %+v, want %s at main.tf:%d %s", v, rule.ID(), line, r.Address())
	}
}

func expectNoViolation(t *testing.T, rule domain.Rule, r domain.Resource) {
	t.Helper()
	if got := rule.Check(r); len(got) != 0 {
		t.Errorf("%s on %s: got %+v, want no violation", rule.ID(), r.Type, got)
	}
}

func TestDefaultRulesHaveUniqueIDs(t *testing.T) {
	seen := map[string]bool{}
	for _, rule := range domain.DefaultRules() {
		if seen[rule.ID()] {
			t.Errorf("rule id %s is used twice", rule.ID())
		}
		seen[rule.ID()] = true
	}
	if len(seen) != 20 {
		t.Errorf("got %d rules, want 20", len(seen))
	}
}
