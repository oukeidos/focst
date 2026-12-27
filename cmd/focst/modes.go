package main

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/oukeidos/focst/internal/auth"
	"github.com/oukeidos/focst/internal/localllm"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/openrouter"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/userconfig"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type modeOptions struct {
	llama                                                                          llamaServerOptions
	preset, mode, baseURL, modelName                                               string
	geminiThinkingLevel                                                            string
	openRouterAPIKey, openRouterEnvFile, openRouterHTTPReferer, openRouterAppTitle string
	openRouterReasoningEnabled, reasoningEffort                                    string
	openRouterReasoningMaxTokens                                                   int
	allowEnv, envOnly                                                              bool
}

func flagChanged(cmd *cobra.Command, name string) bool {
	return cmd != nil && cmd.Flags().Changed(name)
}

func addModeFlags(cmd *cobra.Command, o *modeOptions) {
	cmd.Flags().StringVar(&o.mode, "mode", "", "Translation mode: openrouter (default), gemini, openai, local")
	addProviderFlags(cmd, o)
}

// Repair gets the mode from its log. Names uses a separate search service.
func addProviderFlags(cmd *cobra.Command, o *modeOptions) {
	f := cmd.Flags()
	// Normalize the legacy spelling to one flag, so precedence and repair
	// override detection behave identically for both names.
	f.SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		if name == "local-profile" {
			return "local-preset"
		}
		if name == "openrouter-reasoning-effort" {
			name = "reasoning-effort"
		}
		return pflag.NormalizedName(name)
	})
	if cmd.Name() != "names" {
		f.StringVar(&o.baseURL, "llama-base-url", localllm.DefaultBaseURL, "Local llama.cpp endpoint")
		addLlamaServerFlags(cmd, &o.llama)
	}
	modelDefault := ""
	isTranslation := cmd.Name() == "translate" || cmd.Name() == "focst"
	if isTranslation {
		modelDefault = openrouter.DefaultModel
		f.StringVar(&o.preset, "preset", "", "Cloud preset: sol, luna, helium or a saved preset name")
	}
	if isTranslation || cmd.Name() == "repair" {
		f.StringVar(&o.geminiThinkingLevel, "thinking-level", "", "Thinking level (model-dependent): "+strings.Join(metadata.GeminiThinkingLevels(""), ", ")+" (empty uses the model default)")
	}
	f.StringVar(&o.modelName, "model", modelDefault, "Model ID for this run (default depends on mode)")
	f.StringVar(&o.openRouterAPIKey, "openrouter-api-key", "", "Deprecated: use keychain or an env file")
	_ = f.MarkHidden("openrouter-api-key")
	f.StringVar(&o.openRouterEnvFile, "openrouter-env-file", "", "Private OpenRouter env file; explicit selection must contain a key")
	f.BoolVar(&o.allowEnv, "allow-env", false, "Allow the selected service environment key after keychain")
	f.BoolVar(&o.envOnly, "env-only", false, "Use only the selected service environment key")
	f.StringVar(&o.openRouterHTTPReferer, "openrouter-http-referer", "", "Optional HTTP-Referer attribution")
	f.StringVar(&o.openRouterAppTitle, "openrouter-app-title", "", "Optional X-Title attribution (default focst)")
	if cmd.Name() != "names" {
		f.StringVar(&o.openRouterReasoningEnabled, "openrouter-reasoning-enabled", "", "Reasoning enabled: true, false, or empty")
		f.StringVar(&o.reasoningEffort, "reasoning-effort", "", "Effort for this run: none, minimal, low, medium, high, xhigh, max; empty omits the API field")
		f.IntVar(&o.openRouterReasoningMaxTokens, "openrouter-reasoning-max-tokens", 0, "Reasoning token budget; 0 omits the field")
	}
	if cmd.Name() != "names" {
		f.VisitAll(func(flag *pflag.Flag) {
			if group := flagModes(flag.Name); group != "" {
				flag.Usage = "[" + group + "] " + flag.Usage
			}
		})
	}
}

func resolveCloudSettings(cmd *cobra.Command, o *modeOptions, forNames bool, config userconfig.Config) (pipeline.Config, error) {
	c := pipeline.Config{Provider: pipeline.ProviderOpenRouter, BaseURL: openrouter.OpenRouterBaseURL}
	saved := config.OpenRouter
	var err error
	savedModel, defaultModel := saved.Model, openrouter.DefaultModel
	if forNames {
		savedModel, defaultModel = saved.NamesModel, metadata.DefaultOpenRouterNamesModel
	}
	c.Model = firstNonempty(savedModel, defaultModel)
	if flagChanged(cmd, "model") {
		c.Model = firstNonempty(o.modelName, defaultModel)
	}
	c.ReasoningEffort = o.reasoningEffort
	if !forNames && !flagChanged(cmd, "reasoning-effort") && !flagChanged(cmd, "openrouter-reasoning-enabled") && !flagChanged(cmd, "openrouter-reasoning-max-tokens") {
		c.ReasoningEffort = saved.ReasoningEffort
	}
	c.OpenRouterReasoningEnabled, err = parseOptionalBoolFlag(o.openRouterReasoningEnabled, "--openrouter-reasoning-enabled")
	if err != nil {
		return c, err
	}
	c.OpenRouterReasoningMaxTokens = o.openRouterReasoningMaxTokens
	switch c.ReasoningEffort {
	case "", "max", "xhigh", "high", "medium", "low", "minimal", "none":
	default:
		return c, fmt.Errorf("invalid reasoning effort %q", c.ReasoningEffort)
	}
	return c, c.ValidateReasoning()
}

func authorize(c *pipeline.Config, o *modeOptions) error {
	switch c.Provider {
	case pipeline.ProviderLocal:
		return nil
	case pipeline.ProviderGemini, pipeline.ProviderOpenAI:
		key, _, err := resolveAPIKey(c.Provider, o.allowEnv, o.envOnly)
		c.APIKey = key
		return err
	case pipeline.ProviderOpenRouter:
	// Resolve only OpenRouter credentials below.
	default:
		return fmt.Errorf("unsupported mode %q", c.Provider)
	}
	key, values, err := resolveCloudKey(o)
	if err != nil {
		return err
	}
	c.APIKey = key
	c.HTTPReferer = firstNonempty(o.openRouterHTTPReferer, values[openrouter.EnvOpenRouterHTTPReferer], os.Getenv(openrouter.EnvOpenRouterHTTPReferer))
	c.AppTitle = firstNonempty(o.openRouterAppTitle, values[openrouter.EnvOpenRouterAppTitle], os.Getenv(openrouter.EnvOpenRouterAppTitle), "focst")
	return nil
}

func firstNonempty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func resolveCloudKey(o *modeOptions) (string, map[string]string, error) {
	path := firstNonempty(o.openRouterEnvFile, os.Getenv(openrouter.EnvOpenRouterEnvFile))
	if o.envOnly {
		if o.openRouterAPIKey != "" || path != "" {
			return "", nil, fmt.Errorf("--env-only cannot be combined with an explicit API key or env file (including OPENROUTER_ENV_FILE)")
		}
		if key, ok := getEnvKey("openrouter"); ok {
			return key, nil, nil
		}
		return "", nil, fmt.Errorf("--env-only requires OPENROUTER_API_KEY")
	}
	if key := strings.TrimSpace(o.openRouterAPIKey); key != "" {
		return key, nil, nil
	}
	read := func(path string) (string, map[string]string, error) {
		values, err := readOpenRouterEnvFile(path)
		if err != nil {
			return "", nil, err
		}
		key := strings.TrimSpace(values[openrouter.EnvOpenRouterAPIKey])
		if key == "" {
			return "", nil, fmt.Errorf("selected OpenRouter env file contains no API key: %s", path)
		}
		return key, values, nil
	}
	if path != "" {
		return read(path)
	}
	key, err := auth.KeychainKey("openrouter")
	if err != nil {
		return "", nil, err
	}
	if key != "" {
		return key, nil, nil
	}
	if o.allowEnv {
		if key, ok := getEnvKey("openrouter"); ok {
			return key, nil, nil
		}
	}
	if isTerminal(int(os.Stdin.Fd())) {
		key, err := promptForKey("OpenRouter API key: ")
		if err != nil {
			return "", nil, err
		}
		if key = strings.TrimSpace(key); key != "" {
			return key, nil, nil
		}
	}
	return "", nil, fmt.Errorf("OpenRouter API key required: run 'focst env setup --service openrouter', select --openrouter-env-file, or use --env-only")
}

func effectiveMode(cmd *cobra.Command, explicit, saved string) (string, error) {
	if !flagChanged(cmd, "mode") {
		explicit = firstNonempty(saved, pipeline.ProviderOpenRouter)
	}
	return explicit, userconfig.CheckMode(explicit)
}

// Label flags and enforce the same restrictions before requesting credentials.
func flagModes(name string) string {
	switch name {
	case "thinking-level":
		return "gemini"
	case "local-preset", "mtp-path", "llama-base-url", "llama-server-mode", "llama-server-bin", "model-path", "llama-host", "llama-port", "ctx-size", "parallel", "threads", "cache-ram", "llama-arg", "keep-llama-server", "llama-load-timeout", "llama-log-file":
		return "local"
	case "reasoning-effort":
		return "openrouter/openai"
	case "prompt-cpl":
		return "openrouter/gemini/openai"
	case "auto-glossary", "save-glossary", "glossary-file", "repair-residue", "residue-scripts", "save-residue-candidates", "residue-report":
		return "openrouter/local"
	case "allow-env", "env-only":
		return "gemini/openrouter/openai"
	}
	if strings.HasPrefix(name, "openrouter-") {
		return "openrouter"
	}
	if strings.HasPrefix(name, "glossary-") {
		return "openrouter/local"
	}
	return ""
}

func checkFlags(cmd *cobra.Command, mode string) error {
	// CLI values supplied explicitly must pass the same bounds as GUI entries.
	for _, b := range []struct {
		name     string
		min, max int
	}{
		{"max-tokens", 1, 0}, {"concurrency", 1, pipeline.MaxConcurrency},
		{"chunk-size", 1, pipeline.MaxChunkSize}, {"context-size", 0, pipeline.MaxContextSize},
		{"min-chunk-size", 0, pipeline.MaxChunkSize}, {"max-chunk-size", 0, pipeline.MaxChunkSize},
		{"translation-retry-attempts", 0, 2147483647}, {"llama-port", 1, 65535}, {"threads", 0, 0},
		{"glossary-runs", 1, 0}, {"glossary-window-chunks", 1, 0}, {"runs", 1, 0}, {"window-chunks", 1, 0},
	} {
		if !flagChanged(cmd, b.name) {
			continue
		}
		n, err := cmd.Flags().GetInt(b.name)
		if err != nil {
			return err
		}
		if b.max > 0 && (n < b.min || n > b.max) {
			return fmt.Errorf("--%s must be between %d and %d", b.name, b.min, b.max)
		}
		if n < b.min {
			return fmt.Errorf("--%s must be at least %d", b.name, b.min)
		}
	}
	if flagChanged(cmd, "llama-load-timeout") {
		if d, _ := cmd.Flags().GetDuration("llama-load-timeout"); d <= 0 {
			return fmt.Errorf("--llama-load-timeout must be positive")
		}
	}
	var err error
	cmd.Flags().Visit(func(f *pflag.Flag) {
		modes := flagModes(f.Name)
		if err == nil && modes != "" && !slices.Contains(strings.Split(modes, "/"), mode) {
			err = fmt.Errorf("--%s requires %s mode", f.Name, modes)
		}
	})
	return err
}

func translationPreset(name, mode string) (pipeline.CloudChoice, error) {
	for _, pr := range pipeline.CloudPresets() {
		if pr.ID == name {
			p, err := pipeline.ResolvePreset(name, mode)
			return p.Choice(), err
		}
	}
	saved, err := pipeline.LoadSavedPresets()
	if err != nil {
		return pipeline.CloudChoice{}, err
	}
	p, ok := saved[name]
	if !ok {
		return p, fmt.Errorf("unknown preset %q (choose sol, luna, helium or a saved preset name)", name)
	}
	if mode != "" && mode != p.Provider {
		return p, fmt.Errorf("saved preset %q requires %s mode", name, p.Provider)
	}
	return p, nil
}

func modeSettings(cmd *cobra.Command, o *modeOptions, recorded string) (pipeline.Config, error) {
	var cfg pipeline.Config
	saved, _, err := userconfig.LoadDefault()
	if err != nil {
		return cfg, err
	}
	var preset pipeline.CloudChoice
	if o.preset != "" {
		explicit := ""
		if flagChanged(cmd, "mode") {
			explicit = o.mode
			if explicit == "" {
				return cfg, fmt.Errorf("empty mode")
			}
		}
		preset, err = translationPreset(o.preset, explicit)
		if err != nil {
			return cfg, err
		}
		if flagChanged(cmd, "model") && o.modelName != preset.Model && o.modelName != "openai/"+preset.Model && o.modelName != "google/"+preset.Model {
			preset.Level = ""
		}
		saved.Mode = preset.Provider
		switch preset.Provider {
		case pipeline.ProviderOpenRouter:
			saved.OpenRouter.Model = preset.Model
			saved.OpenRouter.ReasoningEffort = preset.Level
		case pipeline.ProviderOpenAI:
			saved.OpenAI.Model = preset.Model
			saved.OpenAI.ReasoningEffort = preset.Level
		case pipeline.ProviderGemini:
			saved.Gemini.Model = preset.Model
			saved.Gemini.ThinkingLevel = preset.Level
		}
	}
	if o.llama.profile != "" && o.preset == "" {
		saved.Mode = pipeline.ProviderLocal
	}
	mode := recorded
	if mode == "" {
		mode, err = effectiveMode(cmd, o.mode, saved.Mode)
		if err != nil {
			return cfg, err
		}
	}
	if err := checkFlags(cmd, mode); err != nil {
		return cfg, err
	}
	if (mode == pipeline.ProviderGemini || mode == pipeline.ProviderOpenAI) && cmd.Parent() != nil && (cmd.Parent().Name() == "glossary" || cmd.Parent().Name() == "residue") {
		return cfg, fmt.Errorf("choose --mode openrouter or local for this operation")
	}
	cfg.Provider = mode
	if flagChanged(cmd, "model") && strings.TrimSpace(o.modelName) == "" {
		return cfg, fmt.Errorf("--model cannot be empty")
	}
	switch mode {
	case pipeline.ProviderOpenRouter:
		cfg, err = resolveCloudSettings(cmd, o, false, saved)
	case pipeline.ProviderOpenAI:
		cfg.Model = firstNonempty(saved.OpenAI.Model, metadata.DefaultOpenAITranslationModel)
		if flagChanged(cmd, "model") {
			cfg.Model = o.modelName
		}
		cfg.Model = strings.TrimPrefix(cfg.Model, "openai/")
		if cfg.Model == "" {
			return cfg, fmt.Errorf("empty OpenAI model ID")
		}
		cfg.ReasoningEffort = saved.OpenAI.ReasoningEffort
		if flagChanged(cmd, "reasoning-effort") {
			cfg.ReasoningEffort = o.reasoningEffort
		}
	case pipeline.ProviderGemini:
		cfg.Model = firstNonempty(saved.Gemini.Model, metadata.DefaultGeminiModel)
		if flagChanged(cmd, "model") {
			cfg.Model = o.modelName
		}
		if flagChanged(cmd, "thinking-level") {
			cfg.GeminiThinkingLevel = o.geminiThinkingLevel
		} else if recorded == "" {
			cfg.GeminiThinkingLevel = saved.Gemini.ThinkingLevel
		}
		cfg.Model = strings.TrimPrefix(cfg.Model, "google/")
		if cfg.Model == "" {
			return cfg, fmt.Errorf("empty Gemini model ID")
		}
		model := cfg.Model
		if recorded != "" && !flagChanged(cmd, "model") {
			// Repair restores the model from its log before opening the client.
			model = ""
		}
		if err := metadata.ValidateGeminiThinkingLevel(model, cfg.GeminiThinkingLevel); err != nil {
			return cfg, err
		}
	case pipeline.ProviderLocal:
		if o.llama.profile != "" {
			return profileSettings(cmd, o)
		}
		cfg.Model = firstNonempty(saved.Local.Model, localllm.DefaultModel)
		if saved.Local.Model == "" && o.llama.mode == "start" && !flagChanged(cmd, "llama-base-url") {
			cfg.Model = "local-model"
		}
		if flagChanged(cmd, "model") {
			cfg.Model = o.modelName
		}
		cfg.LlamaServer, err = buildLlamaLaunchConfig(cmd, o.llama, cfg.Model, o.baseURL, saved.Local)
		cfg.BaseURL = cfg.LlamaServer.BaseURL
	}
	if recorded == "" && (cmd.Name() == "translate" || cmd.Name() == "focst") {
		if o.preset != "" {
			cfg.Concurrency, cfg.MaxTokens, cfg.PromptCPL = preset.Concurrency, preset.MaxTokens, preset.PromptCPL
		} else {
			applyTranslationDefaults(cmd, &cfg)
		}
	}
	return cfg, err
}

// Explicit omission, a saved preference or a separate reasoning budget takes precedence.
func applyTranslationDefaults(cmd *cobra.Command, cfg *pipeline.Config) {
	if cfg.Provider != pipeline.ProviderOpenRouter && cfg.Provider != pipeline.ProviderOpenAI {
		return
	}
	if flagChanged(cmd, "reasoning-effort") || cfg.ReasoningEffort != "" ||
		cfg.OpenRouterReasoningEnabled != nil || cfg.OpenRouterReasoningMaxTokens != 0 {
		return
	}
	switch strings.TrimPrefix(cfg.Model, "openai/") {
	case metadata.DefaultOpenAITranslationModel, "gpt-6-luna":
		cfg.ReasoningEffort = "high"
	}
}
