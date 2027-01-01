package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oukeidos/focst/internal/cleanup"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/openrouter"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/prompt"
	"github.com/oukeidos/focst/internal/translator"
	"github.com/oukeidos/focst/internal/userconfig"
	"github.com/spf13/cobra"
)

type translateOptions struct {
	instructions, instructionsFile, instructionsPreset string
	promptCPL                                          bool
	modeOptions
	maxTokens                   int
	translationTimeout          time.Duration
	translationRetryAttempts    int
	translationRetryBaseBackoff time.Duration
	translationRetryMaxBackoff  time.Duration
	translationRetryJitter      time.Duration
	chunkSize                   int
	contextSize                 int
	concurrency                 int
	noSentenceAwareChunks       bool
	minChunkSize                int
	maxChunkSize                int
	chunkBoundaryPlanner        string
	yes                         bool
	logFilePath                 string
	namesPath                   string
	autoGlossary                bool
	reviewGlossary              bool
	saveGlossaryPath            string
	glossaryFilePath            string
	glossaryArtifactsDir        string
	glossaryRuns                int
	glossaryWindowChunks        int
	detectResidue               bool
	repairResidue               bool
	residueScripts              string
	saveResidueCandidatesPath   string
	residueReportPath           string
	noPreprocess                bool
	noPostprocess               bool
	noLangPreprocess            bool
	noLangPostprocess           bool
	sourceLangCode              string
	targetLangCode              string
	debug                       bool
}

func applyTranslationLimits(cmd *cobra.Command, opts *translateOptions, cfg *pipeline.Config) {
	if flagChanged(cmd, "prompt-cpl") {
		cfg.PromptCPL = opts.promptCPL
	}
	if flagChanged(cmd, "max-tokens") || cfg.MaxTokens == 0 {
		cfg.MaxTokens = opts.maxTokens
	}
	if cfg.Provider == pipeline.ProviderLocal && !flagChanged(cmd, "concurrency") {
		cfg.Concurrency = max(1, cfg.Concurrency)
	} else if flagChanged(cmd, "concurrency") || cfg.Concurrency == 0 {
		cfg.Concurrency = opts.concurrency
	}
}

const (
	defaultChunkSize   = 100
	defaultContextSize = 5
)

// Start with CLI defaults. Only explicit flags take precedence over a preset,
// including false, zero and sub-second timeouts.
func applyTranslationOptions(cmd *cobra.Command, opts *translateOptions, cfg *pipeline.Config) error {
	cfg.ChunkSize, cfg.ContextSize = defaultChunkSize, defaultContextSize
	cfg.SentenceAwareChunks = true
	cfg.AutoGlossary = cfg.Provider != pipeline.ProviderLocal
	cfg.DetectResidue = true
	cfg.ApplyPresetOverrides()
	if flagChanged(cmd, "chunk-size") {
		cfg.ChunkSize = opts.chunkSize
	}
	if flagChanged(cmd, "context-size") {
		cfg.ContextSize = opts.contextSize
	}
	if flagChanged(cmd, "min-chunk-size") {
		cfg.MinChunkSize = opts.minChunkSize
	}
	if flagChanged(cmd, "max-chunk-size") {
		cfg.MaxChunkSize = opts.maxChunkSize
	}
	if flagChanged(cmd, "no-sentence-aware-chunks") {
		cfg.SentenceAwareChunks = !opts.noSentenceAwareChunks
	}
	cfg.ChunkBoundaryPlanner = opts.chunkBoundaryPlanner
	if cfg.ChunkBoundaryPlanner == pipeline.ChunkBoundaryPlannerOff {
		cfg.SentenceAwareChunks = false
	}
	if flagChanged(cmd, "translation-timeout") {
		cfg.TranslationTimeout = opts.translationTimeout
	}
	if flagChanged(cmd, "translation-retry-attempts") {
		cfg.TranslationRetryAttempts = opts.translationRetryAttempts
	}
	if flagChanged(cmd, "no-preprocess") {
		cfg.NoPreprocess = opts.noPreprocess
	}
	if flagChanged(cmd, "no-postprocess") {
		cfg.NoPostprocess = opts.noPostprocess
	}
	if flagChanged(cmd, "no-lang-preprocess") {
		cfg.NoLangPreprocess = opts.noLangPreprocess
	}
	if flagChanged(cmd, "no-lang-postprocess") {
		cfg.NoLangPostprocess = opts.noLangPostprocess
	}
	cfg.SaveGlossaryPath = opts.saveGlossaryPath
	cfg.GlossaryPath = opts.glossaryFilePath
	cfg.WindowedGlossary = windowedGlossary(cmd, cfg.Provider)
	if flagChanged(cmd, "auto-glossary") {
		cfg.AutoGlossary = opts.autoGlossary
	} else if cfg.GlossaryPath != "" {
		cfg.AutoGlossary = false
	}
	if opts.reviewGlossary {
		cfg.ReviewGlossary = reviewGlossary
	}
	if !opts.detectResidue && (opts.repairResidue || flagChanged(cmd, "residue-scripts")) {
		return fmt.Errorf("cannot combine --detect-residue=false with repair or writing system selection")
	}
	if flagChanged(cmd, "detect-residue") || flagChanged(cmd, "repair-residue") || flagChanged(cmd, "residue-scripts") {
		cfg.DetectResidue = opts.detectResidue
	}
	if !cfg.DetectResidue || flagChanged(cmd, "repair-residue") {
		cfg.RepairResidue = opts.repairResidue
	}
	cfg.ResidueScripts = opts.residueScripts
	cfg.SaveResidueCandidatesPath = opts.saveResidueCandidatesPath
	cfg.ResidueReportPath = opts.residueReportPath
	return nil
}

func newTranslateCmd() *cobra.Command {
	opts := translateOptions{}
	cmd := &cobra.Command{
		Use:   "translate <input.srt> <output.srt>",
		Short: "Translate subtitle files using OpenRouter, Gemini, OpenAI or llama.cpp",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) < 2 {
				_ = cmd.Usage()
				return fmt.Errorf("input and output files are required")
			}
			return runTranslate(cmd, args, &opts)
		},
		SilenceUsage: true,
	}

	cmd.SetUsageTemplate(subcommandUsageTemplate)
	addTranslateFlags(cmd, &opts)
	return cmd
}

func (opts *translateOptions) resolveInstructions(cmd *cobra.Command) (string, error) {
	text := opts.instructions
	switch {
	case flagChanged(cmd, "instructions-file"):
		data, err := os.ReadFile(opts.instructionsFile)
		if err != nil {
			return "", fmt.Errorf("read translation instructions: %w", err)
		}
		text = strings.TrimPrefix(string(data), "\uFEFF")
	case flagChanged(cmd, "instructions-preset"):
		s, err := userconfig.LoadInstructions()
		if err != nil {
			return "", err
		}
		var ok bool
		text, ok = s.Presets[opts.instructionsPreset]
		if !ok {
			return "", fmt.Errorf("unknown instruction preset %q", opts.instructionsPreset)
		}
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", fmt.Errorf("translation instructions must be UTF-8 text")
	}
	return strings.TrimSpace(text), nil
}

func addTranslateFlags(cmd *cobra.Command, opts *translateOptions) {
	cmd.Flags().StringVar(&opts.instructions, "instructions", "", "Add guidance to every translation chunk")
	cmd.Flags().StringVar(&opts.instructionsFile, "instructions-file", "", "Read translation guidance from a UTF-8 text file")
	cmd.Flags().StringVar(&opts.instructionsPreset, "instructions-preset", "", "Use a named instruction preset from Settings")
	cmd.MarkFlagsMutuallyExclusive("instructions", "instructions-file", "instructions-preset")
	cmd.Flags().IntVar(&opts.maxTokens, "max-tokens", 0, "Maximum generated tokens per request (32768 cloud, 8192 local)")
	cmd.Flags().DurationVar(&opts.translationTimeout, "translation-timeout", 0, "Timeout per translation attempt (e.g. 120s, 0 disables)")
	cmd.Flags().IntVar(&opts.translationRetryAttempts, "translation-retry-attempts", 0, "Maximum attempts per chunk including the first (0 uses 3)")
	cmd.Flags().DurationVar(&opts.translationRetryBaseBackoff, "translation-retry-base-delay", 0, "Base retry delay for translation (0 uses 2s)")
	cmd.Flags().DurationVar(&opts.translationRetryMaxBackoff, "translation-retry-max-delay", 0, "Maximum retry delay for translation (0 uses 60s)")
	cmd.Flags().DurationVar(&opts.translationRetryJitter, "translation-retry-jitter", 0, "Maximum jitter for translation retries (0 uses 1s)")
	cmd.Flags().IntVar(&opts.chunkSize, "chunk-size", defaultChunkSize, "Number of segments per chunk")
	cmd.Flags().IntVar(&opts.contextSize, "context-size", defaultContextSize, "Number of context segments before/after")
	cmd.Flags().IntVar(&opts.concurrency, "concurrency", 7, "Concurrent requests (1-20, 7 for cloud, 1 for local)")
	cmd.Flags().BoolVar(&opts.promptCPL, "prompt-cpl", false, "Ask the model to respect the target language character limit per line")
	cmd.Flags().BoolVar(&opts.noSentenceAwareChunks, "no-sentence-aware-chunks", false, "Use exact fixed-size chunks without sentence-aware boundary planning")
	cmd.Flags().IntVar(&opts.minChunkSize, "min-chunk-size", 0, "Minimum target chunk size for sentence-aware planning (default: chunk-size - 10)")
	cmd.Flags().IntVar(&opts.maxChunkSize, "max-chunk-size", 0, "Maximum target chunk size for sentence-aware planning (default: chunk-size + 10)")
	cmd.Flags().StringVar(&opts.chunkBoundaryPlanner, "chunk-boundary-planner", pipeline.ChunkBoundaryPlannerDeterministic, "Boundary planner: deterministic or off")
	cmd.Flags().BoolVarP(&opts.yes, "yes", "y", false, "Overwrite output file without asking")
	cmd.Flags().StringVar(&opts.logFilePath, "log-file", "", "Path to save machine-readable JSONL logs")
	cmd.Flags().StringVar(&opts.namesPath, "names", "", "Path to character name mapping JSON file")
	cmd.Flags().BoolVar(&opts.autoGlossary, "auto-glossary", false, "Generate a glossary (on by default in cloud modes, off in local mode). Use --auto-glossary=false to skip")
	cmd.Flags().BoolVar(&opts.reviewGlossary, "review-glossary", false, "Review, edit or remove cloud glossary entries before translating")
	cmd.Flags().StringVar(&opts.saveGlossaryPath, "save-glossary", "", "Path to save the generated glossary JSON")
	cmd.Flags().StringVar(&opts.glossaryFilePath, "glossary-file", "", "Path to an existing glossary JSON file to use")
	cmd.Flags().StringVar(&opts.glossaryArtifactsDir, "glossary-artifacts", "", "Use windowed extraction and save debug artifacts here")
	cmd.Flags().IntVar(&opts.glossaryRuns, "glossary-runs", 3, "Use windowed extraction with this many runs per window")
	cmd.Flags().IntVar(&opts.glossaryWindowChunks, "glossary-window-chunks", 3, "Use windowed extraction with this many chunks per window")
	cmd.Flags().BoolVar(&opts.detectResidue, "detect-residue", true, "Check translated cues offline for untranslated text (use --detect-residue=false to disable)")
	cmd.Flags().BoolVar(&opts.repairResidue, "repair-residue", false, "Repair detected source text after translation (use --repair-residue=false to override a preset)")
	cmd.Flags().StringVar(&opts.residueScripts, "residue-scripts", "auto", "Unicode scripts to scan for source residue, comma-separated, or auto")
	cmd.Flags().StringVar(&opts.saveResidueCandidatesPath, "save-residue-candidates", "", "Path to save detected residue candidates JSON")
	cmd.Flags().StringVar(&opts.residueReportPath, "residue-report", "", "Path to save the residue check or repair Markdown report")
	cmd.Flags().BoolVar(&opts.noPreprocess, "no-preprocess", false, "Disable all preprocessing (bracket removal, symbol filtering)")
	cmd.Flags().BoolVar(&opts.noLangPreprocess, "no-lang-preprocess", false, "Disable language-specific preprocessing only")
	cmd.Flags().BoolVar(&opts.noPostprocess, "no-postprocess", false, "Disable all post-processing (punctuation, timing correction)")
	cmd.Flags().BoolVar(&opts.noLangPostprocess, "no-lang-postprocess", false, "Disable language-specific post-processing only")
	cmd.Flags().StringVar(&opts.sourceLangCode, "source", "ja", "Source language code or English name (see focst list)")
	cmd.Flags().StringVar(&opts.targetLangCode, "target", "ko", "Target language code or English name (see focst list)")
	cmd.Flags().BoolVar(&opts.debug, "debug", false, "Enable debug logging")
	addModeFlags(cmd, &opts.modeOptions)
}

func runTranslate(cmd *cobra.Command, args []string, opts *translateOptions) error {
	if err := resolveLanguages(&opts.sourceLangCode, &opts.targetLangCode, false); err != nil {
		return err
	}
	if len(args) < 2 {
		return fmt.Errorf("input and output files are required")
	}
	if len(args) > 2 {
		fmt.Fprintf(os.Stderr, "Warning: expected 2 arguments but got %d. Did you forget quotes around file paths?\n", len(args))
		fmt.Fprintf(os.Stderr, "  Using input: %s\n", args[0])
		fmt.Fprintf(os.Stderr, "  Using output: %s\n", args[1])
	}
	if err := validateSubtitlePathExtensions(args[0], args[1]); err != nil {
		return err
	}

	cfg, err := modeSettings(cmd, &opts.modeOptions, "")
	if err != nil {
		return err
	}
	cfg.Instructions, err = opts.resolveInstructions(cmd)
	if err != nil {
		return err
	}
	applyTranslationLimits(cmd, opts, &cfg)
	var nameMapping map[string]string
	if opts.namesPath != "" {
		nameMapping, err = loadNamesMapping(opts.namesPath, opts.sourceLangCode, opts.targetLangCode)
		if err != nil {
			return err
		}
	}
	cfg.InputPath = args[0]
	cfg.OutputPath = args[1]
	cfg.LogPath = opts.logFilePath
	cfg.TranslationRetryBaseBackoff = opts.translationRetryBaseBackoff
	cfg.TranslationRetryMaxBackoff = opts.translationRetryMaxBackoff
	cfg.TranslationRetryJitter = opts.translationRetryJitter
	cfg.Overwrite = opts.yes
	cfg.SourceLang = opts.sourceLangCode
	cfg.TargetLang = opts.targetLangCode
	cfg.NamesMapping = nameMapping
	cfg.NamesPath = opts.namesPath
	if err := applyTranslationOptions(cmd, opts, &cfg); err != nil {
		return err
	}
	if opts.reviewGlossary && !isTerminal(int(os.Stdin.Fd())) {
		return fmt.Errorf("--review-glossary requires an interactive terminal")
	}
	cfg.GlossaryArtifactsDir = opts.glossaryArtifactsDir
	cfg.GlossaryRuns = opts.glossaryRuns
	cfg.GlossaryWindowChunks = opts.glossaryWindowChunks
	cfg.OnProgress = func(p translator.TranslationProgress) {
		switch p.State {
		case translator.StateCompleted:
			logger.Info("Chunk completed", "index", p.ChunkIndex, "total", p.TotalChunks)
		case translator.StateInProgress:
			logger.Warn("Chunk retry", "index", p.ChunkIndex, "attempt", p.Attempt, "error", p.Error)
		}
	}
	cfg.OnConfirmOverwrite = func(path string) bool {
		confirmed, err := prompt.DefaultConfirmer().ConfirmOverwrite(path, opts.yes)
		if err != nil {
			logger.Error("Overwrite confirmation failed", "error", err)
			return false
		}
		return confirmed
	}

	// Validate file paths and option combinations before prompting for credentials.
	check, _ := cfg.Normalize()
	check.APIKey = "validation-only"
	if err := check.Validate(); err != nil {
		return err
	}
	if err := cfg.CheckPaths(opts.instructionsFile, opts.credentialFile()); err != nil {
		return err
	}
	logLevel := logger.LevelInfo
	if opts.debug {
		logLevel = logger.LevelDebug
	}
	var logFileW io.Writer
	if opts.logFilePath != "" {
		f, err := os.OpenFile(opts.logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return fmt.Errorf("failed to open log file: %w", err)
		}
		cleanup.Register(f.Close)
		logFileW = f
	}
	logger.Init(logLevel, logFileW)

	if err := authorize(&cfg, &opts.modeOptions); err != nil {
		return err
	}
	ctx, stop := signalContext()
	defer stop()
	result, err := pipeline.RunTranslation(ctx, cfg)

	// Always print stats (even on partial success)
	printStats(cfg.Provider, result.Usage, result.Timing, cfg.Model)
	if result.SubtitleTiming != nil {
		fmt.Println(result.SubtitleTiming.Summary())
	}
	if result.Cleanup != nil {
		fmt.Println(result.Cleanup.Details(cfg.Provider, cfg.Model))
	}

	if err != nil {
		if ctx.Err() != nil {
			logger.Warn("Translation canceled", "error", err)
			return ctx.Err()
		}
		return err
	}

	return translationStatusError(result)
}

func readOpenRouterEnvFile(path string) (map[string]string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to stat OpenRouter env file: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("OpenRouter env file is a directory: %s", path)
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("refusing to read OpenRouter env file %s: permissions must not allow group or other access", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open OpenRouter env file: %w", err)
	}
	defer file.Close()

	allowed := map[string]bool{
		openrouter.EnvOpenRouterAPIKey:      true,
		openrouter.EnvOpenRouterHTTPReferer: true,
		openrouter.EnvOpenRouterAppTitle:    true,
	}
	values := map[string]string{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("invalid OpenRouter env file line %d: expected KEY=VALUE", lineNumber)
		}
		key = strings.TrimSpace(key)
		if !allowed[key] {
			continue
		}
		parsed, err := parseEnvValue(value)
		if err != nil {
			return nil, fmt.Errorf("invalid OpenRouter env file line %d: %w", lineNumber, err)
		}
		values[key] = parsed
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read OpenRouter env file: %w", err)
	}
	return values, nil
}

func parseEnvValue(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if strings.HasPrefix(value, `"`) {
		return strconv.Unquote(value)
	}
	if strings.HasPrefix(value, "'") {
		if len(value) < 2 || !strings.HasSuffix(value, "'") {
			return "", fmt.Errorf("unterminated single-quoted value")
		}
		return value[1 : len(value)-1], nil
	}
	if idx := strings.Index(value, " #"); idx >= 0 {
		value = strings.TrimSpace(value[:idx])
	}
	return value, nil
}

func parseOptionalBoolFlag(value, flagName string) (*bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto", "default", "provider-default", "omit", "omitted":
		return nil, nil
	case "true", "t", "1", "yes", "y", "on", "enable", "enabled":
		parsed := true
		return &parsed, nil
	case "false", "f", "0", "no", "n", "off", "disable", "disabled":
		parsed := false
		return &parsed, nil
	default:
		return nil, fmt.Errorf("%s must be true, false, or empty/default; got %q", flagName, value)
	}
}

func translationStatusError(result pipeline.TranslationResult) error {
	switch result.Status {
	case pipeline.TranslationStatusSuccess:
		return nil
	case pipeline.TranslationStatusSkipped:
		return nil
	case pipeline.TranslationStatusPartialSuccess, pipeline.TranslationStatusFailure:
		if result.RecoveryLogPath != "" {
			return fmt.Errorf("translation finished with status: %s (recovery log: %s)", result.Status, result.RecoveryLogPath)
		}
		return fmt.Errorf("translation finished with status: %s", result.Status)
	default:
		return fmt.Errorf("translation finished with unknown status: %q", result.Status)
	}
}

var supportedSubtitleExtensions = map[string]struct{}{
	".srt":  {},
	".vtt":  {},
	".ssa":  {},
	".ass":  {},
	".ttml": {},
	".stl":  {},
}

const supportedSubtitleExtensionsLabel = ".srt, .vtt, .ssa, .ass, .ttml, .stl"

func validateSubtitlePathExtensions(inputPath, outputPath string) error {
	if err := validateSubtitleExtension("input", inputPath); err != nil {
		return err
	}
	if err := validateSubtitleExtension("output", outputPath); err != nil {
		return err
	}
	return nil
}

func validateSubtitleExtension(kind, path string) error {
	ext := strings.ToLower(filepath.Ext(path))
	if _, ok := supportedSubtitleExtensions[ext]; ok {
		return nil
	}
	if ext == "" {
		ext = "(none)"
	}
	return fmt.Errorf("unsupported %s extension %q (supported: %s)", kind, ext, supportedSubtitleExtensionsLabel)
}
