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
	"github.com/oukeidos/focst/internal/residue"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

// RepairResult contains the result of a repair operation.
type RepairResult struct {
	SubtitleTiming            *srt.TimingReport
	Cleanup                   *CleanupResult
	Timing                    translation.Timing
	OutputPath                string
	RecoveryLogPath           string // Set only when this attempt persisted a recovery session.
	Status                    TranslationStatus
	FailedChunks, TotalChunks int
	Model                     string
	Usage                     translation.UsageMetadata
}

// RunRepair executes the session repair pipeline.
func RunRepair(ctx context.Context, cfg Config) (out RepairResult, runErr error) {
	defer cfg.measure(&out.Timing)()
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

	runtimeLog.SourceLang = language.CanonicalCode(runtimeLog.SourceLang)
	runtimeLog.TargetLang = language.CanonicalCode(runtimeLog.TargetLang)
	cfg.SourceLang, cfg.TargetLang = runtimeLog.SourceLang, runtimeLog.TargetLang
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

	segments, err := runtimeLog.LoadInput()
	if err != nil {
		return RepairResult{}, err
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
	if cfg.Provider == ProviderLocal {
		if err := cfg.LlamaServer.ValidateCapacity(cfg.Concurrency, cfg.MaxTokens); err != nil {
			return RepairResult{}, err
		}
	}
	if err := cfg.validateModel(); err != nil {
		return RepairResult{}, fmt.Errorf("invalid recovery model settings: %w", err)
	}
	var artifact glossary.Artifact
	if runtimeLog.GlossaryPath != "" {
		sum, err := glossary.ChecksumFile(runtimeLog.GlossaryPath)
		if err != nil {
			return RepairResult{}, fmt.Errorf("failed to checksum glossary artifact: %w", err)
		}
		if sum != logFile.GlossaryChecksum {
			return RepairResult{}, fmt.Errorf("glossary artifact checksum mismatch: expected %s, got %s", logFile.GlossaryChecksum, sum)
		}
		artifact, err = glossary.LoadArtifact(runtimeLog.GlossaryPath)
		if err != nil {
			return RepairResult{}, err
		}
		if logFile.GlossaryPromptVersion != "" && logFile.GlossaryPromptVersion != artifact.PromptVersion {
			return RepairResult{}, fmt.Errorf("glossary version differs from saved session")
		}
		if pairErr := artifact.CheckLanguages(runtimeLog.SourceLang, runtimeLog.TargetLang); pairErr != nil {
			if artifact.PromptVersion != glossary.PromptVersion {
				return RepairResult{}, pairErr
			}
			logger.Warn("Resuming with the original verified windowed glossary", "detail", pairErr)
		}
		logger.Info("Loaded glossary", "count", len(artifact.Entries), "path", runtimeLog.GlossaryPath)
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
	if profile := runtimeLog.SubtitleProfile; profile != nil {
		tgtLang.DefaultCPL, tgtLang.DefaultCPS = profile.CPL, profile.CPS
	}
	output, err := recovery.PlanOutput(cfg.LogPath, logFile, cfg.ForceRepair)
	if err != nil {
		return RepairResult{}, err
	}
	if output.ReuseHash != "" && cfg.ReuseOutputHash != output.ReuseHash {
		return RepairResult{}, fmt.Errorf("partial output changed or has no checksum. Review it and use --reuse-output to merge into a new file, or --force-repair to start over")
	}
	resolvedOutputPath = output.Destination
	cfg.ResidueScripts = logFile.ResidueScripts
	cfg.DetectResidue = logFile.ResidueDetectOnly
	cfg.RepairResidue = cfg.ResidueScripts != "" && !cfg.DetectResidue
	cfg.SaveResidueCandidatesPath, err = recovery.ArtifactOutput(cfg.LogPath, logFile.ResidueCandidates)
	if err != nil {
		return RepairResult{}, err
	}
	cfg.ResidueReportPath, err = recovery.ArtifactOutput(cfg.LogPath, logFile.ResidueReport)
	if err != nil {
		return RepairResult{}, err
	}
	if cfg.RepairResidue || cfg.DetectResidue {
		if _, _, err := residue.ParseScriptList(cfg.ResidueScripts); err != nil {
			return RepairResult{}, err
		}
		logger.Info("Resuming residue checks after translation", "scripts", cfg.ResidueScripts, "candidates", cfg.SaveResidueCandidatesPath, "report", cfg.ResidueReportPath)
	}
	// A resumed session must not inherit permission to overwrite optional files.
	cfg.Overwrite = false
	cfg.InputPath, cfg.OutputPath = runtimeLog.InputPath, resolvedOutputPath
	cfg.GlossaryPath = runtimeLog.GlossaryPath
	var previousOutput string
	if output.Source != output.Destination {
		previousOutput = output.Source
	}
	if err := cfg.CheckPaths(runtimeLog.NamesPath, previousOutput); err != nil {
		return RepairResult{}, err
	}
	if err := files.CheckDestination(resolvedOutputPath); err != nil {
		return RepairResult{}, err
	}
	if output.ReuseHash != "" {
		runtimeLog.OutputHash = output.ReuseHash
	}
	tr, client, closeClient, err := openTranslator(ctx, cfg, srcLang, tgtLang)
	if err != nil {
		return RepairResult{}, err
	}
	defer closeClient()
	if runtimeLog.ChunkPlan != nil {
		tr.SetChunkPlan(*runtimeLog.ChunkPlan)
	}
	finalMapping, _, err := applyGlossary(tr, artifact, cfg.Provider, srcLang, tgtLang, nameMapping)
	if err != nil {
		return RepairResult{}, err
	}

	// 3. Repair
	if err := checkInputSnapshot(runtimeLog.InputPath, logFile.InputHash); err != nil {
		return RepairResult{}, err
	}
	logger.Info("Starting repair", "model", runtimeLog.Model, "failed_chunks", len(runtimeLog.FailedChunks))
	tracker := trackChunks(cfg.OnProgress)
	translated, newFailed, err := recovery.Repair(ctx, tr, &runtimeLog, segments, output.Source, cfg.ForceRepair, tracker.observe)
	if err != nil && len(translated) == 0 {
		return RepairResult{Model: cfg.Model, Usage: tr.GetUsage()}, fmt.Errorf("repair failed: %w", err)
	}

	// Check the original log before replacing output or updating session state.
	currentHash, hashErr := recovery.HashFile(cfg.LogPath)
	var conflict error
	if hashErr != nil || currentHash != origHash {
		conflict = fmt.Errorf("recovery log changed during repair; output not replaced")
	} else {
		conflict = checkInputSnapshot(runtimeLog.InputPath, logFile.InputHash)
	}
	if conflict != nil {
		result := RepairResult{Model: cfg.Model, Usage: tr.GetUsage(), FailedChunks: len(newFailed), TotalChunks: logFile.TotalChunks}
		requested := len(logFile.FailedChunks)
		if cfg.ForceRepair {
			requested = logFile.TotalChunks
		}
		if len(newFailed) < requested {
			result.OutputPath, conflict = preserveSubtitles(resolvedOutputPath, translated, conflict)
		}
		return result, conflict
	}

	// 4. Handle Results
	if len(newFailed) == 0 {
		cfg.NoPostprocess, cfg.NoLangPostprocess = logFile.NoPostprocess, logFile.NoLangPostprocess
		final, finishErr := finishTranslation(ctx, cfg, client, srcLang, tgtLang, segments, translated, resolvedOutputPath, finalMapping, runtimeLog.SubtitleProfile)
		result := RepairResult{Model: cfg.Model, Usage: tr.GetUsage(), TotalChunks: logFile.TotalChunks, Cleanup: final.cleanup, SubtitleTiming: final.timing}
		if final.cleanup != nil {
			result.Usage = addUsage(result.Usage, final.cleanup.Usage)
		}
		if finishErr != nil {
			result.OutputPath, finishErr = preserveSubtitles(resolvedOutputPath, translated, finishErr)
			return result, finishErr
		}
		if h, e := recovery.HashFile(cfg.LogPath); e != nil || h != origHash {
			result.OutputPath, err = preserveSubtitles(resolvedOutputPath, final.segments, fmt.Errorf("recovery log changed during final processing"))
			return result, err
		}
		if inputErr := checkInputSnapshot(runtimeLog.InputPath, logFile.InputHash); inputErr != nil {
			result.OutputPath, inputErr = preserveSubtitles(resolvedOutputPath, final.segments, inputErr)
			return result, inputErr
		}
		// Use resolved output path
		logger.Info("Saving results to output file", "path", resolvedOutputPath)
		if err := output.Save(final.segments); err != nil {
			result.OutputPath, err = preserveSubtitles(resolvedOutputPath, final.segments, fmt.Errorf("failed to save output file %s: %w", resolvedOutputPath, err))
			return result, err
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
		result.Status, result.OutputPath = TranslationStatusSuccess, resolvedOutputPath
		if err := saveCleanupFiles(cfg, srcLang, tgtLang, segments, final.segments, resolvedOutputPath, result.Cleanup, runtimeLog.SubtitleProfile == nil); err != nil {
			return result, err
		}
		logger.Info("Repair finished", "status", result.Status)
		return result, nil
	}
	status := recovery.CalculateStatus(len(newFailed), logFile.TotalChunks)
	logger.Info("Repair finished", "status", status)

	result := RepairResult{Model: cfg.Model, Usage: tr.GetUsage(), FailedChunks: len(newFailed), TotalChunks: logFile.TotalChunks}
	if cfg.ForceRepair {
		// A full retry starts from the source. Its failures may include cues
		// that were already translated in the original session.
		if len(newFailed) == logFile.TotalChunks {
			result.Status = TranslationStatusFailure
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			if err != nil {
				return result, fmt.Errorf("repair failed, original session preserved: %w", err)
			}
			return result, fmt.Errorf("no chunks were translated, original session preserved")
		}
		output, hashErr = output.Separate()
		if hashErr != nil {
			result.OutputPath, hashErr = preserveSubtitles(resolvedOutputPath, translated, hashErr)
			return result, hashErr
		}
		resolvedOutputPath = output.Destination
		logFile.ChunkStates = nil
	}

	// Preserve new successes in partial output before advancing the log.
	if err := output.Save(translated); err != nil {
		result.OutputPath, err = preserveSubtitles(resolvedOutputPath, translated, err)
		return result, err
	}
	result.OutputPath = resolvedOutputPath
	logFile.OutputPath, hashErr = recovery.ToRelativeOutputPath(cfg.LogPath, resolvedOutputPath)
	if hashErr != nil {
		return result, hashErr
	}
	logFile.OutputHash, hashErr = recovery.HashFileHex(resolvedOutputPath)
	if hashErr != nil {
		return result, hashErr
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
	if cfg.ForceRepair {
		path, saveErr := recovery.SaveSeparateSession(cfg.LogPath, *logFile)
		if saveErr != nil {
			return result, fmt.Errorf("failed to save separate recovery log: %w", saveErr)
		}
		result.RecoveryLogPath = path
	} else {
		if saveErr := recovery.UpdateSessionLog(cfg.LogPath, logFile, origHash); saveErr != nil {
			return result, fmt.Errorf("failed to update recovery log: %w", saveErr)
		}
		result.RecoveryLogPath = cfg.LogPath
	}
	logger.Warn("Partial repair - session log saved", "path", result.RecoveryLogPath)
	result.Status = translationStatusFromRecovery(status)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		return result, fmt.Errorf("repair failed: %w", err)
	}
	return result, fmt.Errorf("repair finished with %d failed chunks", len(newFailed))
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
	cfg.Instructions = r.Instructions
	if cfg.Provider == ProviderGemini && !cfg.RepairOverrides["thinking-level"] {
		cfg.GeminiThinkingLevel = r.GeminiThinkingLevel
	}
	// A one-off reasoning selection replaces the entire saved selection.
	overrides := cfg.RepairOverrides
	if !overrides["openrouter-reasoning-enabled"] && !overrides["reasoning-effort"] && !overrides["openrouter-reasoning-max-tokens"] {
		cfg.OpenRouterReasoningEnabled, cfg.ReasoningEffort, cfg.OpenRouterReasoningMaxTokens = nil, "", 0
		if r.Reasoning != nil {
			cfg.OpenRouterReasoningEnabled = r.Reasoning.Enabled
			cfg.ReasoningEffort = r.Reasoning.Effort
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
