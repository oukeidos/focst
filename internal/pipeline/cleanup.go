package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/residue"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

// CleanupResult is a subset of the job's totals. Left includes declined,
// failed and unattempted corrections, including intentional source text.
type CleanupResult struct {
	Detected, Fixed, Requests int
	RequestError              string
	Repair                    bool
	Elapsed                   time.Duration
	Usage                     translation.UsageMetadata
	ReportPath                string
	Report                    residue.Report
}

func (r CleanupResult) Counts() string {
	return fmt.Sprintf("%d detected · %d fixed · %d left", r.Detected, r.Fixed, r.Detected-r.Fixed)
}

func (r CleanupResult) Details(provider, model string) string {
	msg := fmt.Sprintf("Source text cleanup · %s\n%.2fs · %d extra requests", r.Counts(), r.Elapsed.Seconds(), r.Requests)
	if r.Requests > 0 {
		stats := translation.Summarize(provider, model, r.Usage, translation.Timing{Elapsed: r.Elapsed})
		msg += fmt.Sprintf(" · %d tokens · %s", r.Usage.TotalTokenCount, stats.Cost())
	}
	if r.RequestError != "" {
		msg += "\n" + r.RequestError
	}
	if r.ReportPath != "" {
		msg += "\n" + r.ReportPath
	}
	return msg
}

func runCleanup(ctx context.Context, cfg Config, client residue.JSONCompleter, src, tgt language.Language, source, translated []srt.Segment, output string, protect map[string]string) ([]srt.Segment, *CleanupResult, error) {
	start := time.Now()
	r := &CleanupResult{Repair: cfg.RepairResidue}
	defer func() { r.Elapsed = time.Since(start) }()
	if cfg.OnCleanup != nil {
		cfg.OnCleanup(0, 0)
	}
	artifact, err := residue.Detect(source, translated, residue.DetectOptions{SourceLanguage: src, TargetLanguage: tgt, SourcePath: cfg.InputPath, TranslatedPath: output, ScriptSpec: cfg.ResidueScripts, NoPreprocess: true})
	if err != nil {
		return nil, r, fmt.Errorf("residue detection failed: %w", err)
	}
	r.Detected = len(artifact.Candidates)
	r.Report.Artifact = artifact
	if cfg.RepairResidue && r.Detected > 0 {
		fixed, err := residue.Repair(ctx, client, source, translated, artifact, residue.RepairOptions{
			SourceLanguage: src, TargetLanguage: tgt, Model: cfg.Model, BaseURL: cfg.BaseURL,
			MaxTokens: cfg.MaxTokens, Timeout: cfg.TranslationTimeout, ProtectedRenderings: protect, OnProgress: cfg.OnCleanup,
		})
		if err != nil {
			return nil, r, fmt.Errorf("residue repair failed: %w", err)
		}
		translated = fixed.Segments
		r.Report.Repairs = fixed.Records
		r.Usage = fixed.Usage
		r.Requests = fixed.Requests
		if fixed.RequestError != nil {
			r.RequestError = fmt.Sprintf("Source text cleanup: %d of %d requests failed. %v", fixed.RequestErrors, fixed.Requests, fixed.RequestError)
			logger.Warn(r.RequestError)
		}
		for _, rec := range fixed.Records {
			if rec.Status == "accepted" {
				r.Fixed++
			}
		}
	}
	event := "residue_detection_completed"
	if cfg.RepairResidue {
		event = "residue_repair_completed"
	}
	attrs := []any{
		"event", event, "scripts", strings.Join(artifact.Config.SelectedScripts, ","),
		"candidates", r.Detected, "records", len(r.Report.Repairs),
		"fixed", r.Fixed, "unresolved", r.Detected - r.Fixed, "requests", r.Requests,
		"candidate_path", cfg.SaveResidueCandidatesPath, "report_path", cfg.ResidueReportPath,
		"duration_ms", time.Since(start).Milliseconds(), "estimated_usd", r.Usage.EstimatedUSD,
	}
	logger.Info("Source text cleanup completed", append(attrs, r.Usage.LogAttrs()...)...)
	return translated, r, nil
}

// Keep the before/after report for review, but let standalone residue repair
// consume the candidates for the actual output, including its final times.
func saveFinalCandidates(cfg Config, src, tgt language.Language, source, translated []srt.Segment, output string, cleanup *CleanupResult) error {
	artifact := cleanup.Report.Artifact
	if cleanup.Fixed > 0 {
		var err error
		artifact, err = residue.Detect(source, translated, residue.DetectOptions{SourceLanguage: src, TargetLanguage: tgt, SourcePath: cfg.InputPath, TranslatedPath: output, ScriptSpec: cfg.ResidueScripts, NoPreprocess: true})
		if err != nil {
			return fmt.Errorf("final residue detection failed: %w", err)
		}
	} else {
		artifact.Input.TranslatedSegmentsChecksum = srt.SegmentsChecksumHex(translated)
	}
	return residue.SaveArtifact(cfg.SaveResidueCandidatesPath, artifact, cfg.Overwrite)
}

// Publish optional files only after the actual subtitle is safely on disk.
// A failed report must never require another translation.
func saveCleanupFiles(cfg Config, src, tgt language.Language, source, translated []srt.Segment, output string, cleanup *CleanupResult, legacy bool) error {
	if cleanup == nil || (cfg.SaveResidueCandidatesPath == "" && cfg.ResidueReportPath == "") {
		return nil
	}
	// SafePath may have selected a different subtitle name after preflight.
	// Never let a user-specified side file replace the resulting subtitle.
	if err := files.CheckPaths([]string{cfg.InputPath, output, cfg.LogPath, cfg.NamesPath, cfg.GlossaryPath}, cfg.SaveResidueCandidatesPath, cfg.ResidueReportPath); err != nil {
		return fmt.Errorf("subtitles saved to %s. Cannot save cleanup files: %w", output, err)
	}
	var failures []error
	if path := cfg.SaveResidueCandidatesPath; path != "" {
		var err error
		if legacy {
			err = residue.SaveArtifact(path, cleanup.Report.Artifact, cfg.Overwrite)
		} else {
			err = saveFinalCandidates(cfg, src, tgt, source, translated, output, cleanup)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("could not save residue candidates %s: %w", path, err))
		}
	}
	if path := cfg.ResidueReportPath; path != "" {
		var err error
		if cfg.AutoResidueReport {
			path, _, err = files.SafePath(output + ".cleanup.md")
		}
		if err == nil {
			err = residue.SaveMarkdownReport(path, cleanup.Report.Artifact, cleanup.Report.Repairs, cfg.Overwrite && !cfg.AutoResidueReport)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("could not save residue report %s: %w", path, err))
		} else {
			cleanup.ReportPath = path
		}
	}
	if err := errors.Join(failures...); err != nil {
		return fmt.Errorf("subtitles saved to %s. %w", output, err)
	}
	return nil
}
