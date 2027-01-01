package main

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/residue"
)

const (
	cleanupOff       = "Off"
	cleanupDetect    = "Detect only"
	cleanupRepair    = "Detect and repair"
	automaticScripts = "Automatic"
	customScripts    = "Custom…"
)

func (a *focstApp) cleanupSettings(p *settingsPanel, resetting *bool) (fyne.CanvasObject, func()) {
	c := &a.config
	mode := options([]string{cleanupOff, cleanupDetect, cleanupRepair}, c.CleanupMode)
	scripts := options([]string{automaticScripts, customScripts}, automaticScripts)
	current, _, err := residue.ParseScriptList(c.CleanupScripts)
	if err != nil {
		c.CleanupScripts = residue.AutoScripts
	}
	var selected []string
	for _, script := range current {
		selected = append(selected, script.Name)
	}
	save := check("Save cleanup report", nil)
	save.SetChecked(c.SaveCleanupReport)
	note := caption("")
	help := caption("")
	chips := container.New(layout.NewRowWrapLayout())
	add := widget.NewButtonWithIcon("Add writing systems", theme.ContentAddIcon(), nil)
	add.Importance = widget.LowImportance
	custom := stack(2, chips, container.NewHBox(add))
	update := func() {
		custom.Hide()
		help.Hide()
		if mode.Selected == cleanupOff {
			scripts.Disable()
			save.Disable()
			note.SetText("Skip the final check unless the selected preset overrides this default.")
			return
		}
		scripts.Enable()
		save.Enable()
		help.Show()
		if len(selected) > 0 {
			custom.Show()
			help.SetText(scriptGuidance(selected))
		} else {
			help.SetText("Automatically check writing systems that are common in the source and rare in the translation.")
		}
		if mode.Selected == cleanupRepair {
			note.SetText("Unless overridden by a preset, each match sends the cue and its neighbors to the selected model. Cloud requests may cost extra. Intentional text can also match.")
		} else {
			note.SetText("Check for untranslated text offline. A custom preset can override this default.")
		}
	}
	persist := func() {
		c.CleanupMode, c.SaveCleanupReport = mode.Selected, save.Checked
		c.CleanupScripts = residue.AutoScripts
		if len(selected) > 0 {
			c.CleanupScripts = strings.Join(selected, ", ")
		}
		if !*resetting {
			a.saveConfig()
		}
	}
	var setSelection func([]string)
	render := func() {
		// Reflect the saved choice without reopening the picker.
		scripts.Selected = automaticScripts
		if len(selected) > 0 {
			scripts.Selected = customScripts
		}
		scripts.Refresh()
		var buttons []fyne.CanvasObject
		for i, name := range selected {
			chip := widget.NewButton(scriptLabel(name)+"  ×", func() {
				setSelection(slices.Delete(slices.Clone(selected), i, i+1))
			})
			buttons = append(buttons, chip)
		}
		chips.Objects = buttons
		chips.Refresh()
		update()
	}
	setSelection = func(names []string) {
		selected = names
		render()
		persist()
	}
	add.OnTapped = func() {
		chooseScripts(p.window, selected, setSelection)
	}
	scripts.OnChanged = func(choice string) {
		if choice == customScripts {
			if len(selected) == 0 {
				scripts.Selected = automaticScripts
			}
			add.OnTapped()
			return
		}
		setSelection(nil)
	}
	mode.OnChanged = func(string) { update(); persist() }
	save.OnChanged = func(bool) { persist() }
	render()
	reset := func() {
		mode.SetSelected(cleanupDetect)
		setSelection(nil)
		save.SetChecked(false)
	}
	return stack(4, bold("Source text cleanup"), columns(labeled("After translation", mode), labeled("Writing systems", scripts)), custom, help, note, save), reset
}

// Render plain text from this job, independent of whether a file was saved.
func (a *focstApp) showCleanupReport() {
	j := a.job
	if j == nil || j.cleanup == nil {
		return
	}
	r := j.cleanup
	w := fyne.CurrentApp().NewWindow("FoCST · Source text cleanup")
	records := map[int]residue.RepairRecord{}
	for _, row := range r.Report.Repairs {
		records[row.ID] = row
	}
	var b strings.Builder
	for _, cue := range r.Report.Artifact.Candidates {
		fmt.Fprintf(&b, "Cue %d   ·   %s   ·   %s\n%s\n\n%s\n", cue.ID, cue.StartTime, strings.Join(cue.Residues, ", "), cue.SourceText, cue.CurrentText)
		if row, ok := records[cue.ID]; ok {
			if row.Status == "accepted" {
				fmt.Fprintf(&b, "↓\n%s\n", row.Proposed)
			} else {
				fmt.Fprintf(&b, "Kept original · %s\n", row.Reason)
			}
		} else if r.Repair {
			b.WriteString("Kept original · not attempted\n")
		}
		b.WriteString("\n")
	}
	if r.Detected == 0 {
		b.WriteString("No matching source text.")
	}
	body := caption(b.String())
	header := stack(4, bold(r.Counts()), caption("Matches can include names and intentional quotations. Review changes in context."), widget.NewSeparator())
	if j.glossary == pipeline.GlossaryFallback {
		header.Add(caption(j.glossary))
	}
	w.SetContent(container.NewPadded(container.NewBorder(header, nil, nil, nil, container.NewVScroll(body))))
	w.Resize(fyne.NewSize(540, 440))
	w.Show()
}
