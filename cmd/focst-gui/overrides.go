package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/translator"
	"github.com/oukeidos/focst/internal/userconfig"
)

// The widgets edit a draft. Only read commits the draft to the preset being
// validated by the model editor. Refreshing global hints never edits the draft.
type overrideEditor struct {
	box            *widget.Accordion
	fields         presetFields
	hint           *widget.Label
	config         *AppConfig
	draft          userconfig.TranslationOverrides
	numbers        []overrideNumber
	selects        []*settingSelect
	refreshChoices []func()
	group          *autoFields
	loading        bool
	readOnly       bool
	reset          *widget.Button
}

type overrideNumber struct {
	entry    *settingEntry
	label    string
	min, max int
	value    *userconfig.Optional[int]
	global   *int
	zero     string
}

func (a *focstApp) newOverrideEditor(panel *settingsPanel, local bool) *overrideEditor {
	e := &overrideEditor{config: &a.config}
	c, d := e.config, &e.draft
	toggle := func(label string, value *userconfig.Optional[bool], global func() bool) fyne.CanvasObject {
		s := options([]string{"Use global", "On", "Off"}, "Use global")
		e.selects = append(e.selects, s)
		e.refreshChoices = append(e.refreshChoices, func() {
			fallback := "Off"
			if global() {
				fallback = "On"
			}
			s.Options[0] = "Use global (" + fallback + ")"
			s.Selected = s.Options[0]
			if value.Set {
				s.Selected = "Off"
				if value.Value {
					s.Selected = "On"
				}
			}
			s.Refresh()
		})
		s.OnChanged = func(v string) {
			*value = userconfig.Optional[bool]{}
			if v == "On" || v == "Off" {
				*value = userconfig.Explicit(v == "On")
			}
			e.changed()
		}
		return e.fields.field(label, s, func() string {
			if global() {
				return "On"
			}
			return "Off"
		})
	}
	numeric := func(label string, value *userconfig.Optional[int], global *int, min, max int, zero string) fyne.CanvasObject {
		entry := field("")
		e.numbers = append(e.numbers, overrideNumber{entry, label, min, max, value, global, zero})
		entry.OnChanged = func(string) {
			if !e.loading {
				e.group.dirty = true
				e.updateCount()
			}
		}
		entry.commit = func() { e.group.flush() }
		entry.OnSubmitted = func(string) { e.group.flush() }
		return e.fields.field(label, entry, func() string {
			return defaultNumber(*global, zero)
		})
	}
	cleanup := options([]string{"Use global", cleanupOff, cleanupDetect, cleanupRepair}, "Use global")
	modes := []string{"", userconfig.CleanupOff, userconfig.CleanupDetect, userconfig.CleanupRepair}
	e.selects = append(e.selects, cleanup)
	e.refreshChoices = append(e.refreshChoices, func() {
		cleanup.Options[0] = "Use global (" + c.CleanupMode + ")"
		cleanup.Selected = cleanup.Options[0]
		for i, mode := range modes {
			if mode == d.Cleanup {
				cleanup.Selected = cleanup.Options[i]
			}
		}
		cleanup.Refresh()
	})
	cleanup.OnChanged = func(string) {
		i := cleanup.SelectedIndex()
		if i < 0 {
			return
		}
		d.Cleanup = modes[i]
		e.changed()
	}
	e.reset = smallButton("Reset all to global", func() {
		e.load(userconfig.TranslationOverrides{})
		e.changed()
	})
	e.hint = caption("Clear a number to inherit its default. Zero disables the timeout or selects automatic chunk limits.")
	notice := "Repair sends each matching cue and its neighbors to this model. Extra cloud requests may cost more."
	if local {
		notice = "Automatic glossary uses multiple local requests. Repair sends each matching cue and its neighbors to this server."
	}
	body := stack(6,
		columns(
			toggle("Automatic glossary", &d.AutoGlossary, func() bool { return c.glossaryDefault(local) }),
			e.fields.field("Source text cleanup", cleanup, func() string { return c.CleanupMode })),
		caption(notice), widget.NewSeparator(),
		columns(
			numeric("Target cues per chunk", &d.ChunkSize, &c.ChunkSize, 1, maxChunkSizeGUI, ""),
			numeric("Context cues per side", &d.ContextSize, &c.ContextSize, 0, maxContextSizeGUI, "")),
		columns(
			numeric("Minimum cues", &d.MinChunkSize, &c.MinCues, 0, maxChunkSizeGUI, "Auto"),
			numeric("Maximum cues", &d.MaxChunkSize, &c.MaxCues, 0, maxChunkSizeGUI, "Auto")),
		columns(
			toggle("Sentence-aware", &d.SentenceAware, func() bool { return !c.FixedChunks }),
			caption("Minimum and maximum cues apply to sentence-aware chunks.")),
		columns(
			numeric("Max attempts per chunk", &d.Attempts, &c.Attempts, 1, math.MaxInt32, strconv.Itoa(translator.DefaultRetryPolicy().MaxAttempts)),
			numeric("Request timeout · seconds", &d.TimeoutSeconds, &c.TimeoutSeconds, 0, math.MaxInt32, "Off")),
		e.hint, widget.NewSeparator(),
		columns(
			toggle("Preprocessing", &d.Preprocess, func() bool { return !c.NoPreprocess }),
			toggle("Postprocessing", &d.Postprocess, func() bool { return !c.NoPostprocess })),
		columns(
			toggle("Preprocessing language rules", &d.LangPreprocess, func() bool { return !c.NoLangPreprocess }),
			toggle("Postprocessing language rules", &d.LangPostprocess, func() bool { return !c.NoLangPostprocess })),
		container.NewHBox(e.reset))
	e.box = widget.NewAccordion(widget.NewAccordionItem("Advanced translation settings", body))
	panel.refreshOverrides = append(panel.refreshOverrides, e.refresh)
	return e
}

func defaultNumber(n int, zero string) string {
	if n == 0 && zero != "" {
		return zero
	}
	return strconv.Itoa(n)
}

func (e *overrideEditor) setReadOnly(readOnly bool) {
	e.readOnly = readOnly
	if readOnly {
		e.reset.Hide()
		e.hint.Hide()
	} else {
		e.reset.Show()
		e.hint.Show()
	}
}

func (e *overrideEditor) updateCount() {
	n := 0
	for _, s := range e.selects {
		if s.SelectedIndex() > 0 {
			n++
		}
	}
	for _, f := range e.numbers {
		if strings.TrimSpace(f.entry.Text) != "" {
			n++
		}
	}
	title := "Advanced translation settings · Global defaults"
	if n == 1 {
		title = "Advanced translation settings · 1 custom value"
	} else if n > 1 {
		title = fmt.Sprintf("Advanced translation settings · %d custom values", n)
	}
	if e.box.Items[0].Title != title {
		e.box.Items[0].Title = title
		e.box.Refresh()
	}
	if e.readOnly || n == 0 {
		e.reset.Disable()
	} else {
		e.reset.Enable()
	}
}

func (e *overrideEditor) changed() {
	e.updateCount()
	e.group.changed()
}

func (e *overrideEditor) refresh() {
	for _, fn := range e.refreshChoices {
		fn()
	}
	for _, f := range e.numbers {
		f.entry.SetPlaceHolder("Use global (" + defaultNumber(*f.global, f.zero) + ")")
	}
	e.fields.refresh(e.readOnly)
	e.updateCount()
}

func (e *overrideEditor) load(o userconfig.TranslationOverrides) {
	e.loading = true
	defer func() { e.loading = false }()
	e.draft = o
	for _, f := range e.numbers {
		text := ""
		if f.value.Set {
			text = strconv.Itoa(f.value.Value)
		}
		f.entry.SetText(text)
	}
	e.refresh()
}

func (e *overrideEditor) read() (userconfig.TranslationOverrides, error) {
	for _, f := range e.numbers {
		*f.value = userconfig.Optional[int]{}
		if strings.TrimSpace(f.entry.Text) == "" {
			continue
		}
		n, err := number(f.label, f.entry.Text, f.min, f.max, false)
		if err != nil {
			return e.draft, err
		}
		*f.value = userconfig.Explicit(n)
	}
	cfg := pipeline.Config{PresetOverrides: e.draft}
	e.config.applyAdvanced(&cfg)
	if cfg.SentenceAwareChunks && (cfg.MinChunkSize > cfg.ChunkSize || cfg.MaxChunkSize > 0 && cfg.MaxChunkSize < cfg.ChunkSize) {
		return e.draft, fmt.Errorf("target cues must fall between the minimum and maximum, including inherited limits")
	}
	return e.draft, e.draft.Validate()
}
