package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/oukeidos/focst/internal/logger"

	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/translator"
	"github.com/spf13/cobra"
)

var (
	runRepairPipeline    = pipeline.RunRepair
	printRepairStatsFunc = printStats
)

type repairOptions struct {
	modeOptions
	namesPath                string
	forceRepair, reuseOutput bool
	translationTimeout       time.Duration
	debug                    bool
}

func newRepairCmd() *cobra.Command {
	opts := repairOptions{}
	cmd := &cobra.Command{
		Use:   "repair <session_log.json>",
		Short: "Resume a failed translation using a session log",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) < 1 {
				_ = cmd.Usage()
				return fmt.Errorf("session_log.json is required")
			}
			return runRepair(cmd, args, &opts)
		},
		SilenceUsage: true,
	}

	cmd.SetUsageTemplate(subcommandUsageTemplate)
	cmd.Flags().StringVar(&opts.namesPath, "names", "", "Original names file for a session with an in-memory dictionary")
	cmd.Flags().BoolVar(&opts.forceRepair, "force-repair", false, "Translate all chunks again. Incomplete retries preserve the original session and save new progress separately")
	cmd.Flags().BoolVar(&opts.reuseOutput, "reuse-output", false, "Use edited or unverified partial output and save the result separately")
	cmd.MarkFlagsMutuallyExclusive("reuse-output", "force-repair")
	cmd.Flags().DurationVar(&opts.translationTimeout, "translation-timeout", 0, "Override the saved per-attempt timeout (e.g. 120s, 0 disables)")
	cmd.Flags().BoolVar(&opts.debug, "debug", false, "Enable debug logging")
	addProviderFlags(cmd, &opts.modeOptions)
	return cmd
}

func runRepair(cmd *cobra.Command, args []string, opts *repairOptions) error {

	logPath := args[0]

	logLevel := logger.LevelInfo
	if opts.debug {
		logLevel = logger.LevelDebug
	}
	logger.Init(logLevel, nil)
	log, hash, err := recovery.LoadSessionLogWithHash(logPath)
	if err != nil {
		return err
	}
	if err := log.Validate(); err != nil {
		return err
	}
	opts.llama.repairMaxTokens, opts.llama.repairConcurrency = log.MaxTokens, log.Concurrency
	cfg, err := modeSettings(cmd, &opts.modeOptions, log.Provider)
	if err != nil {
		return err
	}
	cfg.RecoveryHash = hash
	if opts.reuseOutput {
		plan, err := recovery.PlanOutput(logPath, log, false)
		if err != nil {
			return err
		}
		cfg.ReuseOutputHash = plan.ReuseHash
	}
	if opts.namesPath != "" {
		if log.NamesID == "" || log.NamesPath != "" {
			return fmt.Errorf("--names requires a session with an in-memory dictionary")
		}
		cfg.NamesPath = opts.namesPath
		cfg.NamesMapping, err = loadNamesMapping(opts.namesPath, log.SourceLang, log.TargetLang)
		if err != nil {
			return err
		}
	}
	if err := authorize(&cfg, &opts.modeOptions); err != nil {
		return err
	}
	overrides := map[string]bool{}
	for _, flag := range []string{"model", "thinking-level", "translation-timeout", "openrouter-reasoning-enabled", "reasoning-effort", "openrouter-reasoning-max-tokens"} {
		overrides[flag] = flagChanged(cmd, flag)
	}

	cfg.LogPath = logPath
	cfg.RepairOverrides = overrides
	cfg.TranslationTimeout = opts.translationTimeout
	cfg.ForceRepair = opts.forceRepair
	cfg.OnProgress = func(p translator.TranslationProgress) {
		switch p.State {
		case translator.StateCompleted:
			logger.Info("Chunk completed", "chunk", p.ChunkIndex)
		case translator.StateInProgress:
			logger.Warn("Chunk retry", "chunk", p.ChunkIndex, "attempt", p.Attempt, "error", p.Error)
		}
	}

	ctx, stop := signalContext()
	defer stop()
	result, err := runRepairPipeline(ctx, cfg)
	if result.OutputPath != "" {
		logger.Info("Repair output", "path", result.OutputPath, "remaining", result.FailedChunks)
	}
	if result.RecoveryLogPath != "" && result.RecoveryLogPath != logPath {
		fmt.Fprintf(cmd.ErrOrStderr(), "Original session preserved. Resume the new translation using %s\n", result.RecoveryLogPath)
	}

	if err == nil || shouldPrintRepairStats(result) {
		printRepairStatsFunc(cfg.Provider, result.Usage, result.Timing, result.Model)
		if result.SubtitleTiming != nil {
			fmt.Println(result.SubtitleTiming.Summary())
		}
		if result.Cleanup != nil {
			fmt.Println(result.Cleanup.Details(cfg.Provider, result.Model))
		}
	}
	if err != nil && ctx.Err() != nil {
		logger.Warn("Repair canceled", "error", err)
		return ctx.Err()
	}
	return err
}

func shouldPrintRepairStats(result pipeline.RepairResult) bool {
	if strings.TrimSpace(result.Model) != "" {
		return true
	}
	usage := result.Usage
	return usage.PromptTokenCount > 0 ||
		usage.CandidatesTokenCount > 0 ||
		usage.TotalTokenCount > 0 ||
		usage.WebSearchCount > 0 ||
		usage.ReasoningTokenCount > 0 ||
		usage.CachedTokenCount > 0 ||
		usage.CacheWriteTokenCount > 0 ||
		usage.PromptAudioTokenCount > 0 ||
		usage.CompletionAudioTokenCount > 0 ||
		usage.Cost != 0 ||
		usage.UpstreamInferenceCost != 0
}
