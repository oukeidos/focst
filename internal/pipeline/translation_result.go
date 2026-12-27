package pipeline

import (
	"context"
	"time"

	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

// measure starts after credential selection. Overwrite prompts and glossary review
// are excluded from both CLI and GUI throughput.
func (cfg *Config) measure(t *translation.Timing) func() {
	start := time.Now()
	var prep, waiting time.Duration
	cfg.serverPreparation = &prep
	if confirm := cfg.OnConfirmOverwrite; confirm != nil {
		cfg.OnConfirmOverwrite = func(path string) bool {
			before := time.Now()
			ok := confirm(path)
			waiting += time.Since(before)
			return ok
		}
	}
	if review := cfg.ReviewGlossary; review != nil {
		cfg.ReviewGlossary = func(ctx context.Context, rows []glossary.Entry) ([]glossary.Entry, error) {
			before := time.Now()
			defer func() { waiting += time.Since(before) }()
			return review(ctx, rows)
		}
	}
	return func() { t.Elapsed = time.Since(start) - waiting; t.ServerPreparation = prep }
}

// TranslationStatus is the terminal state of a translation run.
type TranslationStatus string

const (
	TranslationStatusSuccess        TranslationStatus = "Success"
	TranslationStatusPartialSuccess TranslationStatus = "Partial Success"
	TranslationStatusFailure        TranslationStatus = "Failure"
	TranslationStatusSkipped        TranslationStatus = "Skipped"
)

// TranslationResult contains structured outputs from RunTranslation.
type TranslationResult struct {
	SubtitleTiming  *srt.TimingReport
	GlossaryStatus  string
	Cleanup         *CleanupResult
	Timing          translation.Timing
	Status          TranslationStatus
	RecoveryLogPath string
	OutputPath      string
	Usage           translation.UsageMetadata
	FailedChunks    int
	TotalChunks     int
}

func translationStatusFromRecovery(status string) TranslationStatus {
	switch status {
	case string(TranslationStatusSuccess):
		return TranslationStatusSuccess
	case string(TranslationStatusPartialSuccess):
		return TranslationStatusPartialSuccess
	case string(TranslationStatusFailure):
		return TranslationStatusFailure
	default:
		return TranslationStatusFailure
	}
}
