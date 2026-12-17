package pipeline

import (
	"context"
	"fmt"
	"os"

	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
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

	segments, srcLang, tgtLang, err := loadPreprocessedSegments(cfg)
	if err != nil {
		return GlossaryExtractionResult{}, err
	}

	client, closeClient, err := OpenTextClient(ctx, cfg)
	if err != nil {
		return GlossaryExtractionResult{}, err
	}
	defer closeClient()
	var boundaryPlanner chunker.BoundaryPlanner
	if cfg.SentenceAwareChunks && cfg.ChunkBoundaryPlanner == ChunkBoundaryPlannerLLM {
		boundaryPlanner = client
	}
	_, plan, err := chunker.PlanChunks(ctx, segments, cfg.ChunkPlanOptions(), boundaryPlanner)
	if err != nil {
		return GlossaryExtractionResult{}, fmt.Errorf("failed to plan glossary chunks: %w", err)
	}
	artifact, usage, err := extractGlossaryWithClient(ctx, cfg, client, segments, plan, srcLang, tgtLang)
	if err != nil {
		return GlossaryExtractionResult{}, err
	}
	if err := glossary.SaveArtifact(cfg.OutputPath, artifact); err != nil {
		return GlossaryExtractionResult{}, err
	}
	logger.Info("Glossary saved", "event", "glossary_saved", "path", cfg.OutputPath, "entries", len(artifact.Entries), "rejected", artifact.RejectedCount)
	return GlossaryExtractionResult{OutputPath: cfg.OutputPath, Artifact: artifact, Usage: usage}, nil
}

func extractGlossaryWithClient(ctx context.Context, cfg Config, client translation.TextCompleter, segments []srt.Segment, plan chunker.ChunkPlan, srcLang, tgtLang language.Language) (glossary.Artifact, translation.UsageMetadata, error) {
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
