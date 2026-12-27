package metadata

import (
	"fmt"
	"slices"
	"strings"
)

// GeminiThinkingLevels follows https://aistudio.google.com/docs/thinking.
// For custom IDs and saved preferences without a model, allow the full API enum.
func GeminiThinkingLevels(model string) []string {
	switch strings.TrimPrefix(model, "models/") {
	case "gemini-4-carbon":
		return []string{"low", "medium", "high"}
	case "gemini-4-hydrogen", "gemini-4-neon":
		return []string{"low", "medium", "high", "xhigh"}
	default:
		return []string{"minimal", "low", "medium", "high", "xhigh"}
	}
}

// An empty level delegates thinking to the selected model.
func ValidateGeminiThinkingLevel(model, level string) error {
	levels := GeminiThinkingLevels(model)
	if level != "" && !slices.Contains(levels, level) {
		return fmt.Errorf("invalid Gemini thinking level %q (choose %s)", level, strings.Join(levels, ", "))
	}
	return nil
}

type GeminiModel struct {
	CachedPerMillion        float64
	ID                      string
	Label                   string
	InputPerMillion         float64
	OutputPerMillion        float64
	ReasoningBilledAsOutput bool
}

type OpenAIModel struct {
	CachedPerMillion float64
	ID               string
	Label            string
	InputPerMillion  float64
	OutputPerMillion float64
}

const (
	DefaultGeminiModel            = "gemini-4-hydrogen"
	DefaultOpenAITranslationModel = "gpt-6.2-sol"
	DefaultOpenAINamesModel       = "gpt-6.2-sol"
	DefaultOpenRouterNamesModel   = "openai/" + DefaultOpenAINamesModel
)

// Standard token prices from https://aistudio.google.com/docs/pricing.
var GeminiModels = []GeminiModel{
	{
		ID:                      DefaultGeminiModel,
		CachedPerMillion:        0.075,
		Label:                   "Gemini 4 Hydrogen",
		InputPerMillion:         1.50,
		OutputPerMillion:        7.50,
		ReasoningBilledAsOutput: true,
	},
	{
		ID:                      "gemini-4-neon",
		CachedPerMillion:        0.15,
		Label:                   "Gemini 4 Neon",
		InputPerMillion:         3.00,
		OutputPerMillion:        15.00,
		ReasoningBilledAsOutput: true,
	},
	{
		ID:                      "gemini-4-carbon",
		CachedPerMillion:        0.20,
		Label:                   "Gemini 4 Carbon",
		InputPerMillion:         4.00,
		OutputPerMillion:        20.00,
		ReasoningBilledAsOutput: true,
	},
	{ID: "gemini-helium", Label: "Gemini Helium", InputPerMillion: 1.50, CachedPerMillion: 0.075, OutputPerMillion: 7.50, ReasoningBilledAsOutput: true},
}

// Standard text prices from https://developers.openai.com/api/docs/pricing
var OpenAIModels = []OpenAIModel{
	{
		ID:               DefaultOpenAINamesModel,
		Label:            "GPT-6.2 Sol",
		InputPerMillion:  2.00,
		OutputPerMillion: 10.00,
		CachedPerMillion: 0.10,
	},
	{ID: "gpt-6-luna", Label: "GPT-6 Luna", InputPerMillion: 0.10, CachedPerMillion: 0.01, OutputPerMillion: 0.50},
}

const (
	DefaultOpenAIInputPerMillion  = 2.50
	DefaultOpenAIOutputPerMillion = 10.00
	WebSearchCostPerCall          = 0.01
)

func GeminiModelIDs() []string {
	ids := make([]string, 0, len(GeminiModels))
	for _, m := range GeminiModels {
		ids = append(ids, m.ID)
	}
	return ids
}

func GeminiPricing(modelID string) (GeminiModel, bool) {
	modelID = strings.TrimPrefix(modelID, "models/")
	for _, m := range GeminiModels {
		if m.ID == modelID {
			return m, true
		}
	}
	return GeminiModel{}, false
}

func OpenAIPricing(modelID string) (OpenAIModel, bool) {
	for _, m := range OpenAIModels {
		if m.ID == modelID {
			return m, true
		}
	}
	return OpenAIModel{
		ID:               "default",
		Label:            "Default OpenAI",
		InputPerMillion:  DefaultOpenAIInputPerMillion,
		OutputPerMillion: DefaultOpenAIOutputPerMillion,
	}, false
}
