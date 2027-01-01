package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"fyne.io/fyne/v2"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/names"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/userconfig"
)

type AppConfig struct {
	Instructions      userconfig.InstructionSettings
	instructionsError error
	SourceLang        string
	TargetLang        string
	Selection         selection
	LastDict          string
	NamesMapping      map[string]string

	// Advanced Settings
	CloudGlossary, LocalGlossary, ReviewGlossary bool
	CleanupMode, CleanupScripts                  string
	SaveCleanupReport                            bool
	ChunkSize, ContextSize, MinCues, MaxCues     int
	FixedChunks                                  bool
	Attempts, TimeoutSeconds                     int
	NamesProvider, NamesModel                    string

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

	a.config.SourceLang = language.CanonicalCode(prefs.StringWithFallback("SourceLang", "ja"))
	a.config.TargetLang = language.CanonicalCode(prefs.StringWithFallback("TargetLang", "ko"))
	a.config.Selection = loadSelection(prefs)
	a.config.Instructions, a.config.instructionsError = userconfig.LoadInstructions()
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

	if a.config.LastDict != "" && a.config.LastDict != emptyDictionaryName {
		mapping, err := a.loadDictionary(a.config.LastDict)
		if err != nil {
			logger.Warn("Dictionary not activated", "detail", err)
			a.config.LastDict = emptyDictionaryName
		} else {
			a.config.NamesMapping = mapping
		}
	}

	// Ensure names directory exists
	home, _ := os.UserHomeDir()
	namesDir := filepath.Join(home, ".focst", "names")
	os.MkdirAll(namesDir, 0700)
}

func (a *focstApp) saveConfig() {
	prefs := fyne.CurrentApp().Preferences()
	if src, dst, err := language.Pair(a.config.SourceLang, a.config.TargetLang); err == nil {
		prefs.SetString("SourceLang", src.Code)
		prefs.SetString("TargetLang", dst.Code)
		prefs.SetString("LastDict", a.config.LastDict)
	}
	a.config.Selection.save(prefs)
	a.refreshIdle()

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

type cloudChoice = pipeline.CloudChoice

type selection struct {
	Local     bool
	Profile   string
	CloudName string
	Cloud     cloudChoice
	// Only the name goes into preferences. Pin the profile reviewed in this
	// instance so another instance cannot silently redirect a pending job.
	localProfile *llamaserver.Profile
}

func (s *selection) selectProfile(name string, profile llamaserver.Profile) {
	s.Profile = name
	s.localProfile = nil
	if name != "" {
		s.localProfile = &profile
	}
}

func (s selection) save(p fyne.Preferences) {
	data, _ := json.Marshal(s)
	p.SetString("TranslationSelection", string(data))
}

func loadSelection(p fyne.Preferences) selection {
	var stored struct {
		selection
		Custom *cloudChoice // Only present in preferences with the retired slot.
	}
	if raw := p.String("TranslationSelection"); raw != "" && json.Unmarshal([]byte(raw), &stored) == nil && stored.Cloud.Model != "" {
		s := stored.selection
		if s.Profile != "" {
			if profiles, err := llamaserver.LoadProfiles(); err == nil {
				if profile, ok := profiles[s.Profile]; ok {
					s.selectProfile(s.Profile, profile)
				}
			}
		}
		// Retire the old Google selection copied into both fields by migration.
		// Keep explicitly edited settings and named presets, even for the same model.
		if stored.Custom != nil && s.CloudName == "" && s.Cloud == *stored.Custom && s.Cloud == legacyGoogleChoice(p) {
			s.Cloud = pipeline.CloudPresets()[0].Choice()
		}
		// Older preferences did not record whether the level came from a preset.
		if !strings.Contains(raw, `"PresetLevel"`) {
			for _, pr := range pipeline.CloudPresets() {
				if resolved, err := pipeline.ResolvePreset(pr.ID, s.Cloud.Provider); err == nil {
					legacy := resolved.Choice()
					legacy.PresetLevel = false
					if legacy == s.Cloud {
						s.Cloud.PresetLevel = true
					}
				}
			}
		}
		if s.CloudName != "" {
			saved, err := pipeline.LoadSavedPresets()
			if choice, ok := saved[s.CloudName]; err == nil && ok {
				s.Cloud = choice
			} else {
				// Keep the last working settings if the shared file disappeared.
				s.CloudName = ""
			}
		}
		if s.CloudName == "" && stored.CloudName == "" {
			s.importCloudPreset(p)
		}
		if stored.Custom != nil {
			s.save(p)
		}
		return s
	}
	if old := legacyGoogleChoice(p); old.Model != "" {
		s := selection{Cloud: old}
		s.importCloudPreset(p)
		return s
	}
	return selection{Cloud: pipeline.CloudPresets()[0].Choice()}
}

// Preserve the last unnamed cloud configuration from older versions as a
// named preset. Never write over an existing preset or a damaged store.
func (s *selection) importCloudPreset(p fyne.Preferences) {
	for _, preset := range pipeline.CloudPresets() {
		if s.Cloud == preset.Choice() {
			return
		}
	}
	saved, err := pipeline.LoadSavedPresets()
	if err != nil {
		logger.Warn("Could not load cloud presets for migration", "error", err)
		return
	}
	name := availablePresetName(saved, "Imported cloud preset")
	if err := saved.Change("", name, s.Cloud); err != nil {
		logger.Warn("Could not import cloud preset", "error", err)
		return
	}
	s.CloudName = name
	s.Cloud = saved[name]
	s.save(p)
}

func legacyGoogleChoice(p fyne.Preferences) cloudChoice {
	if old := p.String("Model"); old != "" {
		n, _ := pipeline.ClampConcurrency(p.IntWithFallback("Concurrency", 7))
		level := p.String("ThinkingLevel")
		if metadata.ValidateGeminiThinkingLevel(old, level) != nil {
			level = ""
		}
		return cloudChoice{Provider: pipeline.ProviderGemini, Model: old, Level: level, Concurrency: n, MaxTokens: pipeline.DefaultCloudMaxTokens, PromptCPL: p.Bool("PromptCPL")}
	}
	return cloudChoice{}
}

func (s selection) config() (pipeline.Config, error) {
	if !s.Local {
		if s.CloudName == "" {
			s.Cloud.Overrides = userconfig.TranslationOverrides{}
		}
		return s.Cloud.Config()
	}
	profiles, err := llamaserver.LoadProfiles()
	if err != nil {
		return pipeline.Config{}, err
	}
	p, ok := profiles[s.Profile]
	if !ok {
		return pipeline.Config{}, fmt.Errorf("select or create a local preset in Settings")
	}
	if s.localProfile != nil && !reflect.DeepEqual(*s.localProfile, p) {
		return pipeline.Config{}, fmt.Errorf("the local preset changed on disk. Reopen Settings and check the server before starting")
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
	return pipeline.Config{
		Provider: pipeline.ProviderLocal, Model: l.ModelAlias, LlamaServer: l, BaseURL: l.BaseURL,
		MaxTokens: p.MaxTokens, Concurrency: p.Concurrency, PresetOverrides: p.Overrides,
	}, nil
}
