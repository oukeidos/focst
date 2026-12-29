package pipeline

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
	"github.com/oukeidos/focst/internal/translator"
)

type GlossaryExtractionResult struct {
	OutputPath string
	Artifact   glossary.Artifact
	Usage      translation.UsageMetadata
}

func RunGlossaryExtraction(ctx context.Context, cfg Config) (GlossaryExtractionResult, error) {
	var notes []string
	cfg, notes = cfg.Normalize()
	for _, note := range notes {
		logger.Warn("Config normalized", "detail", note)
	}
	if err := cfg.Validate(); err != nil {
		return GlossaryExtractionResult{}, fmt.Errorf("invalid configuration: %w", err)
	}
	if cfg.OutputPath == "" {
		return GlossaryExtractionResult{}, fmt.Errorf("glossary output path is required")
	}
	if err := files.RejectSymlinkPath(cfg.OutputPath); err != nil {
		return GlossaryExtractionResult{}, err
	}
	if cfg.GlossaryArtifactsDir != "" {
		if err := files.RejectSymlinkPath(cfg.GlossaryArtifactsDir); err != nil {
			return GlossaryExtractionResult{}, err
		}
	}

	srcLang, tgtLang, err := language.Pair(cfg.SourceLang, cfg.TargetLang)
	if err != nil {
		return GlossaryExtractionResult{}, err
	}
	cfg.SourceLang, cfg.TargetLang = srcLang.Code, tgtLang.Code

	if _, err := os.Stat(cfg.OutputPath); err == nil {

		overwrite := cfg.Overwrite
		if cfg.OnConfirmOverwrite != nil {
			overwrite = cfg.OnConfirmOverwrite(cfg.OutputPath)
		}
		if !overwrite {
			return GlossaryExtractionResult{}, fmt.Errorf("glossary output exists: %s", cfg.OutputPath)
		}
	} else if !os.IsNotExist(err) {
		return GlossaryExtractionResult{}, fmt.Errorf("failed to stat glossary output path: %w", err)
	}

	segments, _, err := loadPreprocessedSegments(cfg)
	if err != nil {
		return GlossaryExtractionResult{}, err
	}

	client, closeClient, err := OpenSubtitleClient(ctx, cfg)
	if err != nil {
		return GlossaryExtractionResult{}, err
	}
	defer closeClient()
	_, plan, err := chunker.PlanChunks(segments, cfg.ChunkPlanOptions())
	if err != nil {
		return GlossaryExtractionResult{}, fmt.Errorf("failed to plan glossary chunks: %w", err)
	}
	artifact, usage, err := extractGlossaryWithClient(ctx, cfg, client, segments, plan, srcLang, tgtLang)
	if err != nil {
		return GlossaryExtractionResult{Usage: usage}, err
	}
	if err := glossary.SaveArtifact(cfg.OutputPath, artifact); err != nil {
		return GlossaryExtractionResult{Usage: usage}, err
	}
	logger.Info("Glossary saved", "event", "glossary_saved", "path", cfg.OutputPath, "entries", len(artifact.Entries), "rejected", artifact.RejectedCount)
	return GlossaryExtractionResult{OutputPath: cfg.OutputPath, Artifact: artifact, Usage: usage}, nil
}

func extractGlossaryWithClient(ctx context.Context, cfg Config, client translation.TextCompleter, segments []srt.Segment, plan chunker.ChunkPlan, srcLang, tgtLang language.Language) (glossary.Artifact, translation.UsageMetadata, error) {
	if cfg.Provider != ProviderLocal && !cfg.WindowedGlossary {
		return extractCloudGlossary(ctx, cfg, client, segments, srcLang, tgtLang)
	}
	return glossary.Extract(ctx, client, segments, plan, glossary.ExtractConfig{
		InputPath:        cfg.InputPath,
		SegmentsChecksum: srt.SegmentsChecksumHex(segments),
		SourceLang:       srcLang,
		TargetLang:       tgtLang,
		Model:            cfg.Model,
		BaseURL:          cfg.BaseURL,
		Runs:             cfg.GlossaryRuns,
		WindowChunks:     cfg.GlossaryWindowChunks,
		MaxTokens:        cfg.MaxTokens,
		ArtifactDir:      cfg.GlossaryArtifactsDir,
	})
}

func extractCloudGlossary(ctx context.Context, cfg Config, client translation.TextCompleter, segments []srt.Segment, src, tgt language.Language) (glossary.Artifact, translation.UsageMetadata, error) {
	system, user := glossary.CloudPrompts(src.PromptName(), tgt.PromptName(), segments)
	if cfg.TranslationTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.TranslationTimeout)
		defer cancel()
	}
	var usage translation.UsageMetadata
	answer, err := client.CompleteText(ctx, system, user, cfg.MaxTokens)
	if answer != nil {
		usage = answer.Usage
	}
	if err != nil {
		return glossary.Artifact{}, usage, err
	}
	if answer == nil {
		return glossary.Artifact{}, usage, fmt.Errorf("empty glossary response")
	}
	rows, rejected, err := glossary.ParseCloud(answer.Content, segments)
	if err != nil {
		return glossary.Artifact{}, usage, err
	}
	return glossary.Artifact{
		Version: 1, PromptVersion: glossary.CloudPromptVersion, SourceLang: src.Code, TargetLang: tgt.Code, CreatedAt: time.Now().UTC(),
		Input:   glossary.InputInfo{Path: cfg.InputPath, PreprocessedSegmentCount: len(segments), SegmentsChecksum: srt.SegmentsChecksumHex(segments)},
		Config:  glossary.RunConfig{Model: cfg.Model, MaxTokens: cfg.MaxTokens, GlossaryRuns: 1},
		Entries: rows, RejectedCount: rejected,
	}, usage, nil
}

const GlossaryFallback = "Glossary generation failed. Translating without a glossary."

func generateForTranslation(ctx context.Context, cfg Config, client translation.TextCompleter, segments []srt.Segment, plan chunker.ChunkPlan, src, tgt language.Language) (glossary.Artifact, translation.UsageMetadata, string, error) {
	cloud := cfg.Provider != ProviderLocal && !cfg.WindowedGlossary
	if cloud {
		logger.Info("Building cloud glossary", "model", cfg.Model, "cues", len(segments))
		if cfg.OnGlossary != nil {
			cfg.OnGlossary("Building glossary")
		}
	}
	a, usage, err := extractGlossaryWithClient(ctx, cfg, client, segments, plan, src, tgt)
	if !cloud {
		return a, usage, "", err
	}
	if ctx.Err() != nil {
		return glossary.Artifact{}, usage, "", ctx.Err()
	}
	if err != nil {
		logger.Warn(GlossaryFallback, "event", "glossary_skipped", "error", err)
		return glossary.Artifact{}, usage, GlossaryFallback, nil
	}
	if cfg.ReviewGlossary != nil && len(a.Entries) > 0 {
		if cfg.OnGlossary != nil {
			cfg.OnGlossary("Review glossary")
		}
		a.Entries, err = cfg.ReviewGlossary(ctx, a.Entries)
		if err != nil {
			return glossary.Artifact{}, usage, "", err
		}
		if ctx.Err() != nil {
			return glossary.Artifact{}, usage, "", ctx.Err()
		}
	}
	status := fmt.Sprintf("Cloud glossary · %d entries", len(glossary.CloudEntries(a.Entries, cfg.NamesMapping)))
	if a.RejectedCount > 0 {
		status += fmt.Sprintf(" · %d rejected", a.RejectedCount)
	}
	return a, usage, status, nil
}

// Keep glossary hints separate from mandatory names. Cleanup still protects
// both sets of terms. Older saved OpenRouter sessions keep their original prompt.
func applyGlossary(tr *translator.Translator, a glossary.Artifact, provider string, src, tgt language.Language, names map[string]string) (map[string]string, int, error) {
	entries := a.Entries
	if a.PromptVersion == glossary.CloudPromptVersion {
		if provider == ProviderLocal || a.CheckLanguages(src.Code, tgt.Code) != nil {
			return nil, 0, fmt.Errorf("cloud glossary requires cloud translation with the same language pair")
		}
		entries = glossary.CloudEntries(entries, names)
		tr.SetCloudGlossary(entries)
		tr.SetNamesMapping(names)
		return mergeMappings(glossary.Mapping(entries), names), len(a.Entries) - len(entries), nil
	}
	if a.Version != 0 && provider != ProviderLocal && provider != ProviderOpenRouter {
		return nil, 0, fmt.Errorf("windowed glossary requires local or OpenRouter translation")
	}
	mapping := glossary.Mapping(entries)
	final := mergeMappings(mapping, names)
	tr.SetNamesMapping(final)
	return final, mappingOverrideCount(mapping, names), nil
}
