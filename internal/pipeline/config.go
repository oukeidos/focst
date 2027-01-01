package pipeline

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/localllm"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/openrouter"
	"github.com/oukeidos/focst/internal/residue"
	"github.com/oukeidos/focst/internal/translator"
	"github.com/oukeidos/focst/internal/userconfig"
)

// Config holds all configuration required for running a translation or repair session.
type Config struct {
	serverPreparation *time.Duration
	RepairOverrides   map[string]bool
	RecoveryHash      [32]byte

	// IO Paths
	InputPath  string
	OutputPath string
	LogPath    string // Optional: for JSONL logs in CLI or specific log file in GUI

	PresetOverrides userconfig.TranslationOverrides
	Instructions    string
	PromptCPL       bool
	LlamaServer     llamaserver.LaunchConfig
	LlamaManager    llamaserver.Manager
	// Provider configuration
	Provider            string
	BaseURL             string
	Model               string
	MaxTokens           int
	APIKey              string
	HTTPReferer         string
	AppTitle            string
	GeminiThinkingLevel string
	// OpenRouterReasoningEnabled controls provider-normalized reasoning for
	// OpenRouter routes. Nil means do not send an explicit enabled value.
	OpenRouterReasoningEnabled   *bool
	ReasoningEffort              string
	OpenRouterReasoningMaxTokens int
	// TranslationTimeout is the per-request timeout for translation calls.
	// Zero disables the per-attempt deadline in every mode.
	TranslationTimeout time.Duration
	// Translation retry policy applies only to main translation chunk calls.
	TranslationRetryAttempts    int
	TranslationRetryBaseBackoff time.Duration
	TranslationRetryMaxBackoff  time.Duration
	TranslationRetryJitter      time.Duration
	// Processing Parameters
	ChunkSize            int
	ContextSize          int
	Concurrency          int
	SentenceAwareChunks  bool
	MinChunkSize         int
	MaxChunkSize         int
	ChunkBoundaryPlanner string

	// Flags
	NoPreprocess      bool
	NoPostprocess     bool
	Overwrite         bool // If true, overwrite output file without asking (CLI mostly)
	ReuseOutputHash   string
	ForceRepair       bool // If true, ignore unusable existing output during repair
	NoLangPreprocess  bool
	NoLangPostprocess bool

	// Languages
	SourceLang string
	TargetLang string

	// names Mapping (Source Name -> Target Name)
	NamesMapping map[string]string
	NamesPath    string

	// Generated glossary. AutoGlossary generates a new glossary before
	// translation; GlossaryPath reuses an existing glossary artifact.
	AutoGlossary         bool
	WindowedGlossary     bool // Explicit legacy OpenRouter window/run options.
	ReviewGlossary       func(context.Context, []glossary.Entry) ([]glossary.Entry, error)
	OnGlossary           func(string)
	GlossaryPath         string
	SaveGlossaryPath     string
	GlossaryArtifactsDir string
	GlossaryRuns         int
	GlossaryWindowChunks int

	// Repair implies detection. Detection by itself never calls a model.
	DetectResidue             bool
	AutoResidueReport         bool
	OnCleanup                 func(done, total int)
	RepairResidue             bool
	ResidueScripts            string
	SaveResidueCandidatesPath string
	ResidueReportPath         string

	// Callbacks
	// OnProgress is called with translation progress updates.
	OnProgress func(translator.TranslationProgress)

	// OnConfirmOverwrite is called when the output file exists.
	// It should return true if the file should be overwritten.
	// If nil, it assumes Overwrite flag accounts for it or it's already checked.
	OnConfirmOverwrite func(path string) bool
}

const (
	ProviderGemini     = "gemini"
	ProviderOpenAI     = "openai"
	ProviderLocal      = "local"
	ProviderOpenRouter = "openrouter"

	DefaultCloudMaxTokens = 32768
	MinConcurrency        = 1
	MaxConcurrency        = 20
	MaxChunkSize          = 200
	MaxContextSize        = 20

	ChunkBoundaryPlannerOff           = "off"
	ChunkBoundaryPlannerDeterministic = "deterministic"
)

func ClampConcurrency(value int) (int, bool) {
	if value < MinConcurrency {
		return MinConcurrency, true
	}
	if value > MaxConcurrency {
		return MaxConcurrency, true
	}
	return value, false
}

func NormalizeProviderName(provider string) string {
	provider = strings.TrimSpace(strings.ToLower(provider))
	switch provider {
	case "":
		return ProviderOpenRouter
	default:
		return provider
	}
}

func (c Config) RequireSourceEcho() bool {
	return c.Provider == ProviderLocal
}

// Normalize applies safe bounds to config values and returns any adjustments.
func (c Config) Normalize() (Config, []string) {
	var notes []string
	c.Provider = NormalizeProviderName(c.Provider)
	c.Instructions = strings.TrimSpace(c.Instructions)

	if c.Provider != ProviderLocal && c.MaxTokens <= 0 {
		c.MaxTokens = DefaultCloudMaxTokens
	}
	switch c.Provider {
	case ProviderOpenAI:
		if c.Model == "" {
			c.Model = metadata.DefaultOpenAITranslationModel
		}
		c.Model = strings.TrimPrefix(c.Model, "openai/")
	case ProviderGemini:
		if c.Model == "" {
			c.Model = metadata.DefaultGeminiModel
		}
		c.Model = strings.TrimPrefix(c.Model, "google/")
	case ProviderOpenRouter:
		if c.BaseURL == "" {
			c.BaseURL = openrouter.OpenRouterBaseURL
		}
		if c.Model == "" {
			c.Model = openrouter.DefaultModel
		}
	case ProviderLocal:
		if c.BaseURL == "" {
			c.BaseURL = localllm.DefaultBaseURL
		}
		if c.Model == "" {
			c.Model = localllm.DefaultModel
		}
		if c.MaxTokens <= 0 {
			c.MaxTokens = localllm.DefaultMaxTokens
		}
	}
	retryPolicy := translator.DefaultRetryPolicy()
	if c.TranslationRetryAttempts == 0 {
		c.TranslationRetryAttempts = retryPolicy.MaxAttempts
	}
	if c.TranslationRetryBaseBackoff == 0 {
		c.TranslationRetryBaseBackoff = retryPolicy.BaseBackoff
	}
	if c.TranslationRetryMaxBackoff == 0 {
		c.TranslationRetryMaxBackoff = retryPolicy.MaxBackoff
	}
	if c.TranslationRetryJitter == 0 {
		c.TranslationRetryJitter = retryPolicy.Jitter
	}
	if c.GlossaryRuns <= 0 {
		c.GlossaryRuns = 3
	}
	if c.GlossaryWindowChunks <= 0 {
		c.GlossaryWindowChunks = 3
	}
	c.ReasoningEffort = strings.ToLower(strings.TrimSpace(c.ReasoningEffort))
	if c.ChunkBoundaryPlanner == "" {
		c.ChunkBoundaryPlanner = ChunkBoundaryPlannerDeterministic
	}
	if c.ChunkBoundaryPlanner == ChunkBoundaryPlannerOff {
		c.SentenceAwareChunks = false
	}
	if clamped, changed := ClampConcurrency(c.Concurrency); changed {
		notes = append(notes, fmt.Sprintf("concurrency clamped from %d to %d (max %d)", c.Concurrency, clamped, MaxConcurrency))
		c.Concurrency = clamped
	}
	if c.ChunkSize > MaxChunkSize {
		notes = append(notes, fmt.Sprintf("chunk-size clamped from %d to %d (max %d)", c.ChunkSize, MaxChunkSize, MaxChunkSize))
		c.ChunkSize = MaxChunkSize
	}
	if c.ContextSize > MaxContextSize {
		notes = append(notes, fmt.Sprintf("context-size clamped from %d to %d (max %d)", c.ContextSize, MaxContextSize, MaxContextSize))
		c.ContextSize = MaxContextSize
	}
	if c.SentenceAwareChunks {
		if c.MinChunkSize <= 0 {
			c.MinChunkSize = c.ChunkSize - 10
			if c.MinChunkSize < 1 {
				c.MinChunkSize = 1
			}
		}
		if c.MaxChunkSize <= 0 {
			c.MaxChunkSize = c.ChunkSize + 10
		}
	}
	if c.MaxChunkSize > MaxChunkSize {
		notes = append(notes, fmt.Sprintf("max-chunk-size clamped from %d to %d (max %d)", c.MaxChunkSize, MaxChunkSize, MaxChunkSize))
		c.MaxChunkSize = MaxChunkSize
	}
	return c, notes
}

// validateModel applies to new requests and to the final restored repair settings.
func (c Config) validateModel() error {
	if err := c.ValidateReasoning(); err != nil {
		return err
	}
	provider := NormalizeProviderName(c.Provider)
	if c.Model == "" {
		return fmt.Errorf("model name is required")
	}
	switch provider {
	case ProviderGemini, ProviderOpenAI:
		modelID := c.Model
		if provider == ProviderGemini {
			modelID = strings.TrimPrefix(modelID, "models/")
		}
		if strings.TrimSpace(modelID) == "" || strings.Contains(modelID, "/") {
			return fmt.Errorf("invalid direct %s model %q", provider, c.Model)
		}
		if c.MaxTokens > 2147483647 {
			return fmt.Errorf("max-tokens out of range")
		}
		if provider == ProviderOpenAI && c.ReasoningEffort == "max" {
			return fmt.Errorf("unsupported OpenAI reasoning effort %q", c.ReasoningEffort)
		}
		if provider == ProviderGemini {
			if err := metadata.ValidateGeminiThinkingLevel(c.Model, c.GeminiThinkingLevel); err != nil {
				return err
			}
		}
	}
	if effort := strings.ToLower(strings.TrimSpace(c.ReasoningEffort)); effort != "" {
		switch effort {
		case "max", "xhigh", "high", "medium", "low", "minimal", "none":
		default:
			return fmt.Errorf("invalid reasoning effort %q (supported: max, xhigh, high, medium, low, minimal, none)", effort)
		}
	}
	return nil
}

// Validate checks if the configuration is valid.
func (c Config) Validate() error {
	provider := NormalizeProviderName(c.Provider)
	if err := c.validateModel(); err != nil {
		return err
	}
	switch provider {
	case ProviderGemini, ProviderOpenAI:
		if strings.TrimSpace(c.APIKey) == "" {
			return fmt.Errorf("API key is required")
		}
		if c.WindowedGlossary {
			return fmt.Errorf("selected feature requires openrouter or local")
		}
	case ProviderLocal:
		if err := c.LlamaServer.ValidateCapacity(c.Concurrency, c.MaxTokens); err != nil {
			return err
		}
		if c.PromptCPL {
			return fmt.Errorf("prompt-cpl requires cloud mode")
		}
	case ProviderOpenRouter:
	default:
		return fmt.Errorf("unsupported provider %q", provider)
	}
	if provider == ProviderOpenRouter {
		if strings.TrimSpace(c.APIKey) == "" {
			return fmt.Errorf("OpenRouter requires an API key from the keychain, --openrouter-env-file, or %s", openrouter.EnvOpenRouterAPIKey)
		}
	}
	if c.ChunkSize <= 0 {
		return fmt.Errorf("chunkSize must be greater than 0, got %d", c.ChunkSize)
	}
	if c.Concurrency <= 0 {
		return fmt.Errorf("concurrency must be greater than 0, got %d", c.Concurrency)
	}
	if c.ContextSize < 0 {
		return fmt.Errorf("contextSize must be 0 or greater, got %d", c.ContextSize)
	}
	if c.TranslationTimeout < 0 {
		return fmt.Errorf("translationTimeout must be 0 or greater, got %s", c.TranslationTimeout)
	}
	if c.TranslationRetryAttempts <= 0 {
		return fmt.Errorf("translationRetryAttempts must be greater than 0, got %d", c.TranslationRetryAttempts)
	}
	if c.TranslationRetryBaseBackoff <= 0 {
		return fmt.Errorf("translationRetryBaseBackoff must be greater than 0, got %s", c.TranslationRetryBaseBackoff)
	}
	if c.TranslationRetryMaxBackoff <= 0 {
		return fmt.Errorf("translationRetryMaxBackoff must be greater than 0, got %s", c.TranslationRetryMaxBackoff)
	}
	if c.TranslationRetryMaxBackoff < c.TranslationRetryBaseBackoff {
		return fmt.Errorf("translationRetryMaxBackoff must be >= translationRetryBaseBackoff, got %s < %s", c.TranslationRetryMaxBackoff, c.TranslationRetryBaseBackoff)
	}
	if c.TranslationRetryJitter < 0 {
		return fmt.Errorf("translationRetryJitter must be 0 or greater, got %s", c.TranslationRetryJitter)
	}

	if c.ReviewGlossary != nil && (!c.AutoGlossary || provider == ProviderLocal || c.WindowedGlossary) {
		return fmt.Errorf("glossary review requires automatic cloud glossary generation")
	}
	if c.AutoGlossary && c.GlossaryPath != "" {
		return fmt.Errorf("--auto-glossary and --glossary-file cannot be used together")
	}
	if c.SaveGlossaryPath != "" && !c.AutoGlossary {
		return fmt.Errorf("--save-glossary requires --auto-glossary")
	}
	if err := c.CheckPaths(); err != nil {
		return err
	}
	if c.GlossaryRuns <= 0 {
		return fmt.Errorf("glossaryRuns must be greater than 0, got %d", c.GlossaryRuns)
	}
	if c.GlossaryWindowChunks <= 0 {
		return fmt.Errorf("glossaryWindowChunks must be greater than 0, got %d", c.GlossaryWindowChunks)
	}
	if c.DetectResidue || c.RepairResidue {
		if _, _, err := residue.ParseScriptList(c.ResidueScripts); err != nil {
			return err
		}
	} else if c.SaveResidueCandidatesPath != "" || c.ResidueReportPath != "" {
		return fmt.Errorf("residue reports require detection or repair")
	}
	if (provider == ProviderLocal || provider == ProviderOpenRouter) && c.BaseURL == "" {
		return fmt.Errorf("base URL is required")
	}
	if c.SentenceAwareChunks {
		if c.MinChunkSize <= 0 {
			return fmt.Errorf("minChunkSize must be greater than 0, got %d", c.MinChunkSize)
		}
		if c.MaxChunkSize <= 0 {
			return fmt.Errorf("maxChunkSize must be greater than 0, got %d", c.MaxChunkSize)
		}
		if c.MinChunkSize > c.MaxChunkSize {
			return fmt.Errorf("minChunkSize must be <= maxChunkSize, got %d > %d", c.MinChunkSize, c.MaxChunkSize)
		}
		if c.ChunkSize < c.MinChunkSize || c.ChunkSize > c.MaxChunkSize {
			return fmt.Errorf("chunkSize must be inside sentence-aware range, got chunkSize=%d range=%d..%d", c.ChunkSize, c.MinChunkSize, c.MaxChunkSize)
		}
	}
	switch c.ChunkBoundaryPlanner {
	case ChunkBoundaryPlannerOff, ChunkBoundaryPlannerDeterministic:
	default:
		return fmt.Errorf("invalid chunk boundary planner: %s", c.ChunkBoundaryPlanner)
	}
	return nil
}

func (c Config) ValidateReasoning() error {
	if c.Provider != ProviderOpenRouter {
		return nil
	}
	effort, budget := c.ReasoningEffort, c.OpenRouterReasoningMaxTokens
	if budget < 0 {
		return fmt.Errorf("reasoning token budget cannot be negative")
	}
	if budget > 0 && effort != "" {
		return fmt.Errorf("choose either --reasoning-effort or --openrouter-reasoning-max-tokens")
	}
	if enabled := c.OpenRouterReasoningEnabled; enabled != nil {
		if !*enabled && (budget > 0 || effort != "" && effort != "none") || *enabled && effort == "none" {
			return fmt.Errorf("--openrouter-reasoning-enabled conflicts with the selected effort or budget")
		}
	}
	return nil
}

func (c Config) OpenRouterReasoningOptions() *openrouter.ReasoningOptions {
	effort := strings.ToLower(strings.TrimSpace(c.ReasoningEffort))
	if c.OpenRouterReasoningEnabled == nil && effort == "" && c.OpenRouterReasoningMaxTokens <= 0 {
		return nil
	}
	return &openrouter.ReasoningOptions{
		Enabled:   c.OpenRouterReasoningEnabled,
		Effort:    effort,
		MaxTokens: c.OpenRouterReasoningMaxTokens,
	}
}

// ValidateRepairRuntime checks only runtime config required for repair.
// Log-derived settings (chunk/concurrency/context/model/lang) are validated on the session log.
func (c Config) ValidateRepairRuntime() error {
	if c.Provider != ProviderLocal && strings.TrimSpace(c.APIKey) == "" {
		return fmt.Errorf("API key is required")
	}
	return nil
}

func (c Config) ChunkPlanOptions() chunker.PlanOptions {
	return chunker.PlanOptions{
		NominalSize:         c.ChunkSize,
		MinSize:             c.MinChunkSize,
		MaxSize:             c.MaxChunkSize,
		ContextSize:         c.ContextSize,
		EnableSentenceAware: c.SentenceAwareChunks && c.ChunkBoundaryPlanner != ChunkBoundaryPlannerOff,
	}
}

// CheckPaths also protects command-only inputs such as an instructions file.
// CLI callers run this before initializing the JSONL logger.
func (c Config) CheckPaths(extraInputs ...string) error {
	inputs := append([]string{c.InputPath, c.NamesPath, c.GlossaryPath,
		c.LlamaServer.ModelPath, c.LlamaServer.MTPPath, c.LlamaServer.ServerBin}, extraInputs...)
	err := files.CheckPaths(inputs, c.OutputPath, c.LogPath, c.LlamaServer.LogFile,
		c.ResidueReportPath, c.SaveResidueCandidatesPath, c.SaveGlossaryPath)
	if err != nil && c.SaveGlossaryPath != "" {
		return fmt.Errorf("checking job paths including --save-glossary: %w", err)
	}
	return err
}
