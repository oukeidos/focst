package translation

import (
	"math"
	"testing"
	"time"
)

func TestSharedStats(t *testing.T) {
	u := UsageMetadata{PromptTokenCount: 1000, CachedTokenCount: 100, CandidatesTokenCount: 300, ReasoningTokenCount: 50, TotalTokenCount: 1300}
	for _, tc := range []struct {
		provider, model string
		usd             float64
		label           string
	}{
		{"openai", "gpt-6.2-sol", 0.00481, "Estimated Cost"},
		{"openai", "gpt-6-luna", 0.000241, "Estimated Cost"},
		{"gemini", "models/gemini-helium", 0.0039825, "Estimated Cost"},
		{"openai", "custom", 0, "Cost unavailable"},
		{"openrouter", "openai/gpt-6-luna", 0, "Cost unavailable"},
		{"local", "gemma", 0, "Local · no API cost"},
	} {
		s := Summarize(tc.provider, tc.model, u, Timing{Elapsed: 2 * time.Second})
		if s.OutputRate != 150 || s.TotalRate != 650 || s.CostLabel != tc.label || math.Abs(s.USD-tc.usd) > 1e-9 {
			t.Error(tc, s)
		}
	}
	u.CostReported = true
	if s := Summarize("openrouter", "model", u, Timing{}); s.CostLabel != "Reported cost" || s.OutputRate != 0 {
		t.Fatal(s)
	}
	u.CostUnavailable = true
	if s := Summarize("openrouter", "model", u, Timing{}); s.CostLabel != "Reported subtotal" {
		t.Fatal(s)
	}
}

func TestDirectEstimatePerRequest(t *testing.T) {
	u := UsageMetadata{PromptTokenCount: 200000}
	u.EstimatedUSD = u.EstimateUSD("openai", "gpt-6.2-sol")
	s := Summarize("openai", "gpt-6.2-sol", AddUsage(u, u), Timing{})
	if s.USD != 0.8 {
		t.Fatal(s)
	}
	u.PromptTokenCount = 400000
	if u.EstimateUSD("openai", "gpt-6.2-sol") != 1.6 {
		t.Fatal(u)
	}
}
