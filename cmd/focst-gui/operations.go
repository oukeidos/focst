package main

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/names"
	"github.com/oukeidos/focst/internal/openai"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translator"
)

type extractionRequest struct {
	provider, model, workType, title, year, source, target string
	limit                                                  int
}

func (r extractionRequest) extract(ctx context.Context, cfg pipeline.Config) (map[string]string, error) {
	var result []names.CharacterMapping
	var err error
	switch r.provider {
	case pipeline.ProviderOpenRouter:
		cfg.Model, cfg.MaxTokens = r.model, r.limit
		client := pipeline.NewOpenRouterClient(cfg)
		result, _, err = names.NewRouterExtractor(client).Extract(ctx, r.workType, r.title, r.year, r.limit, r.source, r.target)
	case pipeline.ProviderOpenAI:
		client := openai.NewClient(cfg.APIKey, metadata.DefaultOpenAINamesModel)
		result, _, err = names.NewExtractor(client).Extract(ctx, r.workType, r.title, r.year, r.limit, r.source, r.target)
	default:
		return nil, fmt.Errorf("choose an extraction provider")
	}
	if err != nil {
		return nil, err
	}
	mapping := make(map[string]string, len(result))
	for _, m := range result {
		mapping[m.Source] = m.Target
	}
	return mapping, nil
}

func (a *focstApp) startNameExtraction(r extractionRequest, parent fyne.Window, onDone func(map[string]string, error)) {
	if a.busy() {
		onDone(nil, fmt.Errorf("wait for the current job"))
		return
	}
	key := a.serviceKey(r.provider)
	if key == "" {
		onDone(nil, fmt.Errorf("add a %s key in API keys first", providerName(r.provider)))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	id := a.setActiveCancel(cancel)
	a.extracting = true
	a.workers.Add(1)
	a.safeGo("ops.names.extract", func() {
		defer a.workers.Done()
		defer cancel()
		defer a.clearActiveCancel(id)
		mapping, err := r.extract(ctx, pipeline.Config{APIKey: key})
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		a.safeDo("ops.names.done", func() {
			a.extracting = false
			if a.currentSettingsWin == parent && !a.closing {
				onDone(mapping, err)
			}
		})
	})
}

func isModelNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "model_not_found") {
		return true
	}
	if strings.Contains(msg, "model not found or no access") {
		return true
	}
	if strings.Contains(msg, "does not exist or you do not have access to it") {
		return true
	}
	if strings.Contains(msg, "the model") && strings.Contains(msg, "does not exist") {
		return true
	}
	if strings.Contains(msg, "publisher model") && strings.Contains(msg, "was not found") {
		return true
	}
	if strings.Contains(msg, "models/") && strings.Contains(msg, "not found") && strings.Contains(msg, "generatecontent") {
		return true
	}
	if strings.Contains(msg, "not supported for generatecontent") && strings.Contains(msg, "models/") {
		return true
	}
	return false
}

func stateForTranslationResult(result pipeline.TranslationResult) AppState {
	switch result.Status {
	case pipeline.TranslationStatusSuccess:
		return StateSuccess
	case pipeline.TranslationStatusPartialSuccess:
		return StatePartialSuccess
	case pipeline.TranslationStatusFailure:
		return StateFailure
	case pipeline.TranslationStatusSkipped:
		return StateCanceled
	default:
		// Treat empty/unknown status as failure to avoid false-positive success states.
		return StateFailure
	}
}

func (a *focstApp) startTranslation(input string) {
	if a.busy() {
		return
	}
	if state, ok := debugStateForPath(input); ok {
		a.display(state)
		return
	}
	scope := "cloud"
	if a.config.Selection.Local {
		scope = "local"
	}
	if p := a.panel; p != nil && !p.flushFor(scope) {
		p.window.RequestFocus()
		if p.languageIncomplete {
			p.selectPage("Languages")
			return
		}
		dialog.ShowInformation("Invalid settings", "Correct the highlighted settings or close Settings to use the last saved values.", p.window)
		return
	}
	c := a.config
	_, target, err := language.Pair(c.SourceLang, c.TargetLang)
	if err != nil {
		a.showSettingsWindow()
		a.panel.selectPage("Languages")
		dialog.ShowError(err, a.currentSettingsWin)
		return
	}
	cfg, err := c.Selection.config()
	if err != nil {
		a.showSettingsWindow()
		a.pendingInput = input
		a.panel.selectPage("Translation")
		dialog.ShowError(err, a.currentSettingsWin)
		return
	}
	cfg.Instructions = c.Instructions.Active()
	cfg.InputPath = input
	cfg.OutputPath = srt.GenerateOutputPath(input, target.Code)
	cfg.SourceLang, cfg.TargetLang = c.SourceLang, c.TargetLang
	c.applyAdvanced(&cfg)
	if cfg.AutoGlossary && c.ReviewGlossary {
		cfg.ReviewGlossary = a.reviewGlossary
	}
	cfg.NoPreprocess, cfg.NoLangPreprocess = c.NoPreprocess, c.NoLangPreprocess
	cfg.NoPostprocess, cfg.NoLangPostprocess = c.NoPostprocess, c.NoLangPostprocess
	cfg.NamesMapping = maps.Clone(c.NamesMapping)
	a.withKey(cfg.Provider, filepath.Base(input), func(key string) {
		cfg.APIKey = key
		a.run(cfg, nil)
	})
}

func (a *focstApp) startRepair(path string) {
	if a.busy() {
		return
	}
	if state, ok := debugStateForPath(path); ok {
		a.display(state)
		return
	}
	log, hash, err := recovery.LoadSessionLogWithHash(path)
	if err == nil {
		err = log.Validate()
	}
	if err != nil {
		dialog.ShowError(err, a.window)
		return
	}
	cfg := pipeline.Config{Provider: log.Provider}
	extra := ""
	if log.Provider == pipeline.ProviderLocal {
		s := a.config.Selection
		s.Local = true
		cfg, err = s.config()
		if err != nil {
			a.showSettingsWindow()
			dialog.ShowError(err, a.currentSettingsWin)
			return
		}
		if cfg.Model != log.Model {
			dialog.ShowError(fmt.Errorf("select a trusted local preset for %s before resuming", log.Model), a.window)
			return
		}
		extra = "\nPreset    " + s.Profile
		if log.RequestSettings.LocalProfile != "" && s.Profile != log.RequestSettings.LocalProfile {
			extra += "\nPrevious   " + log.RequestSettings.LocalProfile
		}
	}
	plan, err := recovery.PlanOutput(path, log, false)
	if err != nil {
		dialog.ShowError(err, a.window)
		return
	}
	if plan.ReuseHash != "" {
		extra += "\nThe partial file has changed or lacks a checksum.\nReuse completed cues from " + filepath.Base(plan.Source) + "?"
		cfg.ReuseOutputHash = plan.ReuseHash
	}
	if plan.Destination != recovery.ResolveOutputPath(path, log.OutputPath) {
		extra += "\nSave separately as " + filepath.Base(plan.Destination)
	}
	if log.RequestSettings.Instructions != "" {
		extra += "\nReuse the original translation instructions"
		cfg.Instructions = log.RequestSettings.Instructions
	}
	if log.GlossaryPath != "" {
		extra += "\nReuse saved glossary"
	}
	if log.ResidueScripts != "" {
		if log.ResidueDetectOnly {
			extra += "\nSource text check · offline"
		} else {
			extra += "\nSource text cleanup may send additional requests."
		}
		for _, name := range []string{log.ResidueCandidates, log.ResidueReport} {
			if name != "" {
				if dest, e := recovery.ArtifactOutput(path, name); e == nil {
					extra += "\n" + dest
				}
			}
		}
	}
	cfg.LogPath = path
	cfg.RecoveryHash = hash
	cfg.Model = log.Model
	cfg.NamesMapping = maps.Clone(a.config.NamesMapping)
	message := fmt.Sprintf("%s\n%s · %s\n%d of %d chunks remaining%s", shorten(filepath.Base(log.InputPath), 28), providerName(log.Provider), shorten(log.Model, 24), len(log.FailedChunks), log.TotalChunks, extra)
	dialog.ShowConfirm("Resume translation", message, func(ok bool) {
		if !ok || a.busy() {
			return
		}
		a.withKey(cfg.Provider, filepath.Base(log.InputPath), func(key string) { cfg.APIKey = key; a.run(cfg, log) })
	}, a.window)
}

// Snapshot all widget state on the UI thread. Worker callbacks only enqueue
// immutable values, and an old job cannot update the next job's display.
func (a *focstApp) run(cfg pipeline.Config, log *recovery.SessionLog) {
	if a.busy() {
		return
	}
	j := &jobView{instructions: cfg.Instructions != "", model: cfg.Model, provider: cfg.Provider, started: time.Now(), input: cfg.InputPath, done: map[int]bool{}}
	if log != nil {
		j.input = recovery.ResolveInputPath(cfg.LogPath, log.InputPath)
		j.output = recovery.ResolveOutputPath(cfg.LogPath, log.OutputPath)
		j.log = cfg.LogPath
		failed := make(map[int]bool, len(log.FailedChunks))
		for _, i := range log.FailedChunks {
			failed[i] = true
		}
		for i := 0; i < log.TotalChunks; i++ {
			if !failed[i] {
				j.done[i] = true
			}
		}
	}
	a.job = j
	a.display(StateProcessing)
	cfg.LlamaManager = a.servers
	cfg.OnGlossary = func(phase string) {
		a.safeDo("translation.glossary", func() {
			if a.job == j && a.state == StateProcessing && !a.closing {
				j.phase = phase
				a.drawProgress()
			}
		})
	}
	cfg.OnCleanup = func(done, total int) {
		a.safeDo("translation.cleanup", func() {
			if a.job != j || a.state != StateProcessing || a.closing {
				return
			}
			j.phase = "Checking source text"
			if total > 0 {
				j.phase = fmt.Sprintf("Fixing source text · %d of %d", done+1, total)
			}
			a.drawProgress()
		})
	}
	cfg.OnProgress = func(p translator.TranslationProgress) {
		a.safeDo("translation.progress", func() {
			if a.job != j || a.state != StateProcessing || a.closing {
				return
			}
			j.phase = ""
			j.observe(p)
			a.drawProgress()
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	id := a.setActiveCancel(cancel)
	a.workers.Add(1)
	a.safeGo("translation", func() {
		defer a.workers.Done()
		defer cancel()
		defer a.clearActiveCancel(id)
		var result pipeline.TranslationResult
		var err error
		if log != nil {
			r, e := pipeline.RunRepair(ctx, cfg)
			err = e
			result = pipeline.TranslationResult{SubtitleTiming: r.SubtitleTiming, Cleanup: r.Cleanup, Timing: r.Timing, Usage: r.Usage, Status: r.Status, OutputPath: r.OutputPath, TotalChunks: r.TotalChunks, FailedChunks: r.FailedChunks}
			if err != nil {
				result.RecoveryLogPath = cfg.LogPath
			}
		} else {
			result, err = pipeline.RunTranslation(ctx, cfg)
		}
		canceled := ctx.Err() != nil

		a.safeDo("translation.finished", func() {
			if a.job != j || a.closing {
				return
			}
			j.elapsed, j.load = result.Timing.Elapsed, result.Timing.ServerPreparation
			j.usage = result.Usage
			j.cleanup = result.Cleanup
			if result.SubtitleTiming != nil {
				j.subtitleTiming = result.SubtitleTiming.Summary()
			}
			j.glossary = result.GlossaryStatus
			if result.TotalChunks > 0 {
				j.total = result.TotalChunks
			}
			j.log = result.RecoveryLogPath
			if result.OutputPath != "" {
				j.output = result.OutputPath
			}
			state := stateForTranslationResult(result)
			if err != nil && err != context.Canceled {
				j.problem = err.Error()
				if state != StatePartialSuccess {
					logger.Error("Job failed", "error", err)
					state = StateFailure
				} else {
					logger.Warn("Partial translation", "remaining", result.FailedChunks, "error", err)
				}
			}
			if (canceled || err == context.Canceled) && state != StateSuccess {
				state = StateCanceled
			}
			if state == StateSuccess {
				j.problem = ""
			}
			a.display(state)
			if state == StateFailure && j.problem != "" {
				a.jobDetails()
			}
		})
	})
}
