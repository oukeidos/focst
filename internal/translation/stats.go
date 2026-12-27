package translation

import (
	"fmt"
	"time"

	"github.com/oukeidos/focst/internal/metadata"
)

type Timing struct {
	Elapsed, ServerPreparation time.Duration
}

// EstimateUSD prices one direct text request. Select long-context rates
// before aggregating chunks. Reasoning is already included in OpenAI output.
func (u UsageMetadata) EstimateUSD(provider, model string) float64 {
	var input, cache, output float64
	out := u.CandidatesTokenCount
	switch provider {
	case "openai":
		m, ok := metadata.OpenAIPricing(model)
		if !ok {
			return 0
		}
		input, cache, output = m.InputPerMillion, m.CachedPerMillion, m.OutputPerMillion
		if u.PromptTokenCount > 272000 {
			input *= 2
			cache *= 2
			output *= 1.5
		}
	case "gemini":
		m, ok := metadata.GeminiPricing(model)
		if !ok {
			return 0
		}
		input, cache, output = m.InputPerMillion, m.CachedPerMillion, m.OutputPerMillion
		out = max(out+u.ReasoningTokenCount, u.TotalTokenCount-u.PromptTokenCount)
	default:
		return 0
	}
	cached := min(u.PromptTokenCount, max(0, u.CachedTokenCount))
	return (float64(u.PromptTokenCount-cached)*input + float64(cached)*cache + float64(out)*output) / 1e6
}

type Stats struct {
	Usage                 UsageMetadata
	Timing                Timing
	OutputRate, TotalRate float64
	CostLabel             string
	USD                   float64
}

func Summarize(provider, model string, u UsageMetadata, t Timing) Stats {
	s := Stats{Usage: u, Timing: t, CostLabel: "Cost unavailable"}
	if seconds := t.Elapsed.Seconds(); seconds > 0 {
		s.OutputRate = float64(u.CandidatesTokenCount) / seconds
		s.TotalRate = float64(u.TotalTokenCount) / seconds
	}
	switch {
	case provider == "local":
		s.CostLabel = "Local · no API cost"
	case u.CostReported:
		s.USD = u.Cost
		s.CostLabel = "Reported cost"
		if u.CostUnavailable {
			s.CostLabel = "Reported subtotal"
		}
	case provider == "gemini" || provider == "openai":
		s.USD = u.EstimatedUSD
		if s.USD == 0 {
			s.USD = u.EstimateUSD(provider, model)
		}
		if s.USD > 0 {
			s.CostLabel = "Estimated Cost"
		}
	}
	return s
}

func (s Stats) Cost() string {
	if s.USD == 0 && !s.Usage.CostReported {
		return s.CostLabel
	}
	return fmt.Sprintf("%s: $%.8f", s.CostLabel, s.USD)
}
