package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/residue"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

// RunTranslation executes the full translation pipeline.
func RunTranslation(ctx context.Context, cfg Config) (out TranslationResult, runErr error) {
	defer cfg.measure(&out.Timing)()
	var notes []string
	cfg, notes = cfg.Normalize()
	for _, note := range notes {
		logger.Warn("Config normalized", "detail", note)
	}
	if err := cfg.Validate(); err != nil {
		return TranslationResult{}, fmt.Errorf("invalid configuration: %w", err)
	}

	// 1. Validation & Setup
	absIn, err := filepath.Abs(cfg.InputPath)
	if err != nil {
		return TranslationResult{}, fmt.Errorf("failed to resolve input path: %w", err)
	}
	absOut, err := filepath.Abs(cfg.OutputPath)
	if err != nil {
		return TranslationResult{}, fmt.Errorf("failed to resolve output path: %w", err)
	}
	if absIn == absOut {
		return TranslationResult{}, fmt.Errorf("input and output files are the same (%s)", absIn)
	}
	if inInfo, err := os.Stat(absIn); err == nil {
		if outInfo, err := os.Stat(absOut); err == nil {
			if os.SameFile(inInfo, outInfo) {
				return TranslationResult{}, fmt.Errorf("input and output files are the same (%s)", absIn)
			}
		} else if !os.IsNotExist(err) {
			return TranslationResult{}, fmt.Errorf("failed to stat output path: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return TranslationResult{}, fmt.Errorf("failed to stat input path: %w", err)
	}
	if err := files.RejectSymlinkPath(cfg.OutputPath); err != nil {
		return TranslationResult{}, err
	}
	if cfg.LogPath != "" {
		if err := files.RejectSymlinkPath(cfg.LogPath); err != nil {
			return TranslationResult{}, err
		}
	}
	if cfg.GlossaryPath != "" {
		if err := files.RejectSymlinkPath(cfg.GlossaryPath); err != nil {
			return TranslationResult{}, err
		}
	}
	if cfg.SaveGlossaryPath != "" {
		if err := files.RejectSymlinkPath(cfg.SaveGlossaryPath); err != nil {
			return TranslationResult{}, err
		}
	}
	if cfg.GlossaryArtifactsDir != "" {
		if err := files.RejectSymlinkPath(cfg.GlossaryArtifactsDir); err != nil {
			return TranslationResult{}, err
		}
	}
	if cfg.SaveResidueCandidatesPath != "" {
		if err := files.RejectSymlinkPath(cfg.SaveResidueCandidatesPath); err != nil {
			return TranslationResult{}, err
		}
	}
	if cfg.ResidueReportPath != "" {
		if err := files.RejectSymlinkPath(cfg.ResidueReportPath); err != nil {
			return TranslationResult{}, err
		}
	}

	shouldOverwrite := cfg.Overwrite
	outputExists := false
	if _, err := os.Stat(cfg.OutputPath); err == nil {
		outputExists = true
		if cfg.OnConfirmOverwrite != nil {
			shouldOverwrite = cfg.OnConfirmOverwrite(cfg.OutputPath)
		}
		if !shouldOverwrite {
			logger.Info("Output file exists. Aborted by user.", "path", cfg.OutputPath)
			return TranslationResult{Status: TranslationStatusSkipped}, nil // Not an error, just user cancellation
		}
		logger.Info("Overwriting output file", "path", cfg.OutputPath)
	}

	segments, srcLang, tgtLang, err := loadPreprocessedSegments(cfg)
	if err != nil {
		return TranslationResult{}, err
	}
	// 3. Initialize Client & Translator

	tr, client, closeClient, err := openTranslator(ctx, cfg, srcLang, tgtLang)
	if err != nil {
		return TranslationResult{}, err
	}
	defer closeClient()
	tr.SetChunkPlanning(cfg.ChunkPlanOptions())
	var glossaryMapping map[string]string
	effectiveGlossaryPath := cfg.GlossaryPath
	glossaryChecksum := ""
	glossaryPromptVersion := ""
	var generatedGlossary glossary.Artifact
	var glossaryUsage translation.UsageMetadata
	if cfg.AutoGlossary {
		if err := confirmGeneratedGlossaryOverwrite(cfg); err != nil {
			return TranslationResult{}, err
		}
		_, planned, err := chunker.PlanChunks(segments, cfg.ChunkPlanOptions())
		if err != nil {
			return TranslationResult{}, err
		}
		tr.SetChunkPlan(planned)
		artifact, usage, err := extractGlossaryWithClient(ctx, cfg, client, segments, planned, srcLang, tgtLang)
		if err != nil {
			return TranslationResult{}, err
		}
		glossaryUsage = usage
		generatedGlossary = artifact
		glossaryMapping = glossary.Mapping(artifact.Entries)
		glossaryPromptVersion = artifact.PromptVersion
		if cfg.SaveGlossaryPath != "" {
			if err := glossary.SaveArtifact(cfg.SaveGlossaryPath, artifact); err != nil {
				return TranslationResult{}, err
			}
			checksum, err := glossary.ChecksumFile(cfg.SaveGlossaryPath)
			if err != nil {
				return TranslationResult{}, fmt.Errorf("failed to checksum generated glossary: %w", err)
			}
			effectiveGlossaryPath = cfg.SaveGlossaryPath
			glossaryChecksum = checksum
		}
		logger.Info("Generated glossary",
			"event", "glossary_generated",
			"saved", cfg.SaveGlossaryPath != "",
			"path", effectiveGlossaryPath,
			"entries", len(artifact.Entries),
			"rejected", artifact.RejectedCount,
			"checksum", glossaryChecksum,
		)
	} else if cfg.GlossaryPath != "" {
		artifact, err := glossary.LoadArtifact(cfg.GlossaryPath)
		if err != nil {
			return TranslationResult{}, err
		}
		checksum, err := glossary.ChecksumFile(cfg.GlossaryPath)
		if err != nil {
			return TranslationResult{}, fmt.Errorf("failed to checksum glossary: %w", err)
		}
		glossaryMapping = glossary.Mapping(artifact.Entries)
		glossaryChecksum = checksum
		glossaryPromptVersion = artifact.PromptVersion
		logger.Info("Loaded glossary",
			"event", "glossary_loaded",
			"path", cfg.GlossaryPath,
			"entries", len(artifact.Entries),
			"checksum", checksum,
		)
	}
	finalMapping := mergeMappings(glossaryMapping, cfg.NamesMapping)
	glossaryOverrideCount := mappingOverrideCount(glossaryMapping, cfg.NamesMapping)
	if len(finalMapping) > 0 {
		tr.SetNamesMapping(finalMapping)
		logger.Info("Loaded translation mapping", "count", len(finalMapping), "glossary_entries", len(glossaryMapping), "names_entries", len(cfg.NamesMapping), "glossary_overrides", glossaryOverrideCount)
	}

	// 4. Translate
	attrs := []any{"model", cfg.Model, "provider", cfg.Provider, "concurrency", cfg.Concurrency, "cpl_guidance", cfg.PromptCPL, "source_echo", cfg.RequireSourceEcho(), "max_tokens", cfg.MaxTokens}
	switch cfg.Provider {
	case ProviderGemini:
		level := cfg.GeminiThinkingLevel
		if level == "" {
			level = "default"
		}
		attrs = append(attrs, "gemini_thinking_level", level)
	case ProviderOpenAI:
		attrs = append(attrs, "reasoning_effort", cfg.ReasoningEffort)
	}
	attrs = append(attrs, "translation_timeout", timeoutLogValue(cfg.TranslationTimeout), "max_attempts", cfg.TranslationRetryAttempts)
	attrs = append(attrs, "sentence_aware_chunks", cfg.SentenceAwareChunks, "chunk_boundary_planner", cfg.ChunkBoundaryPlanner, "min_chunk_size", cfg.MinChunkSize, "max_chunk_size", cfg.MaxChunkSize)
	if cfg.Provider == ProviderOpenRouter {
		attrs = append(attrs, "openrouter_reasoning_enabled", optionalBoolLogValue(cfg.OpenRouterReasoningEnabled),
			"openrouter_reasoning_effort", cfg.ReasoningEffort, "openrouter_reasoning_budget", cfg.OpenRouterReasoningMaxTokens)
	}
	logger.Info("Starting translation", attrs...)
	tracker := trackChunks(cfg.OnProgress)
	translated, failed, err := tr.TranslateSRT(ctx, segments, tracker.observe)
	translationErr := err
	if err != nil && len(translated) == 0 {
		return TranslationResult{Usage: addUsage(glossaryUsage, tr.GetUsage())}, fmt.Errorf("fatal translation error: %w", err)
	}

	// 5. Handle Results
	chunkPlan := tr.ChunkPlan()
	totalChunks := len(chunkPlan.Chunks)
	if totalChunks == 0 {
		totalChunks = (len(segments) + cfg.ChunkSize - 1) / cfg.ChunkSize
	}
	status := translationStatusFromRecovery(recovery.CalculateStatus(len(failed), totalChunks))
	result := TranslationResult{
		Status:       status,
		Usage:        addUsage(glossaryUsage, tr.GetUsage()),
		FailedChunks: len(failed),
		TotalChunks:  totalChunks,
	}
	logger.Info("Translation finished", "status", status)
	canceled := ctx.Err() != nil

	effectiveOutputPath := cfg.OutputPath
	if status == TranslationStatusSuccess || status == TranslationStatusPartialSuccess {
		if !(outputExists && shouldOverwrite) {
			safePath, changed, err := files.SafePath(cfg.OutputPath)
			if err != nil {
				return result, fmt.Errorf("failed to resolve output path: %w", err)
			}
			if changed {
				logger.Warn("Output path adjusted to avoid overwrite", "original", cfg.OutputPath, "effective", safePath)
				effectiveOutputPath = safePath
			}
		}

		outSegments := translated
		if status == TranslationStatusSuccess {
			var extra translation.UsageMetadata
			outSegments, extra, err = finishTranslation(ctx, cfg, client, srcLang, tgtLang, segments, translated, effectiveOutputPath, finalMapping)
			result.Usage = addUsage(result.Usage, extra)
			if err != nil {
				return result, err
			}
		} else {
			logger.Info("Skipping post-processing for partial output")
			if cfg.RepairResidue {
				logger.Info("Skipping residue repair for partial output", "event", "residue_repair_skipped", "reason", "partial_output")
			}
		}

		save := srt.SaveNew
		if outputExists && shouldOverwrite {
			save = srt.Save
		}
		if err := save(effectiveOutputPath, outSegments); err != nil {
			return result, fmt.Errorf("failed to save output file: %w", err)
		}
		result.OutputPath = effectiveOutputPath
		logger.Info("Saved results", "path", effectiveOutputPath)
	}

	if status == TranslationStatusPartialSuccess || status == TranslationStatusFailure {
		inputHash, err := recovery.HashFileHex(absIn)
		if err != nil {
			return result, fmt.Errorf("failed to compute input hash for recovery log: %w", err)
		}
		segmentsChecksum := srt.SegmentsChecksumHex(segments)
		logPath := recovery.GenerateRecoveryPath(effectiveOutputPath)

		relativeInputPath, err := recovery.ToRelativeInputPath(logPath, absIn)
		if err != nil {
			return result, fmt.Errorf("failed to convert input path to relative: %w", err)
		}

		// Convert output path to relative (based on log file location).
		relativeOutputPath, err := recovery.ToRelativeOutputPath(logPath, effectiveOutputPath)
		if err != nil {
			return result, fmt.Errorf("failed to convert output path to relative: %w", err)
		}

		relativeNamesPath := ""
		if cfg.NamesPath != "" {
			relativeNamesPath, err = recovery.ToRelativeInputPath(logPath, cfg.NamesPath)
			if err != nil {
				return result, fmt.Errorf("failed to convert names path to relative: %w", err)
			}
		}
		temporaryGlossary := cfg.AutoGlossary && effectiveGlossaryPath == ""
		if temporaryGlossary {
			effectiveGlossaryPath = logPath + ".glossary.json"
			data, err := json.Marshal(generatedGlossary)
			if err != nil {
				return result, err
			}
			if err := files.CreateNew(effectiveGlossaryPath, data, 0600); err != nil {
				return result, fmt.Errorf("save recovery glossary: %w", err)
			}
			glossaryChecksum, err = glossary.ChecksumFile(effectiveGlossaryPath)
			if err != nil {
				return result, err
			}
		}
		relativeGlossaryPath := ""
		if effectiveGlossaryPath != "" {
			relativeGlossaryPath, err = recovery.ToRelativeInputPath(logPath, effectiveGlossaryPath)
			if err != nil {
				return result, fmt.Errorf("failed to convert glossary path to relative: %w", err)
			}
		}

		session := &recovery.SessionLog{
			TemporaryGlossary:     temporaryGlossary,
			PromptCPL:             cfg.PromptCPL,
			LogVersion:            recovery.CurrentLogVersion,
			InputPath:             relativeInputPath,
			OutputPath:            relativeOutputPath,
			InputHash:             inputHash,
			SegmentsChecksum:      segmentsChecksum,
			Model:                 cfg.Model,
			Provider:              cfg.Provider,
			RequestSettings:       requestSettings(cfg),
			BaseURL:               cfg.BaseURL,
			MaxTokens:             cfg.MaxTokens,
			NamesPath:             relativeNamesPath,
			GlossaryPath:          relativeGlossaryPath,
			GlossaryChecksum:      glossaryChecksum,
			GlossaryPromptVersion: glossaryPromptVersion,
			GlossaryOverrideCount: glossaryOverrideCount,
			ChunkSize:             cfg.ChunkSize,
			ContextSize:           cfg.ContextSize,
			SentenceAwareChunks:   cfg.SentenceAwareChunks,
			MinChunkSize:          cfg.MinChunkSize,
			MaxChunkSize:          cfg.MaxChunkSize,
			ChunkBoundaryPlanner:  cfg.ChunkBoundaryPlanner,
			Concurrency:           cfg.Concurrency,
			NoPreprocess:          cfg.NoPreprocess,
			NoPostprocess:         cfg.NoPostprocess,
			NoLangPreprocess:      cfg.NoLangPreprocess,
			NoLangPostprocess:     cfg.NoLangPostprocess,
			SourceLang:            srcLang.Code,
			TargetLang:            tgtLang.Code,
			FailedChunks:          failed,
			TotalChunks:           totalChunks,
			Status:                string(status),
		}
		if cfg.RepairResidue {
			session.ResidueScripts = cfg.ResidueScripts
			session.ResidueCandidates = recovery.ArtifactName(logPath, cfg.SaveResidueCandidatesPath)
			session.ResidueReport = recovery.ArtifactName(logPath, cfg.ResidueReportPath)
		}
		session.OutputHash = recovery.NoOutput
		if result.OutputPath != "" {
			session.OutputHash, err = recovery.HashFileHex(result.OutputPath)
			if err != nil {
				return result, err
			}
		}
		session.NamesID = mappingID(cfg.NamesMapping)
		tracker.record(session, canceled)
		if len(chunkPlan.Chunks) > 0 {
			session.ChunkPlan = &chunkPlan
		}
		if canceled {
			session.StatusReason = "canceled"
		}
		if err := recovery.SaveSessionLog(logPath, session); err != nil {
			if temporaryGlossary {
				_ = os.Remove(effectiveGlossaryPath)
			}
			return result, fmt.Errorf("failed to save recovery log: %w", err)
		} else {
			if status == TranslationStatusPartialSuccess {
				logger.Warn("Partial success - recovery log saved")
			} else {
				logger.Error("Translation failed - recovery log saved")
			}
		}
		result.RecoveryLogPath = logPath
		if translationErr != nil {
			return result, fmt.Errorf("fatal translation error: %w", translationErr)
		}
		return result, nil
	}

	return result, nil
}

// loadPreprocessedSegments gives translation and glossary extraction the same
// input normalization, language checks and segment numbering.
func loadPreprocessedSegments(cfg Config) ([]srt.Segment, language.Language, language.Language, error) {
	srcLang, ok := language.GetLanguage(cfg.SourceLang)
	if !ok {
		return nil, language.Language{}, language.Language{}, fmt.Errorf("unsupported source language: %s", cfg.SourceLang)
	}
	tgtLang, ok := language.GetLanguage(cfg.TargetLang)
	if !ok {
		return nil, language.Language{}, language.Language{}, fmt.Errorf("unsupported target language: %s", cfg.TargetLang)
	}
	if srcLang.Code == tgtLang.Code {
		return nil, language.Language{}, language.Language{}, fmt.Errorf("source and target languages must be different (%s)", srcLang.Code)
	}

	// 2. Load and Preprocess
	segments, err := srt.Load(cfg.InputPath)
	if err != nil {
		return nil, language.Language{}, language.Language{}, fmt.Errorf("failed to load subtitle file: %w", err)
	}
	if err := srt.Validate(segments); err != nil {
		return nil, language.Language{}, language.Language{}, fmt.Errorf("invalid subtitle file: %w", err)
	}
	logger.Info("Loaded and validated subtitles", "count", len(segments), "path", cfg.InputPath)

	if !cfg.NoPreprocess {
		var idMap []srt.IDMap
		segments, idMap = srt.PreprocessForPathWithMappingOptions(segments, srcLang.Code, cfg.InputPath, !cfg.NoLangPreprocess)
		logger.Info("Preprocessing complete", "count", len(segments))
		if cfg.LogPath != "" && len(idMap) > 0 {
			if err := writeIDMap(cfg.LogPath, idMap); err != nil {
				logger.Warn("Failed to write segment ID mapping", "error", err)
			}
		}
	} else {
		logger.Info("Preprocessing skipped")
	}

	return segments, srcLang, tgtLang, nil
}

func timeoutLogValue(timeout time.Duration) string {
	if timeout == 0 {
		return "unlimited"
	}
	return timeout.String()
}

func optionalBoolLogValue(value *bool) string {
	if value == nil {
		return "omitted"
	}
	if *value {
		return "true"
	}
	return "false"
}

func writeIDMap(logPath string, mapping []srt.IDMap) error {
	dir := filepath.Dir(logPath)
	base := strings.TrimSuffix(filepath.Base(logPath), filepath.Ext(logPath))
	id := uuid.NewString()
	mapPath := filepath.Join(dir, fmt.Sprintf("%s_idmap_%s.json", base, id))

	data, err := json.Marshal(struct {
		Version int         `json:"version"`
		Mapping []srt.IDMap `json:"mapping"`
	}{
		Version: 1,
		Mapping: mapping,
	})
	if err != nil {
		return err
	}

	if err := files.AtomicWrite(mapPath, data, 0600); err != nil {
		return err
	}

	sum := sha256.Sum256(data)
	logger.Info("Segment ID mapping saved",
		"event", "segment_id_map",
		"mapping_path", mapPath,
		"mapping_count", len(mapping),
		"mapping_hash", "sha256:"+hex.EncodeToString(sum[:]),
	)
	return nil
}

func mergeMappings(base, overrides map[string]string) map[string]string {
	if len(base) == 0 && len(overrides) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(overrides))
	for src, tgt := range base {
		out[src] = tgt
	}
	for src, tgt := range overrides {
		out[src] = tgt
	}
	return out
}

func mappingOverrideCount(base, overrides map[string]string) int {
	if len(base) == 0 || len(overrides) == 0 {
		return 0
	}
	count := 0
	for key := range overrides {
		if _, ok := base[key]; ok {
			count++
		}
	}
	return count
}

func addUsage(a, b translation.UsageMetadata) translation.UsageMetadata {
	return translation.AddUsage(a, b)
}

func confirmGeneratedGlossaryOverwrite(cfg Config) error {
	if cfg.SaveGlossaryPath == "" {
		return nil
	}
	if _, err := os.Stat(cfg.SaveGlossaryPath); err == nil {
		overwrite := cfg.Overwrite
		if cfg.OnConfirmOverwrite != nil {
			overwrite = cfg.OnConfirmOverwrite(cfg.SaveGlossaryPath)
		}
		if !overwrite {
			return fmt.Errorf("glossary output exists: %s", cfg.SaveGlossaryPath)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("failed to stat glossary output path: %w", err)
	}
	return nil
}

// finishTranslation runs the same final passes for uninterrupted and resumed jobs.
func finishTranslation(ctx context.Context, cfg Config, client TextClient, srcLang, tgtLang language.Language, segments, outSegments []srt.Segment, effectiveOutputPath string, finalMapping map[string]string) ([]srt.Segment, translation.UsageMetadata, error) {
	var usage translation.UsageMetadata
	if !cfg.NoPostprocess {
		logger.Info("Performing post-processing")
		outSegments = srt.PostprocessWithOptions(outSegments, tgtLang.Code, tgtLang.DefaultCPS, !cfg.NoLangPostprocess)
	} else {
		logger.Info("Post-processing skipped")
	}
	if cfg.RepairResidue {
		artifact, err := residue.Detect(segments, outSegments, residue.DetectOptions{
			SourceLanguage:   srcLang,
			TargetLanguage:   tgtLang,
			SourcePath:       cfg.InputPath,
			TranslatedPath:   effectiveOutputPath,
			ScriptSpec:       cfg.ResidueScripts,
			NoPreprocess:     true,
			NoLangPreprocess: true,
		})
		if err != nil {
			return nil, usage, fmt.Errorf("residue detection failed: %w", err)
		}
		if cfg.SaveResidueCandidatesPath != "" {
			if err := residue.SaveArtifact(cfg.SaveResidueCandidatesPath, artifact); err != nil {
				return nil, usage, err
			}
		}
		var repairRecords []residue.RepairRecord
		var repairUsage translation.UsageMetadata
		repairStarted := time.Now()
		if len(artifact.Candidates) > 0 {
			repairResult, err := residue.Repair(ctx, client, segments, outSegments, artifact, residue.RepairOptions{
				SourceLanguage:      srcLang,
				TargetLanguage:      tgtLang,
				Model:               cfg.Model,
				BaseURL:             cfg.BaseURL,
				MaxTokens:           residue.DefaultRepairMaxTokens,
				ProtectedRenderings: finalMapping,
			})
			if err != nil {
				return nil, usage, fmt.Errorf("residue repair failed: %w", err)
			}
			usage = repairResult.Usage
			repairUsage = repairResult.Usage
			outSegments = repairResult.Segments
			repairRecords = repairResult.Records
		}
		if cfg.ResidueReportPath != "" {
			if err := residue.SaveMarkdownReport(cfg.ResidueReportPath, artifact, repairRecords); err != nil {
				return nil, usage, err
			}
		}
		attrs := []any{
			"event", "residue_repair_completed",
			"scripts", strings.Join(artifact.Config.SelectedScripts, ","),
			"candidates", len(artifact.Candidates),
			"records", len(repairRecords),
			"candidate_path", cfg.SaveResidueCandidatesPath,
			"report_path", cfg.ResidueReportPath,
			"duration_ms", time.Since(repairStarted).Milliseconds(),
		}
		attrs = append(attrs, repairUsage.LogAttrs()...)
		logger.Info("Residue repair completed", attrs...)
	}
	return outSegments, usage, nil
}
