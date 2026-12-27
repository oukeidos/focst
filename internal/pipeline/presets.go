package pipeline

import (
	"fmt"
	"strings"

	"github.com/oukeidos/focst/internal/metadata"
)

// CloudPreset is a shortcut. Custom IDs never have to appear in this list.
type CloudPreset struct {
	ID, Label, Provider, Model, Effort string
}

func CloudPresets() []CloudPreset {
	return []CloudPreset{
		{"sol", "Sol", ProviderOpenRouter, "openai/" + metadata.DefaultOpenAITranslationModel, "high"},
		{"luna", "Luna", ProviderOpenRouter, "openai/gpt-6-luna", "high"},
		{"helium", "Helium", ProviderGemini, "gemini-helium", "high"},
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
