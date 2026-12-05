package types

import (
	"testing"
)

func TestABTestConfigResolve(t *testing.T) {
	ab := &ABTestConfig{Control: 1, Variant: 2, Split: 0.3}

	// Same session always gets same result (deterministic)
	v1, l1 := ab.ResolvePromptVariant("session-abc")
	v2, l2 := ab.ResolvePromptVariant("session-abc")
	if v1 != v2 || l1 != l2 {
		t.Fatalf("same session got different results: (%d,%s) vs (%d,%s)", v1, l1, v2, l2)
	}

	// Split 0 → always control
	ab0 := &ABTestConfig{Control: 1, Variant: 2, Split: 0}
	for i := 0; i < 100; i++ {
		v, l := ab0.ResolvePromptVariant("sess-" + string(rune(i)))
		if v != 1 || l != "control" {
			t.Fatalf("split=0 should always return control, got (%d,%s)", v, l)
		}
	}

	// Split 1 → always variant
	ab1 := &ABTestConfig{Control: 1, Variant: 2, Split: 1.0}
	for i := 0; i < 100; i++ {
		v, l := ab1.ResolvePromptVariant("sess-" + string(rune(i)))
		if v != 2 || l != "variant" {
			t.Fatalf("split=1 should always return variant, got (%d,%s)", v, l)
		}
	}

	// Split 0.5 should give roughly 50/50 distribution
	ab50 := &ABTestConfig{Control: 1, Variant: 2, Split: 0.5}
	controlCount := 0
	total := 10000
	for i := 0; i < total; i++ {
		_, l := ab50.ResolvePromptVariant("session-" + string(rune(i)))
		if l == "control" {
			controlCount++
		}
	}
	ratio := float64(controlCount) / float64(total)
	if ratio < 0.4 || ratio > 0.6 {
		t.Fatalf("split=0.5 expected ~50%% control, got %.1f%%", ratio*100)
	}

	// Nil config
	var nilAB *ABTestConfig
	v, l := nilAB.ResolvePromptVariant("any")
	if v != 0 || l != "control" {
		t.Fatalf("nil config should return (0, control), got (%d,%s)", v, l)
	}
}
