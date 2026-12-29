package main

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/translation"
	"github.com/oukeidos/focst/internal/translator"
)

type homeView struct {
	report                               *widget.Button
	body, foot                           *fyne.Container
	orbit                                *orbitView
	model, action, settings, more, fresh *widget.Button
	name, info                           *widget.Label
	anim                                 *fyne.Animation
}

type jobView struct {
	progressSaved                                bool
	instructions                                 bool
	subtitleTiming                               string
	glossary                                     string
	cleanup                                      *pipeline.CleanupResult
	phase                                        string
	model, provider, input, output, log, problem string
	started                                      time.Time
	elapsed, load                                time.Duration
	total                                        int
	done                                         map[int]bool
	stopping                                     bool
	usage                                        translation.UsageMetadata
}

func (j *jobView) observe(p translator.TranslationProgress) {
	if p.TotalChunks > 0 {
		j.total = p.TotalChunks
	}
	if p.State == translator.StateCompleted && p.ChunkIndex >= 0 && p.ChunkIndex < j.total {
		j.done[p.ChunkIndex] = true
	}
	if p.Error != nil && p.State != translator.StateCanceled {
		j.problem = p.Error.Error()
	}
}

func (a *focstApp) busy() bool {
	return a.closing || a.extracting || a.serverBusy || a.state == StateProcessing
}

func smallButton(label string, fn func()) *widget.Button {
	b := widget.NewButton(label, fn)
	b.Importance = widget.LowImportance
	return b
}

func (a *focstApp) setupUI() {
	h := &homeView{}
	a.home = h
	h.orbit = newOrbit(func() {
		if a.busy() {
			return
		}
		if a.state == StateIdle {
			a.showFilePicker()
		}
	})
	h.model = smallButton("", a.quickMenu)
	h.settings = smallButton("", a.showSettingsWindow)
	h.settings.SetIcon(theme.SettingsIcon())
	h.more = smallButton("", a.jobDetails)
	h.more.SetIcon(theme.InfoIcon())
	h.action = smallButton("", a.homeAction)
	h.fresh = smallButton("New translation", func() {
		if !a.busy() {
			a.display(StateIdle)
		}
	})
	h.report = smallButton("", a.showCleanupReport)
	h.name = widget.NewLabel("")
	h.info = widget.NewLabel("")
	for _, l := range []*widget.Label{h.name, h.info} {
		l.Alignment = fyne.TextAlignCenter
		l.Truncation = fyne.TextTruncateEllipsis
	}
	h.info.Importance = widget.MediumImportance
	head := container.NewStack(container.NewCenter(h.model), container.NewHBox(layout.NewSpacer(), h.settings))
	h.foot = container.NewHBox(layout.NewSpacer(), h.fresh, h.action, layout.NewSpacer(), h.more)
	h.body = container.NewVBox(layout.NewSpacer(), container.NewCenter(h.orbit), h.name, h.info, h.report, layout.NewSpacer())
	body := container.NewBorder(head, h.foot, nil, nil, h.body)
	a.window.SetContent(container.NewPadded(body))
	a.display(StateIdle)
}

func (a *focstApp) routeLabel() string {
	s := a.config.Selection
	if s.Local {
		if s.Profile == "" {
			return "Select preset · Local"
		}
		return shorten(s.Profile, 22) + " · Local"
	}
	if s.CloudName != "" {
		return shorten(s.CloudName, 22) + " · " + providerName(s.Cloud.Provider)
	}
	label := shorten(s.Cloud.Model, 18)
	for _, p := range pipeline.CloudPresets() {
		if match, err := pipeline.ResolvePreset(p.ID, s.Cloud.Provider); err == nil && match.Model == s.Cloud.Model {
			label = p.Label
		}
	}
	if s.Cloud.Level != "" {
		label += " · " + strings.ToUpper(s.Cloud.Level[:1]) + s.Cloud.Level[1:]
	}
	if s.Cloud.Provider == pipeline.ProviderOpenAI {
		label += " · OpenAI"
	}
	return label
}

func shorten(s string, n int) string {
	v := []rune(s)
	if len(v) > n {
		return string(v[:n-1]) + "…"
	}
	return s
}

func (a *focstApp) refreshIdle() {
	if a.home == nil || a.state != StateIdle {
		return
	}
	h := a.home
	h.model.SetText(a.routeLabel() + "  ▾")
	h.action.SetText(a.config.pairLabel())
	defer h.body.Refresh()
	h.name.Hide()
	if s := a.config.Instructions; s.Active() != "" {
		label := "Instructions on"
		if s.Selected != "" {
			label = "Instructions · " + shorten(s.Selected, 20)
		}
		h.name.SetText(label)
		h.name.Show()
	} else if a.config.instructionsError != nil {
		h.name.SetText("Instructions unavailable")
		h.name.Show()
	}
	h.info.Hide()
	if a.config.LastDict != "" && a.config.LastDict != emptyDictionaryName {
		h.info.Show()
		h.info.SetText(shorten(a.config.LastDict, 30))
	} else if len(a.config.NamesMapping) > 0 {
		h.info.Show()
		h.info.SetText("Session dictionary")
	}
}

func (a *focstApp) quickMenu() {
	if a.busy() || a.state != StateIdle {
		return
	}
	if a.currentSettingsWin != nil {
		a.currentSettingsWin.RequestFocus()
		return
	}
	items, err := a.quickItems()
	if err != nil {
		dialog.ShowError(err, a.window)
		return
	}
	items = append(items, fyne.NewMenuItemSeparator(), fyne.NewMenuItem("Manage presets…", a.showSettingsWindow))
	menu := widget.NewPopUpMenu(fyne.NewMenu("", items...), a.window.Canvas())
	menu.ShowAtPosition(fyne.NewPos(max(0, (a.window.Canvas().Size().Width-menu.MinSize().Width)/2), 46))
}

func (a *focstApp) quickItems() ([]*fyne.MenuItem, error) {
	var items []*fyne.MenuItem
	choose := func(what string, s selection) {
		item := fyne.NewMenuItem(what, func() { a.config.Selection = s; a.saveConfig() })
		item.Checked = reflect.DeepEqual(s, a.config.Selection)
		items = append(items, item)
	}
	current := a.config.Selection
	for _, p := range pipeline.CloudPresets() {
		s := current
		s.Local = false
		s.CloudName = ""
		s.Cloud = p.Choice()
		choose(p.Label+" · High     "+providerName(p.Provider), s)
	}
	saved, err := pipeline.LoadSavedPresets()
	if err != nil {
		warning := fyne.NewMenuItem("Cloud presets unavailable · Check Settings", a.showSettingsWindow)
		items = append(items, warning)
	}
	for _, name := range saved.Names() {
		s := current
		s.Local = false
		s.CloudName, s.Cloud = name, saved[name]
		choose(shorten(name, 25)+" · "+providerName(s.Cloud.Provider), s)
	}
	profiles, err := llamaserver.LoadProfiles()
	if err != nil {
		return nil, err
	}
	for _, name := range profiles.Names() {
		s := current
		s.Local = true
		s.selectProfile(name, profiles[name])
		choose(shorten(name, 25)+" · Local", s)
	}
	return items, nil
}

func (a *focstApp) homeAction() {
	switch a.state {
	case StateIdle:
		a.showSettingsWindow()
		a.panel.selectPage("Languages")
	case StateProcessing:
		if a.job != nil && !a.job.stopping {
			a.job.stopping = true
			a.cancelActive("Stop & save")
			a.home.action.SetText("Stopping…")
		}
	default:
		if a.job != nil && a.job.log != "" {
			a.startRepair(a.job.log)
		} else {
			a.display(StateIdle)
		}
	}
}

func (a *focstApp) setState(s AppState) { a.safeDo("state", func() { a.display(s) }) }
func (a *focstApp) display(state AppState) {
	h := a.home
	if h.anim != nil {
		h.anim.Stop()
		h.anim = nil
	}
	a.state = state
	defer h.foot.Refresh()
	o := h.orbit
	o.frame = orbitFrame{state: state}
	h.more.Hide()
	h.report.OnTapped = a.showCleanupReport
	h.report.Hide()
	h.fresh.Hide()
	h.action.Importance = widget.LowImportance
	h.action.Refresh()
	if state == StateIdle {
		a.job = nil
		a.refreshIdle()
		o.Refresh()
		return
	}
	j := a.job
	if j == nil {
		j = &jobView{}
		a.job = j
	}
	defer h.body.Refresh()
	h.name.Show()
	h.info.Show()
	h.model.SetText(shorten(j.model, 21) + " · " + providerName(j.provider))
	if state == StateProcessing {
		a.drawProgress()
		h.anim = fyne.NewAnimation(orbitPeriod, func(frac float32) {
			if a.job != j || a.state != StateProcessing {
				return
			}
			o.frame.angle = tau * float64(frac)
			o.art.Refresh()
			if time.Since(j.started)/time.Second != j.elapsed/time.Second {
				a.drawProgress()
			}
		})
		h.anim.Curve = fyne.AnimationLinear
		h.anim.RepeatCount = fyne.AnimationRepeatForever
		h.anim.Start()
		return
	}
	h.more.Show()
	h.action.SetText("New translation")
	if j.log != "" {
		h.fresh.Show()
		h.action.Importance = widget.HighImportance
		h.action.SetText("Resume")
	}
	o.frame.progress = float64(len(j.done)) / float64(max(j.total, 1))
	switch state {
	case StateSuccess:
		o.frame.progress = 1
		h.name.SetText(filepath.Base(j.output))
		if r := j.cleanup; r != nil {
			label := r.Counts()
			if j.glossary == pipeline.GlossaryFallback {
				label = "Glossary skipped · Cleanup"
			}
			h.report.SetText(label + "  ›")
			h.report.Show()
		}
		if j.glossary == pipeline.GlossaryFallback && j.cleanup == nil {
			h.report.OnTapped = a.jobDetails
			h.report.SetText("Glossary skipped   ·   Details  ›")
			h.report.Show()
		}
		h.info.SetText(clockLabel(j.elapsed) + "   ·   " + j.cost())
	case StateCanceled:
		h.name.SetText("Stopped")
		if j.progressSaved {
			h.name.SetText("Progress saved")
		}
	case StateFailure:
		h.name.SetText("Translation failed")
		if j.output != "" {
			h.name.SetText("File saved · Check details")
		}
	case StatePartialSuccess:
		h.name.SetText("Partial translation")
	}
	if state != StateSuccess {
		h.info.SetText(j.counter())
	}
	o.Refresh()
}

func (j *jobView) counter() string {
	if j.total == 0 {
		return clockLabel(j.elapsed)
	}
	return fmt.Sprintf("%d of %d chunks   ·   %s", len(j.done), j.total, clockLabel(j.elapsed))
}

func clockLabel(d time.Duration) string {
	return fmt.Sprintf("%02d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

func (a *focstApp) drawProgress() {
	h, j := a.home, a.job
	j.elapsed = time.Since(j.started)
	o := h.orbit
	o.frame.loading = j.total == 0
	if o.frame.loading {
		text := "Preparing subtitles"
		if j.provider == pipeline.ProviderLocal {
			text = "Loading model"
		}
		h.name.SetText(text)
	} else {
		h.name.SetText(filepath.Base(j.input))
		o.frame.progress = float64(len(j.done)) / float64(j.total)
		o.number.Text = fmt.Sprint(int(math.Round(o.frame.progress * 100)))
	}
	if !j.stopping {
		if o.frame.loading {
			h.action.SetText("Cancel")
		} else {
			h.action.SetText("Stop & save")
		}
	}
	if j.phase != "" {
		h.name.SetText(j.phase)
		if !j.stopping && !o.frame.loading {
			h.action.SetText("Stop cleanup")
		}
	}
	h.info.SetText(j.counter())
	o.Refresh()
}

func (j *jobView) stats() translation.Stats {
	return translation.Summarize(j.provider, j.model, j.usage, translation.Timing{Elapsed: j.elapsed, ServerPreparation: j.load})
}

func (j *jobView) cost() string {
	s := j.stats()
	if s.CostLabel == "Reported cost" {
		return fmt.Sprintf("$%.6f", s.USD)
	}
	if s.CostLabel == "Reported subtotal" {
		return fmt.Sprintf("Subtotal $%.6f", s.USD)
	}
	if s.CostLabel == "Estimated Cost" {
		return fmt.Sprintf("Est. $%.6f", s.USD)
	}
	return s.Cost()
}

func (a *focstApp) jobDetails() {
	j := a.job
	if j == nil {
		return
	}
	w := fyne.CurrentApp().NewWindow("FoCST · Job details")
	s := j.stats()
	u := s.Usage
	info := fmt.Sprintf("%s   ·   %s\n%s\n%s", j.model, providerName(j.provider), j.counter(), s.Cost())
	if u.CostReported && u.CostUnavailable {
		info += "\nSome requests did not report a cost."
	}
	if j.load > 0 {
		info += fmt.Sprintf("\nServer preparation   %.2fs", j.load.Seconds())
	}
	if u.TotalTokenCount > 0 {
		info += fmt.Sprintf("\n\nTokens   %d in   ·   %d out   ·   %d total\nReasoning   %d   ·   Cached   %d", u.PromptTokenCount, u.CandidatesTokenCount, u.TotalTokenCount, u.ReasoningTokenCount, u.CachedTokenCount)
		if u.CacheWriteTokenCount > 0 {
			info += fmt.Sprintf("   ·   Cache write   %d", u.CacheWriteTokenCount)
		}
		info += fmt.Sprintf("\nOutput   %.2f tok/s   ·   Total   %.2f tok/s\nAveraged over the full run (%.2fs)", s.OutputRate, s.TotalRate, j.elapsed.Seconds())
	}
	if j.instructions {
		info += "\n\nTranslation instructions applied"
	}
	if j.glossary != "" {
		info += "\n\n" + j.glossary
	}
	if j.subtitleTiming != "" {
		info += "\n\n" + j.subtitleTiming
	}
	if j.cleanup != nil {
		info += "\n\n" + j.cleanup.Details(j.provider, j.model)
	}
	if j.input != "" {
		info += "\n\nInput\n" + j.input
	}
	if j.output != "" {
		info += "\n\nSaved subtitle\n" + j.output
	}
	for _, x := range []string{j.log, j.problem} {
		if x != "" {
			info += "\n\n" + x
		}
	}
	text := widget.NewLabel(info)
	text.Wrapping = fyne.TextWrapBreak
	folder := j.output
	if folder == "" {
		folder = j.log
	}
	if folder == "" {
		folder = j.input
	}
	btn := widget.NewButton("Open folder", func() {
		path, _ := filepath.Abs(filepath.Dir(folder))
		path = filepath.ToSlash(path)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		if err := fyne.CurrentApp().OpenURL(&url.URL{Scheme: "file", Path: path}); err != nil {
			dialog.ShowError(err, w)
		}
	})
	w.SetContent(container.NewPadded(container.NewBorder(nil, btn, nil, nil, container.NewVScroll(text))))
	w.Resize(fyne.NewSize(540, 370))
	w.Show()
}

func (a *focstApp) shutdown() {
	if a.closing {
		return
	}
	if a.panel != nil {
		a.panel.flush()
	}
	a.closing = true
	a.cancelActive("window closed")
	if a.home.anim != nil {
		a.home.anim.Stop()
		a.home.anim = nil
	}
	a.home.action.SetText("Closing…")
	a.safeGo("shutdown", func() {
		a.workers.Wait()
		_ = a.servers.Stop(context.Background())
		a.safeDo("close", func() { clear(a.keys); a.window.SetCloseIntercept(nil); a.window.Close() })
	})
}
