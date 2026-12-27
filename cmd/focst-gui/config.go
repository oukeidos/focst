package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/names"
	"github.com/oukeidos/focst/internal/pipeline"
)

type AppConfig struct {
	SourceLang   string
	TargetLang   string
	Selection    selection
	LastDict     string
	NamesMapping map[string]string

	// Advanced Settings
	ChunkSize, ContextSize, MinCues, MaxCues int
	FixedChunks                              bool
	Attempts, TimeoutSeconds                 int
	NamesProvider, NamesModel                string

	NoPreprocess        bool
	NoPostprocess       bool
	NoLangPreprocess    bool
	NoLangPostprocess   bool
	ExtractionMaxTokens int
}

const (
	maxChunkSizeGUI     = 200
	maxContextSizeGUI   = 20
	maxExtractionTokens = names.MaxOutputTokens
)

func (a *focstApp) loadConfig() {
	prefs := fyne.CurrentApp().Preferences()

	a.config.SourceLang = prefs.StringWithFallback("SourceLang", "ja")
	a.config.TargetLang = prefs.StringWithFallback("TargetLang", "ko")
	a.config.Selection = loadSelection(prefs)
	a.config.LastDict = prefs.String("LastDict")
	a.config.NamesMapping = make(map[string]string)

	// Advanced
	a.config.loadOptions(prefs)
	a.config.ChunkSize = prefs.IntWithFallback("ChunkSize", 100)
	if a.config.ChunkSize < 1 {
		a.config.ChunkSize = 100
	}
	if a.config.ChunkSize > maxChunkSizeGUI {
		logger.Warn("Chunk size clamped", "requested", a.config.ChunkSize, "effective", maxChunkSizeGUI)
		a.config.ChunkSize = maxChunkSizeGUI
		prefs.SetInt("ChunkSize", a.config.ChunkSize)
	}
	a.config.ContextSize = prefs.IntWithFallback("ContextSize", 5)
	if a.config.ContextSize < 0 {
		a.config.ContextSize = 5
	}
	if a.config.ContextSize > maxContextSizeGUI {
		logger.Warn("Context size clamped", "requested", a.config.ContextSize, "effective", maxContextSizeGUI)
		a.config.ContextSize = maxContextSizeGUI
		prefs.SetInt("ContextSize", a.config.ContextSize)
	}
	a.config.NoPreprocess = prefs.BoolWithFallback("NoPreprocess", false)
	a.config.NoPostprocess = prefs.BoolWithFallback("NoPostprocess", false)
	a.config.NoLangPreprocess = prefs.BoolWithFallback("NoLangPreprocess", false)
	a.config.NoLangPostprocess = prefs.BoolWithFallback("NoLangPostprocess", false)
	a.config.ExtractionMaxTokens = prefs.IntWithFallback("ExtractionMaxTokens", 16384)
	if a.config.ExtractionMaxTokens < 1 {
		a.config.ExtractionMaxTokens = 16384
	}
	if a.config.ExtractionMaxTokens > maxExtractionTokens {
		logger.Warn("Extraction max tokens clamped", "requested", a.config.ExtractionMaxTokens, "effective", maxExtractionTokens)
		a.config.ExtractionMaxTokens = maxExtractionTokens
		prefs.SetInt("ExtractionMaxTokens", a.config.ExtractionMaxTokens)
	}

	if a.config.LastDict != "" && a.config.LastDict != "None (Empty)" {
		home, _ := os.UserHomeDir()
		path := filepath.Join(home, ".focst", "names", a.config.LastDict+".json")
		sourceCode, targetCode := a.getDictionaryMeta(a.config.LastDict)
		if sourceCode == "" {
			sourceCode = a.config.SourceLang
		}
		if targetCode == "" {
			targetCode = a.config.TargetLang
		}
		if mapping, err := names.LoadMappingFile(path, sourceCode, targetCode); err == nil {
			a.config.NamesMapping = mapping
		} else {
			logger.Error("Failed to load dictionary", "path", path, "source", sourceCode, "target", targetCode, "error", err)
		}
	}

	// Ensure names directory exists
	home, _ := os.UserHomeDir()
	namesDir := filepath.Join(home, ".focst", "names")
	os.MkdirAll(namesDir, 0700)
}

func (a *focstApp) saveConfig() {
	prefs := fyne.CurrentApp().Preferences()
	prefs.SetString("SourceLang", a.config.SourceLang)
	prefs.SetString("TargetLang", a.config.TargetLang)
	data, _ := json.Marshal(a.config.Selection)
	prefs.SetString("TranslationSelection", string(data))
	a.refreshIdle()
	prefs.SetString("LastDict", a.config.LastDict)

	// Advanced
	a.config.saveOptions(prefs)
	prefs.SetInt("ChunkSize", a.config.ChunkSize)
	prefs.SetInt("ContextSize", a.config.ContextSize)
	prefs.SetBool("NoPreprocess", a.config.NoPreprocess)
	prefs.SetBool("NoPostprocess", a.config.NoPostprocess)
	prefs.SetBool("NoLangPreprocess", a.config.NoLangPreprocess)
	prefs.SetBool("NoLangPostprocess", a.config.NoLangPostprocess)
	prefs.SetInt("ExtractionMaxTokens", a.config.ExtractionMaxTokens)
}

type cloudChoice struct {
	Provider, Model, Level string
	Concurrency, MaxTokens int
	PromptCPL              bool
	PresetLevel            bool
}

type selection struct {
	Local         bool
	Profile       string
	Cloud, Custom cloudChoice
}

func presetChoice(p pipeline.CloudPreset) cloudChoice {
	return cloudChoice{Provider: p.Provider, Model: p.Model, Level: p.Effort, PresetLevel: true, Concurrency: 7, MaxTokens: pipeline.DefaultCloudMaxTokens}
}

func loadSelection(p fyne.Preferences) selection {
	var s selection
	if raw := p.String("TranslationSelection"); raw != "" && json.Unmarshal([]byte(raw), &s) == nil && s.Cloud.Model != "" {
		// Older preferences did not record whether the level came from a preset.
		if !strings.Contains(raw, `"PresetLevel"`) {
			for _, choice := range []*cloudChoice{&s.Cloud, &s.Custom} {
				for _, pr := range pipeline.CloudPresets() {
					if resolved, err := pipeline.ResolvePreset(pr.ID, choice.Provider); err == nil {
						legacy := presetChoice(resolved)
						legacy.PresetLevel = false
						if legacy == *choice {
							choice.PresetLevel = true
						}
					}
				}
			}
		}
		return s
	}
	s = selection{Cloud: presetChoice(pipeline.CloudPresets()[0])}
	// Preserve a previously configured direct Google route and its exact model.
	if old := p.String("Model"); old != "" {
		n, _ := pipeline.ClampConcurrency(p.IntWithFallback("Concurrency", 7))
		level := p.String("ThinkingLevel")
		if metadata.ValidateGeminiThinkingLevel(old, level) != nil {
			level = ""
		}
		s.Cloud = cloudChoice{Provider: pipeline.ProviderGemini, Model: old, Level: level, Concurrency: n, MaxTokens: pipeline.DefaultCloudMaxTokens, PromptCPL: p.Bool("PromptCPL")}
		s.Custom = s.Cloud
	}
	return s
}

func (c cloudChoice) config() (pipeline.Config, error) {
	cfg := pipeline.Config{Provider: c.Provider, Model: strings.TrimSpace(c.Model), Concurrency: c.Concurrency, MaxTokens: c.MaxTokens, PromptCPL: c.PromptCPL}
	switch c.Provider {
	case pipeline.ProviderGemini:
		cfg.GeminiThinkingLevel = c.Level
	case pipeline.ProviderOpenAI, pipeline.ProviderOpenRouter:
		cfg.ReasoningEffort = c.Level
	default:
		return cfg, fmt.Errorf("select a cloud provider")
	}
	if cfg.Model == "" || cfg.Concurrency < 1 || cfg.Concurrency > 20 || cfg.MaxTokens < 1 {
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

func (s selection) config() (pipeline.Config, error) {
	if !s.Local {
		return s.Cloud.config()
	}
	profiles, err := llamaserver.LoadProfiles()
	if err != nil {
		return pipeline.Config{}, err
	}
	p, ok := profiles[s.Profile]
	if !ok {
		return pipeline.Config{}, fmt.Errorf("select or create a local profile in Settings")
	}
	return localConfig(s.Profile, p)
}

func localConfig(name string, p llamaserver.Profile) (pipeline.Config, error) {
	if err := p.Validate(); err != nil {
		return pipeline.Config{}, err
	}
	l := p.Launch
	l.Profile = name
	if l.Mode == llamaserver.ModeStart {
		if strings.TrimSpace(l.ModelPath) == "" {
			return pipeline.Config{}, fmt.Errorf("select a GGUF model")
		}
		l.BaseURL = llamaserver.BaseURL(l.Host, l.Port)
	}
	l.KeepAlive = p.StayLoaded
	return pipeline.Config{Provider: pipeline.ProviderLocal, Model: l.ModelAlias, LlamaServer: l, BaseURL: l.BaseURL, MaxTokens: p.MaxTokens, Concurrency: p.Concurrency}, nil
}
