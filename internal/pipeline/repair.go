package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/names"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

// RepairResult contains the result of a repair operation.
type RepairResult struct {
	Model string
	Usage translation.UsageMetadata
}

// RunRepair executes the session repair pipeline.
func RunRepair(ctx context.Context, cfg Config) (RepairResult, error) {
	var notes []string
	cfg, notes = cfg.Normalize()
	for _, note := range notes {
		logger.Warn("Config normalized", "detail", note)
	}

	// 1. Validation & Load Log
	if cfg.LogPath == "" {
		return RepairResult{}, fmt.Errorf("log file path is required for repair")
	}

	logFile, origHash, err := recovery.LoadSessionLogWithHash(cfg.LogPath)
	if err != nil {
		return RepairResult{}, fmt.Errorf("failed to load recovery log: %w", err)
	}
	if cfg.RecoveryHash != ([32]byte{}) && origHash != cfg.RecoveryHash {
		return RepairResult{}, fmt.Errorf("recovery log changed after selection")
	}
	if err := logFile.Validate(); err != nil {
		return RepairResult{}, fmt.Errorf("invalid recovery log: %w", err)
	}
	if cfg.Provider != logFile.Provider {
		return RepairResult{}, fmt.Errorf("recovery requires %s mode, use focst repair in the CLI", logFile.Provider)
	}
	runtimeLog, err := resolveRuntimeSessionLog(cfg.LogPath, logFile)
	if err != nil {
		return RepairResult{}, err
	}

	// Resolve output path relative to log file location.
	resolvedOutputPath := recovery.ResolveOutputPath(cfg.LogPath, logFile.OutputPath)

	if err := cfg.ValidateRepairRuntime(); err != nil {
		return RepairResult{}, fmt.Errorf("invalid configuration: %w", err)
	}
	if err := files.RejectSymlinkPath(resolvedOutputPath); err != nil {
		return RepairResult{}, err
	}
	if err := files.RejectSymlinkPath(cfg.LogPath); err != nil {
		return RepairResult{}, err
	}

	segments, err := srt.Load(runtimeLog.InputPath)
	if err != nil {
		return RepairResult{}, fmt.Errorf("failed to load subtitle file: %w", err)
	}
	if err := srt.Validate(segments); err != nil {
		return RepairResult{}, fmt.Errorf("invalid subtitle file: %w", err)
	}
	inputHash, err := recovery.HashFileHex(runtimeLog.InputPath)
	if err != nil {
		return RepairResult{}, fmt.Errorf("failed to compute input hash: %w", err)
	}
	if inputHash != logFile.InputHash {
		return RepairResult{}, fmt.Errorf("input file content mismatch: expected %s, got %s", logFile.InputHash, inputHash)
	}
	if !logFile.NoPreprocess {
		segments = srt.PreprocessForPathWithOptions(segments, logFile.SourceLang, runtimeLog.InputPath, !logFile.NoLangPreprocess)
	}
	segmentsChecksum := srt.SegmentsChecksumHex(segments)
	if segmentsChecksum != logFile.SegmentsChecksum {
		return RepairResult{}, fmt.Errorf("segment checksum mismatch: expected %s, got %s", logFile.SegmentsChecksum, segmentsChecksum)
	}

	if runtimeLog.ChunkPlan != nil && runtimeLog.ChunkPlan.Chunks[runtimeLog.TotalChunks-1].EndIndex != len(segments) {
		return RepairResult{}, fmt.Errorf("chunk plan length differs from input")
	}
	if runtimeLog.ChunkPlan == nil && runtimeLog.TotalChunks != (len(segments)+runtimeLog.ChunkSize-1)/runtimeLog.ChunkSize {
		return RepairResult{}, fmt.Errorf("chunk count differs from input")
	}
	// 2. Setup Client & Translator
	// Never send credentials to a URL read from a recovery file. cfg.BaseURL is
	// the trusted product endpoint (or a caller-injected test endpoint).
	cfg, err = restoreRequestSettings(cfg, runtimeLog)
	if err != nil {
		return RepairResult{}, err
	}
	runtimeLog.Model = cfg.Model
	cfg.ChunkSize, cfg.ContextSize, cfg.Concurrency = runtimeLog.ChunkSize, runtimeLog.ContextSize, runtimeLog.Concurrency
	cfg.MaxTokens = runtimeLog.MaxTokens
	cfg.PromptCPL = runtimeLog.PromptCPL
	if l := cfg.LlamaServer; cfg.Provider == ProviderLocal && l.Mode == "start" && l.Parallel > 0 && l.CtxSize > 0 && (cfg.MaxTokens >= l.CtxSize/l.Parallel || cfg.Concurrency > l.Parallel) {
		return RepairResult{}, fmt.Errorf("local context or slot count is too small for the original request settings")
	}
	if err := cfg.validateModel(); err != nil {
		return RepairResult{}, fmt.Errorf("invalid recovery model settings: %w", err)
	}
	var glossaryMapping map[string]string
	if runtimeLog.GlossaryPath != "" {
		sum, err := glossary.ChecksumFile(runtimeLog.GlossaryPath)
		if err != nil {
			return RepairResult{}, fmt.Errorf("failed to checksum glossary artifact: %w", err)
		}
		if sum != logFile.GlossaryChecksum {
			return RepairResult{}, fmt.Errorf("glossary artifact checksum mismatch: expected %s, got %s", logFile.GlossaryChecksum, sum)
		}
		artifact, err := glossary.LoadArtifact(runtimeLog.GlossaryPath)
		if err != nil {
			return RepairResult{}, err
		}
		glossaryMapping = glossary.Mapping(artifact.Entries)
		logger.Info("Loaded local glossary", "count", len(glossaryMapping), "path", runtimeLog.GlossaryPath)
	}
	var nameMapping map[string]string
	if runtimeLog.NamesPath != "" {
		nameMapping, err = names.LoadMappingFile(runtimeLog.NamesPath, runtimeLog.SourceLang, runtimeLog.TargetLang)
		if err != nil {
			return RepairResult{}, fmt.Errorf("failed to load names mapping: %w", err)
		}
		logger.Info("Loaded character name mapping", "count", len(nameMapping), "path", runtimeLog.NamesPath)
	}
	if logFile.NamesID != "" {
		if runtimeLog.NamesPath == "" {
			nameMapping = cfg.NamesMapping
		}
		if logFile.NamesID != mappingID(nameMapping) {
			return RepairResult{}, fmt.Errorf("character dictionary changed, select the original mapping before resuming")
		}
	}
	srcLang, _ := language.GetLanguage(runtimeLog.SourceLang)
	tgtLang, _ := language.GetLanguage(runtimeLog.TargetLang)
	tr, _, closeClient, err := openTranslator(ctx, cfg, srcLang, tgtLang)
	if err != nil {
		return RepairResult{}, err
	}
	defer closeClient()
	if runtimeLog.ChunkPlan != nil {
		tr.SetChunkPlan(*runtimeLog.ChunkPlan)
	}
	finalMapping := mergeMappings(glossaryMapping, nameMapping)
	if len(finalMapping) > 0 {
		tr.SetNamesMapping(finalMapping)
	}

	// 3. Repair
	logger.Info("Starting repair", "model", runtimeLog.Model, "failed_chunks", len(runtimeLog.FailedChunks))
	tracker := trackChunks(cfg.OnProgress)
	translated, newFailed, err := recovery.Repair(ctx, tr, &runtimeLog, resolvedOutputPath, cfg.ForceRepair, tracker.observe)
	if err != nil && len(translated) == 0 {
		return RepairResult{Model: cfg.Model, Usage: tr.GetUsage()}, fmt.Errorf("repair failed: %w", err)
	}

	// Check the original log before replacing output or updating session state.
	currentHash, hashErr := recovery.HashFile(cfg.LogPath)
	if hashErr != nil || currentHash != origHash {
		return RepairResult{Model: cfg.Model, Usage: tr.GetUsage()}, fmt.Errorf("recovery log changed during repair; output not replaced")
	}

	// 4. Handle Results
	if len(newFailed) == 0 {
		status := "Success"
		logger.Info("Repair finished", "status", status)

		outSegments := translated
		if !logFile.NoPostprocess {
			logger.Info("Performing post-processing")
			outSegments = srt.PostprocessWithOptions(outSegments, tgtLang.Code, tgtLang.DefaultCPS, !logFile.NoLangPostprocess)
		} else {
			logger.Info("Post-processing skipped")
		}

		// Use resolved output path
		logger.Info("Saving results to output file", "path", resolvedOutputPath)
		if err := srt.Save(resolvedOutputPath, outSegments); err != nil {
			return RepairResult{}, fmt.Errorf("failed to save output file: %w", err)
		}
		logger.Info("Saved results", "path", resolvedOutputPath)

		// Clean up log file on success
		if currentHash, err := recovery.HashFile(cfg.LogPath); err != nil {
			logger.Warn("Failed to read session log for verification", "path", cfg.LogPath, "error", err)
		} else if currentHash != origHash {
			logger.Warn("Session log content changed; skipping delete", "path", cfg.LogPath)
		} else if err := os.Remove(cfg.LogPath); err != nil {
			logger.Warn("Failed to remove session log after success", "path", cfg.LogPath, "error", err)
		} else if logFile.TemporaryGlossary && runtimeLog.GlossaryPath == filepath.Clean(cfg.LogPath)+".glossary.json" {
			if sum, err := glossary.ChecksumFile(runtimeLog.GlossaryPath); err == nil && sum == logFile.GlossaryChecksum {
				if err := os.Remove(runtimeLog.GlossaryPath); err != nil {
					logger.Warn("Failed to remove temporary glossary", "error", err)
				}
			}
		}
	} else {
		status := recovery.CalculateStatus(len(newFailed), logFile.TotalChunks)
		logger.Info("Repair finished", "status", status)

		// Preserve new successes in partial output before advancing the log.
		if err := srt.Save(resolvedOutputPath, translated); err != nil {
			return RepairResult{Model: cfg.Model, Usage: tr.GetUsage()}, err
		}
		logFile.LogVersion = recovery.CurrentLogVersion
		if plan := tr.ChunkPlan(); len(plan.Chunks) > 0 {
			logFile.ChunkPlan = &plan
		}
		logFile.Model = cfg.Model
		logFile.BaseURL = cfg.BaseURL
		logFile.RequestSettings = requestSettings(cfg)
		if ctx.Err() != nil {
			logFile.StatusReason = "canceled"
		} else {
			logFile.StatusReason = ""
		}
		logFile.FailedChunks = newFailed
		tracker.record(logFile, ctx.Err() != nil)
		logFile.Status = status
		if err := recovery.UpdateSessionLog(cfg.LogPath, logFile, origHash); err != nil {
			return RepairResult{Model: cfg.Model, Usage: tr.GetUsage()}, fmt.Errorf("failed to update recovery log: %w", err)
		} else {
			logger.Warn("Partial repair - session log updated", "path", cfg.LogPath)
		}
		if ctx.Err() != nil {
			return RepairResult{Model: cfg.Model, Usage: tr.GetUsage()}, ctx.Err()
		}
		if err != nil {
			return RepairResult{Model: cfg.Model, Usage: tr.GetUsage()}, fmt.Errorf("repair failed: %w", err)
		}
		return RepairResult{Model: runtimeLog.Model, Usage: tr.GetUsage()}, fmt.Errorf("repair finished with %d failed chunks", len(newFailed))
	}

	return RepairResult{Model: runtimeLog.Model, Usage: tr.GetUsage()}, nil
}

func restoreRequestSettings(cfg Config, log recovery.SessionLog) (Config, error) {
	if cfg.Provider == ProviderLocal && log.RequestSettings != nil && !cfg.RepairOverrides["model"] {
		if previous := log.RequestSettings.LocalSettings; previous != "" && previous != localSummary(cfg) {
			return cfg, fmt.Errorf("select the original local settings before resuming (%s)", previous)
		}
		if cfg.LlamaServer.Profile != "" && cfg.Model != log.Model {
			return cfg, fmt.Errorf("select a local profile for %s before resuming", log.Model)
		}
	}
	if !cfg.RepairOverrides["model"] {
		cfg.Model = log.Model
	}
	r := log.RequestSettings
	if r == nil {
		return cfg, fmt.Errorf("recovery log has no request_settings")
	}
	if cfg.Provider == ProviderGemini && !cfg.RepairOverrides["thinking-level"] {
		cfg.GeminiThinkingLevel = r.GeminiThinkingLevel
	}
	if !cfg.RepairOverrides["openrouter-reasoning-enabled"] {
		cfg.OpenRouterReasoningEnabled = nil
		if r.Reasoning != nil {
			cfg.OpenRouterReasoningEnabled = r.Reasoning.Enabled
		}
	}
	if !cfg.RepairOverrides["reasoning-effort"] {
		cfg.ReasoningEffort = ""
		if r.Reasoning != nil {
			cfg.ReasoningEffort = r.Reasoning.Effort
		}
	}
	if !cfg.RepairOverrides["openrouter-reasoning-max-tokens"] {
		cfg.OpenRouterReasoningMaxTokens = 0
		if r.Reasoning != nil {
			cfg.OpenRouterReasoningMaxTokens = r.Reasoning.MaxTokens
		}
	}
	if !cfg.RepairOverrides["translation-timeout"] {
		cfg.TranslationTimeout = r.TranslationTimeout
	}
	if cfg.TranslationTimeout < 0 {
		return cfg, fmt.Errorf("translation timeout must be zero or greater")
	}
	cfg.TranslationRetryAttempts = r.RetryAttempts
	cfg.TranslationRetryBaseBackoff = r.RetryBaseBackoff
	cfg.TranslationRetryMaxBackoff = r.RetryMaxBackoff
	cfg.TranslationRetryJitter = r.RetryJitter
	return cfg, nil
}

func resolveRuntimeSessionLog(logPath string, logFile *recovery.SessionLog) (recovery.SessionLog, error) {
	runtimeLog := *logFile
	resolvedInputPath := recovery.ResolveInputPath(logPath, logFile.InputPath)
	if _, err := os.Stat(resolvedInputPath); err != nil {
		return recovery.SessionLog{}, fmt.Errorf("invalid recovery log: input file not found: %s", logFile.InputPath)
	}
	runtimeLog.InputPath = resolvedInputPath

	if logFile.NamesPath != "" {
		resolvedNamesPath := recovery.ResolveInputPath(logPath, logFile.NamesPath)
		if _, err := os.Stat(resolvedNamesPath); err != nil {
			return recovery.SessionLog{}, fmt.Errorf("invalid recovery log: names_path not found: %s", logFile.NamesPath)
		}
		runtimeLog.NamesPath = resolvedNamesPath
	}
	if logFile.GlossaryPath != "" {
		resolvedGlossaryPath := recovery.ResolveInputPath(logPath, logFile.GlossaryPath)
		if _, err := os.Stat(resolvedGlossaryPath); err != nil {
			return recovery.SessionLog{}, fmt.Errorf("invalid recovery log: glossary_path not found: %s", logFile.GlossaryPath)
		}
		runtimeLog.GlossaryPath = resolvedGlossaryPath
	}
	return runtimeLog, nil
}
