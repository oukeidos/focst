package metadata

import (
	"reflect"
	"testing"
)

func TestGeminiModelIDs(t *testing.T) {
	want := []string{
		"gemini-4-hydrogen",
		"gemini-4-neon",
		"gemini-4-carbon",
		"gemini-helium",
	}
	if got := GeminiModelIDs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("GeminiModelIDs() = %v, want %v", got, want)
	}
}

func TestGeminiThinkingLevels(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  []string
	}{
		{"gemini-4-hydrogen", []string{"low", "medium", "high", "xhigh"}},
		{"gemini-4-neon", []string{"low", "medium", "high", "xhigh"}},
		{"gemini-4-carbon", []string{"low", "medium", "high"}},
		{"gemini-helium", []string{"minimal", "low", "medium", "high", "xhigh"}},
	} {
		if got := GeminiThinkingLevels(tc.model); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s levels = %v, want %v", tc.model, got, tc.want)
		}
		if err := ValidateGeminiThinkingLevel(tc.model, ""); err != nil {
			t.Errorf("%s default: %v", tc.model, err)
		}
	}
}

func TestGeminiPricing(t *testing.T) {
	tests := []struct {
		model      string
		wantInput  float64
		wantOutput float64
	}{
		{model: "gemini-4-hydrogen", wantInput: 1.50, wantOutput: 7.50},
		{model: "gemini-4-neon", wantInput: 3.00, wantOutput: 15.00},
		{model: "gemini-4-carbon", wantInput: 4.00, wantOutput: 20.00},
	}
	for _, tc := range tests {
		t.Run(tc.model, func(t *testing.T) {
			m, ok := GeminiPricing(tc.model)
			if !ok {
				t.Fatalf("expected pricing for %q", tc.model)
			}
			if m.InputPerMillion != tc.wantInput || m.OutputPerMillion != tc.wantOutput {
				t.Fatalf("GeminiPricing(%q) = input %.2f, output %.2f; want input %.2f, output %.2f", tc.model, m.InputPerMillion, m.OutputPerMillion, tc.wantInput, tc.wantOutput)
			}
		})
	}
}

func TestGeminiPricing_UnknownHasNoFallback(t *testing.T) {
	m, ok := GeminiPricing("unknown-model")
	if ok {
		t.Fatalf("expected no pricing for unknown model")
	}
	if !reflect.DeepEqual(m, GeminiModel{}) {
		t.Fatalf("unexpected pricing for unknown model: %+v", m)
	}
}

func TestOpenAIPricing_Default(t *testing.T) {
	m, ok := OpenAIPricing("unknown-model")
	if ok {
		t.Fatalf("expected default pricing for unknown model")
	}
	if m.InputPerMillion != DefaultOpenAIInputPerMillion || m.OutputPerMillion != DefaultOpenAIOutputPerMillion {
		t.Fatalf("unexpected default openai pricing: %+v", m)
	}
}

func TestOpenAIPricing(t *testing.T) {
	m, ok := OpenAIPricing("gpt-6.2-sol")
	if !ok {
		t.Fatal("expected pricing for gpt-6.2-sol")
	}
	if m.InputPerMillion != 2.00 || m.OutputPerMillion != 10.00 {
		t.Fatalf("unexpected gpt-6.2-sol pricing: %+v", m)
	}
}

func TestGeminiPricing_RemovedModelsHaveNoPricing(t *testing.T) {
	for _, id := range []string{
		"gemini-3-flash-preview", "gemini-3-pro-preview", "gemini-3.8-flash",
		"gemini-3.5-flash-lite", "gemini-3.1-pro-preview", "gemini-4-argon",
	} {
		if _, ok := GeminiPricing(id); ok {
			t.Fatalf("expected no pricing for removed model %q", id)
		}
	}
}
