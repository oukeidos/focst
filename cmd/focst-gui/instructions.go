package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/rivo/uniseg"
)

func (a *focstApp) instructionsTab(p *settingsPanel) fyne.CanvasObject {
	const title = "Instructions"
	if err := a.config.instructionsError; err != nil {
		message := caption("Instructions are off. " + err.Error())
		message.Importance = widget.DangerImportance
		return page(title, nil, container.NewVScroll(message), nil)
	}
	s := &a.config.Instructions
	enabled := check("Use instructions", nil)
	enabled.SetChecked(s.Enabled)
	editor := field("")
	editor.MultiLine = true
	editor.Wrapping = fyne.TextWrapWord
	editor.SetMinRowsVisible(6)
	editor.SetPlaceHolder("Describe the tone, character relationships or terminology you want.")
	editor.SetText(s.Text())
	count := widget.NewLabel("")
	count.Importance = widget.MediumImportance
	status := caption("")
	update := func(text string) {
		n := uniseg.GraphemeClusterCount(strings.TrimSpace(text))
		if n == 1 {
			count.SetText("1 character")
		} else {
			count.SetText(fmt.Sprintf("%d characters", n))
		}
		switch {
		case !enabled.Checked:
			status.SetText("Off · You can edit instructions without applying them.")
		case n == 0:
			status.SetText("Empty · Only the built-in translation prompt will be used.")
		default:
			status.SetText("On · Applies to every chunk in new translations.")
		}
	}
	update(editor.Text)
	editor.OnChanged = update
	menu := presetMenu[string]{
		window: p.window, kind: "instruction", store: s, allowDraft: true,
		current: func() string { return editor.Text },
		create: func(name *widget.Entry, save func(string, string)) {
			d := dialog.NewForm("New instruction preset", "Create", "Cancel", []*widget.FormItem{widget.NewFormItem("Name", name)}, func(ok bool) {
				if ok {
					save(strings.TrimSpace(name.Text), "")
				}
			}, p.window)
			name.OnSubmitted = func(string) { d.Submit() }
			d.Resize(fyne.NewSize(420, d.MinSize().Height))
			d.Show()
			p.window.Canvas().Focus(name)
		},
	}
	group := p.auto(func() error {
		if err := s.Update(enabled.Checked, menu.label, editor.Text); err != nil {
			return err
		}
		a.refreshIdle()
		return nil
	}, editor)
	menu.group = group
	enabled.OnChanged = func(bool) {
		update(editor.Text)
		group.changed()
	}
	menu.pick = func(name string) {
		text := s.Draft
		if name != "" {
			text = s.Presets[name]
		}
		// Creation, rename and delete already saved the new selection.
		// In particular, deleting a preset turns instructions off.
		editor.SetText(text)
		if name == s.Selected {
			group.dirty = false
			enabled.SetChecked(s.Enabled)
			a.refreshIdle()
		} else {
			group.changed()
		}
		update(text)
	}
	presets := menu.build(s.Selected)
	top := stack(10, presets, group.message, widget.NewSeparator(),
		container.NewBorder(nil, nil, bold("Translation guidance"), count))
	help := caption("Cloud and local models share these instructions. Cloud providers receive the text with each chunk. Recovery files keep a copy. Name extraction, glossary generation and cleanup use separate prompts.")
	bottom := stack(8, status, help)
	return page(title, enabled, container.NewBorder(top, nil, nil, nil, inset(6, 0, 0, 0, editor)), bottom)
}
