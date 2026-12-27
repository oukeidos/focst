package pipeline

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/userconfig"
)

// CloudChoice contains only translation settings. Credentials stay with the provider.
type CloudChoice struct {
	Provider, Model, Level string
	Concurrency, MaxTokens int
	PromptCPL              bool
	PresetLevel            bool
}

func (c CloudChoice) Config() (Config, error) {
	cfg := Config{Provider: c.Provider, Model: strings.TrimSpace(c.Model), Concurrency: c.Concurrency, MaxTokens: c.MaxTokens, PromptCPL: c.PromptCPL}
	switch c.Provider {
	case ProviderGemini:
		cfg.GeminiThinkingLevel = c.Level
	case ProviderOpenAI, ProviderOpenRouter:
		cfg.ReasoningEffort = c.Level
	default:
		return cfg, fmt.Errorf("select a cloud provider")
	}
	if cfg.Model == "" || cfg.Concurrency < 1 || cfg.Concurrency > MaxConcurrency || cfg.MaxTokens < 1 {
		return cfg, fmt.Errorf("enter a model ID, 1–20 concurrent requests and a positive output limit")
	}
	check := cfg
	check.APIKey = "validation-only"
	check.ChunkSize = 100
	check, _ = check.Normalize()
	if err := check.Validate(); err != nil {
		return cfg, err
	}
	cfg.Model = check.Model
	return cfg, nil
}

type SavedPresets map[string]CloudChoice

func (p SavedPresets) Names() []string { return slices.Sorted(maps.Keys(p)) }

func (p SavedPresets) CheckName(name, replacing string) error {
	if name == "" || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("enter a preset name")
	}
	if strings.EqualFold(name, "Custom") {
		return fmt.Errorf("reserved preset name")
	}
	for _, b := range CloudPresets() {
		if strings.EqualFold(name, b.ID) || strings.EqualFold(name, b.Label) || strings.EqualFold(name, b.DisplayName) {
			return fmt.Errorf("reserved preset name")
		}
	}
	for existing := range p {
		if existing != replacing && strings.EqualFold(existing, name) {
			return fmt.Errorf("preset name already in use")
		}
	}
	return nil
}

func savedPresetsPath() (string, error) {
	path, err := userconfig.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "cloud-presets.json"), nil
}

func LoadSavedPresets() (SavedPresets, error) {
	path, err := savedPresetsPath()
	if err != nil {
		return nil, err
	}
	p := SavedPresets{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &p); err != nil || p == nil {
		return nil, fmt.Errorf("invalid preset file %s", path)
	}
	for name, choice := range p {
		if err := p.CheckName(name, name); err != nil {
			return nil, fmt.Errorf("preset %q: %w", name, err)
		}
		if _, err := choice.Config(); err != nil {
			return nil, fmt.Errorf("preset %q: %w", name, err)
		}
	}
	return p, nil
}

// Change creates (from empty), updates, renames or deletes (to empty) a preset.
// Only publish the new in-memory selection after the file was replaced.
func (p SavedPresets) Change(from, to string, choice CloudChoice) error {
	current, err := LoadSavedPresets()
	if err != nil {
		return err
	}
	if p == nil || !maps.Equal(current, p) {
		return fmt.Errorf("cloud presets changed on disk, reopen Settings")
	}
	if _, exists := p[from]; from != "" && !exists {
		return fmt.Errorf("unknown preset %q", from)
	}
	if to != "" || from == "" {
		if err := p.CheckName(to, from); err != nil {
			return err
		}
		cfg, err := choice.Config()
		if err != nil {
			return err
		}
		choice.Model = cfg.Model
		current[to] = choice
	}
	if from != to {
		delete(current, from)
	}
	path, err := savedPresetsPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	if err := files.AtomicWrite(path, append(data, '\n'), 0600); err != nil {
		return err
	}
	delete(p, from)
	if to != "" {
		p[to] = choice
	}
	return nil
}
