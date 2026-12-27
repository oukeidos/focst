package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/oukeidos/focst/internal/cleanup"
	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/openrouter"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/prompt"
	"github.com/oukeidos/focst/internal/translation"
	"github.com/spf13/cobra"
)

var runGlossaryExtractionPipeline = pipeline.RunGlossaryExtraction

type glossaryOptions struct {
	modeOptions
	maxTokens             int
	translationTimeout    time.Duration
	chunkSize             int
	contextSize           int
	noSentenceAwareChunks bool
	minChunkSize          int
	maxChunkSize          int
	chunkBoundaryPlanner  string
	sourceLangCode        string
	targetLangCode        string
	runs                  int
	windowChunks          int
	artifactsDir          string
	logFilePath           string
	yes                   bool
	noPreprocess          bool
	noLangPreprocess      bool
	debug                 bool
}

func newGlossaryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "glossary",
		Short: "Generate and inspect glossary artifacts",
	}
	cmd.SetUsageTemplate(subcommandUsageTemplate)
	cmd.AddCommand(newGlossaryExtractCmd())
	return cmd
}

func newGlossaryExtractCmd() *cobra.Command {
	opts := glossaryOptions{}
	cmd := &cobra.Command{
		Use:   "extract <input.srt> <glossary.json>",
		Short: "Extract a glossary without translating",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) < 2 {
				_ = cmd.Usage()
				return fmt.Errorf("input subtitle and glossary output are required")
			}
			return runGlossaryExtract(cmd, args, &opts)
		},
		SilenceUsage: true,
	}
	cmd.SetUsageTemplate(subcommandUsageTemplate)
	addGlossaryExtractFlags(cmd, &opts)
	return cmd
}

func addGlossaryExtractFlags(cmd *cobra.Command, opts *glossaryOptions) {
	cmd.Flags().IntVar(&opts.maxTokens, "max-tokens", 0, "Maximum generated tokens per request (32768 cloud, 8192 local)")
	cmd.Flags().DurationVar(&opts.translationTimeout, "translation-timeout", openrouter.DefaultTranslationTimeout, "Timeout per glossary request; 0 disables the timeout")
	cmd.Flags().IntVar(&opts.chunkSize, "chunk-size", 100, "Number of segments per translation chunk")
	cmd.Flags().IntVar(&opts.contextSize, "context-size", 5, "Number of context segments before/after")
	cmd.Flags().BoolVar(&opts.noSentenceAwareChunks, "no-sentence-aware-chunks", false, "Use exact fixed-size chunks without sentence-aware boundary planning")
	cmd.Flags().IntVar(&opts.minChunkSize, "min-chunk-size", 0, "Minimum target chunk size for sentence-aware planning (default: chunk-size - 10)")
	cmd.Flags().IntVar(&opts.maxChunkSize, "max-chunk-size", 0, "Maximum target chunk size for sentence-aware planning (default: chunk-size + 10)")
	cmd.Flags().StringVar(&opts.chunkBoundaryPlanner, "chunk-boundary-planner", pipeline.ChunkBoundaryPlannerDeterministic, "Boundary planner: deterministic or off")
	cmd.Flags().StringVar(&opts.sourceLangCode, "source", "ja", "Source language code or English name (see focst list)")
	cmd.Flags().StringVar(&opts.targetLangCode, "target", "ko", "Target language code or English name (see focst list)")
	cmd.Flags().IntVar(&opts.runs, "glossary-runs", 3, "Use windowed extraction with this many runs per window")
	cmd.Flags().IntVar(&opts.windowChunks, "glossary-window-chunks", 3, "Use windowed extraction with this many chunks per window")
	cmd.Flags().StringVar(&opts.artifactsDir, "glossary-artifacts", "", "Use windowed extraction and save debug artifacts here")
	cmd.Flags().StringVar(&opts.logFilePath, "log-file", "", "Path to save machine-readable JSONL logs")
	cmd.Flags().BoolVarP(&opts.yes, "yes", "y", false, "Overwrite glossary output file without asking")
	cmd.Flags().BoolVar(&opts.noPreprocess, "no-preprocess", false, "Disable all preprocessing")
	cmd.Flags().BoolVar(&opts.noLangPreprocess, "no-lang-preprocess", false, "Disable language-specific preprocessing only")
	cmd.Flags().BoolVar(&opts.debug, "debug", false, "Enable debug logging")
	addModeFlags(cmd, &opts.modeOptions)
}

func runGlossaryExtract(cmd *cobra.Command, args []string, opts *glossaryOptions) error {
	if err := resolveLanguages(&opts.sourceLangCode, &opts.targetLangCode, false); err != nil {
		return err
	}
	if err := validateSubtitleExtension("input", args[0]); err != nil {
		return err
	}
	if opts.logFilePath != "" {
		if err := files.RejectSymlinkPath(opts.logFilePath); err != nil {
			return err
		}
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

	cfg, err := modeSettings(cmd, &opts.modeOptions, "")
	if err == nil {
		err = authorize(&cfg, &opts.modeOptions)
	}
	if err != nil {
		return err
	}
	cfg.InputPath = args[0]
	cfg.OutputPath = args[1]
	if flagChanged(cmd, "max-tokens") || cfg.MaxTokens == 0 {
		cfg.MaxTokens = opts.maxTokens
	}
	cfg.TranslationTimeout = opts.translationTimeout
	cfg.ChunkSize = opts.chunkSize
	cfg.ContextSize = opts.contextSize
	cfg.Concurrency = 1
	cfg.SentenceAwareChunks = !opts.noSentenceAwareChunks && opts.chunkBoundaryPlanner != pipeline.ChunkBoundaryPlannerOff
	cfg.MinChunkSize = opts.minChunkSize
	cfg.MaxChunkSize = opts.maxChunkSize
	cfg.ChunkBoundaryPlanner = opts.chunkBoundaryPlanner
	cfg.NoPreprocess = opts.noPreprocess
	cfg.NoLangPreprocess = opts.noLangPreprocess
	cfg.SourceLang = opts.sourceLangCode
	cfg.TargetLang = opts.targetLangCode
	cfg.WindowedGlossary = windowedGlossary(cmd, cfg.Provider)
	cfg.GlossaryRuns = opts.runs
	cfg.GlossaryWindowChunks = opts.windowChunks
	cfg.GlossaryArtifactsDir = opts.artifactsDir
	cfg.Overwrite = opts.yes
	cfg.OnConfirmOverwrite = func(path string) bool {
		confirmed, err := prompt.DefaultConfirmer().ConfirmOverwrite(path, opts.yes)
		if err != nil {
			logger.Error("Overwrite confirmation failed", "error", err)
			return false
		}
		return confirmed
	}

	ctx, stop := signalContext()
	defer stop()
	started := time.Now()
	result, err := runGlossaryExtractionPipeline(ctx, cfg)
	printStats(cfg.Provider, result.Usage, translation.Timing{Elapsed: time.Since(started)}, cfg.Model)
	if err != nil {
		if ctx.Err() != nil {
			logger.Warn("Glossary extraction canceled", "error", err)
			return ctx.Err()
		}
		return err
	}
	return nil
}

// Preserve explicit OpenRouter window/run settings from earlier releases.
func windowedGlossary(cmd *cobra.Command, provider string) bool {
	return provider == pipeline.ProviderOpenRouter && (flagChanged(cmd, "glossary-runs") || flagChanged(cmd, "glossary-window-chunks") || flagChanged(cmd, "glossary-artifacts"))
}

func reviewGlossary(ctx context.Context, entries []glossary.Entry) ([]glossary.Entry, error) {
	return reviewTerms(ctx, entries, os.Stdin, os.Stderr)
}

func reviewTerms(ctx context.Context, entries []glossary.Entry, input io.Reader, out io.Writer) ([]glossary.Entry, error) {
	for i, e := range entries {
		fmt.Fprintf(out, "%4d  %s → %s\n", i+1, e.Source, e.Rendering)
	}
	fmt.Fprintln(out, "Enter a row number and replacement text to edit. Enter just a number to remove it.")
	fmt.Fprintln(out, "Press Enter to translate, type skip to omit the glossary or cancel to stop.")
	scanner := bufio.NewScanner(input)
	for {
		fmt.Fprint(out, "> ")
		line := make(chan string, 1)
		go func() {
			defer close(line)
			if scanner.Scan() {
				line <- scanner.Text()
			}
		}()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case text, ok := <-line:
			if !ok {
				return nil, fmt.Errorf("glossary review ended before confirmation")
			}
			text = strings.TrimSpace(text)
			switch text {
			case "cancel":
				return nil, context.Canceled
			case "skip":
				return nil, nil
			case "":
				return glossary.CloudEntries(entries, nil), nil
			}
			id, value, _ := strings.Cut(text, " ")
			n, err := strconv.Atoi(id)
			if err != nil || n < 1 || n > len(entries) {
				fmt.Fprintln(out, "Enter a listed row number.")
				continue
			}
			entries[n-1].Rendering = strings.TrimSpace(value)
		}
	}
}
