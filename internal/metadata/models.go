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
	ID                      string
	Label                   string
	InputPerMillion         float64
	OutputPerMillion        float64
	ReasoningBilledAsOutput bool
}

type OpenAIModel struct {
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
		Label:                   "Gemini 4 Hydrogen",
		InputPerMillion:         1.50,
		OutputPerMillion:        7.50,
		ReasoningBilledAsOutput: true,
	},
	{
		ID:                      "gemini-4-neon",
		Label:                   "Gemini 4 Neon",
		InputPerMillion:         3.00,
		OutputPerMillion:        15.00,
		ReasoningBilledAsOutput: true,
	},
	{
		ID:                      "gemini-4-carbon",
		Label:                   "Gemini 4 Carbon",
		InputPerMillion:         4.00,
		OutputPerMillion:        20.00,
		ReasoningBilledAsOutput: true,
	},
}

var OpenAIModels = []OpenAIModel{
	{
		ID:               DefaultOpenAINamesModel,
		Label:            "GPT-6.2 Sol",
		InputPerMillion:  2.00,
		OutputPerMillion: 10.00,
	},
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
