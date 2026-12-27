package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/language"
)

func (c AppConfig) pairLabel() string {
	if _, _, err := language.Pair(c.SourceLang, c.TargetLang); err != nil {
		return "Choose languages"
	}
	short := func(code string) string {
		if strings.Contains(code, "-") {
			return code
		}
		return strings.ToUpper(code)
	}
	return short(c.SourceLang) + "   →   " + short(c.TargetLang)
}

func pairGuidance(src, dst language.Language) string {
	op, err := src.OperationTo(dst)
	if err != nil {
		if src.Code == "" {
			return "Choose a supported source language."
		}
		if dst.Code == "" {
			return "Choose a supported target language."
		}
		if src.Code == dst.Code {
			return "Choose two different languages or variants."
		}
		return "Choose a specific target variant of " + dst.Name + "."
	}
	switch op {
	case language.Region:
		return "Adapt to " + dst.Name + "."
	case language.Script:
		return "Convert to " + dst.Name + "."
	case language.ScriptRegion:
		return "Convert the script and adapt to " + dst.Name + "."
	case language.Variety:
		return "Use the conventions of " + dst.Name + "."
	}
	return ""
}

type languageField struct {
	box    fyne.CanvasObject
	button *widget.Button
	code   *widget.Label
}

func newLanguageField(title string, open func()) languageField {
	button := widget.NewButtonWithIcon("", theme.MenuDropDownIcon(), open)
	button.IconPlacement = widget.ButtonIconTrailingText
	code := widget.NewLabelWithStyle("", fyne.TextAlignTrailing, fyne.TextStyle{Monospace: true})
	code.Importance = widget.HighImportance
	return languageField{stack(2, container.NewBorder(nil, nil, bold(title), code), button), button, code}
}

func (f languageField) set(l language.Language, raw string) {
	if l.Code == "" {
		f.code.SetText("Unavailable")
		f.button.SetText(shorten(raw, 26))
		return
	}
	f.code.SetText(l.Code)
	f.button.SetText(l.Name)
}

func (a *focstApp) languageTab(p *settingsPanel) fyne.CanvasObject {
	c := &a.config
	// Keep incomplete swaps in this page, including while other tabs auto-save.
	source, target := c.SourceLang, c.TargetLang
	var change func(string, string)
	swap := func() { change(target, source) }
	src := newLanguageField("Source", func() {
		chooseLanguage(p.window, "Source language", source, target, func(id string) {
			if id == target {
				swap()
				return
			}
			change(id, target)
		})
	})
	dst := newLanguageField("Target", func() {
		chooseLanguage(p.window, "Target language", target, source, func(id string) {
			if id == source {
				swap()
				return
			}
			change(source, id)
		})
	})
	guidance := caption("")
	guidance.Alignment = fyne.TextAlignCenter
	swapButton := widget.NewButtonWithIcon("Swap languages", pageIcon("Swap"), swap)
	swapButton.Importance = widget.LowImportance

	length, speed := heading(""), heading("")
	detail := caption("")
	metrics := stack(12, bold("Target guidelines"),
		columns(stack(0, length, caption("Characters per line")), stack(0, speed, caption("Characters per second"))), detail)
	body := stack(18, stack(6, columns(src.box, dst.box), container.NewCenter(swapButton), guidance), widget.NewSeparator(), metrics)
	refresh := func() {
		s, t := language.ByCode(source), language.ByCode(target)
		_, err := s.OperationTo(t)
		src.set(s, source)
		dst.set(t, target)
		guidance.Importance = widget.MediumImportance
		text := pairGuidance(s, t)
		if err != nil {
			guidance.Importance = widget.DangerImportance
			if p.languageIncomplete {
				text += " This selection hasn’t been saved."
			}
			metrics.Hide()
		} else {
			length.Segments[0].(*widget.TextSegment).Text = fmt.Sprint(t.DefaultCPL)
			speed.Segments[0].(*widget.TextSegment).Text = fmt.Sprint(t.DefaultCPS)
			note := "Cloud line limits are optional. Reading speed guides timing when postprocessing is on."
			if s.Adaptation(t) != "" {
				note = "This conversion keeps the original cue timings. The model may leave text unchanged."
			}
			if t.Basis == language.Fallback || t.Basis == language.Borrowed {
				note = "These values are estimates for " + t.Name + ". " + note
			}
			detail.SetText(note)
			metrics.Show()
		}
		guidance.SetText(text)
		if text == "" {
			guidance.Hide()
		} else {
			guidance.Show()
		}
		body.Refresh()
	}
	change = func(from, to string) {
		if source == from && target == to {
			return
		}
		if p.namesDirty || a.extracting {
			dialog.ShowInformation("Names", "Finish extraction and save or revert dictionary edits before changing languages.", p.window)
			return
		}
		source, target = from, to
		_, _, err := language.Pair(from, to)
		p.languageIncomplete = err != nil
		refresh()
		if err != nil || c.SourceLang == from && c.TargetLang == to {
			return
		}
		c.SourceLang, c.TargetLang = from, to
		c.NamesMapping = map[string]string{}
		c.LastDict = emptyDictionaryName
		a.saveConfig()
		p.updateLayout()
		p.updateNames()
	}
	refresh()

	return page("Languages", nil, container.NewVScroll(body), nil)
}
