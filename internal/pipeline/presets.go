package pipeline

import (
	"fmt"
	"strings"

	"github.com/oukeidos/focst/internal/metadata"
)

// CloudPreset is a shortcut. Custom IDs never have to appear in this list.
type CloudPreset struct {
	ID, Label, DisplayName, Provider, Model, Effort string
}

func (p CloudPreset) Choice() CloudChoice {
	return CloudChoice{Provider: p.Provider, Model: p.Model, Level: p.Effort, PresetLevel: true, Concurrency: 7, MaxTokens: DefaultCloudMaxTokens}
}

func CloudPresets() []CloudPreset {
	return []CloudPreset{
		{"sol", "Sol", "GPT-6.2 Sol", ProviderOpenRouter, "openai/" + metadata.DefaultOpenAITranslationModel, "high"},
		{"luna", "Luna", "GPT-6 Luna", ProviderOpenRouter, "openai/gpt-6-luna", "high"},
		{"helium", "Helium", "Gemini Helium", ProviderGemini, "gemini-helium", "high"},
	}
}

func ResolvePreset(id, provider string) (CloudPreset, error) {
	for _, p := range CloudPresets() {
		if p.ID != id {
			continue
		}
		if provider == "" || provider == p.Provider {
			return p, nil
		}
		if provider == ProviderOpenAI && strings.HasPrefix(p.Model, "openai/") {
			p.Provider = provider
			p.Model = strings.TrimPrefix(p.Model, "openai/")
			return p, nil
		}
		return CloudPreset{}, fmt.Errorf("preset %q is unavailable in %s mode, specify a custom model instead", id, provider)
	}
	return CloudPreset{}, fmt.Errorf("unknown preset %q (choose sol, luna or helium)", id)
}
