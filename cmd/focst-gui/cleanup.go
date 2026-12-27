package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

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
	spec := field("")
	spec.SetPlaceHolder("e.g. Hiragana, Katakana, Han")
	if c.CleanupScripts != "" && c.CleanupScripts != residue.AutoScripts {
		scripts.SetSelected(customScripts)
		spec.SetText(c.CleanupScripts)
	}
	save := check("Save cleanup report", nil)
	save.SetChecked(c.SaveCleanupReport)
	note := caption("")
	custom := labeled("Unicode scripts · comma-separated", spec)
	update := func() {
		custom.Hide()
		if mode.Selected == cleanupOff {
			scripts.Disable()
			save.Disable()
			note.SetText("Skip the final check for untranslated text.")
			return
		}
		scripts.Enable()
		save.Enable()
		if scripts.Selected == customScripts {
			custom.Show()
		}
		if mode.Selected == cleanupRepair {
			note.SetText("Each match sends the cue and its neighbors to the selected model. Cloud requests may cost extra. Intentional text can also match.")
		} else {
			note.SetText("Check for untranslated text offline. Review matches after translation. No extra model requests.")
		}
	}
	group := p.auto(func() error {
		value := residue.AutoScripts
		if scripts.Selected == customScripts {
			value = strings.TrimSpace(spec.Text)
			if _, _, err := residue.ParseScriptList(value); err != nil {
				if mode.Selected != cleanupOff {
					return err
				}
				value = residue.AutoScripts
			}
		}
		c.CleanupMode, c.CleanupScripts, c.SaveCleanupReport = mode.Selected, value, save.Checked
		if !*resetting {
			a.saveConfig()
		}
		return nil
	}, spec)
	change := func(string) { update(); group.changed() }
	mode.OnChanged, scripts.OnChanged = change, change
	save.OnChanged = func(bool) { group.changed() }
	update()
	reset := func() {
		mode.SetSelected(cleanupDetect)
		scripts.SetSelected(automaticScripts)
		spec.SetText("")
		save.SetChecked(false)
		group.changed()
	}
	return stack(4, bold("Source text cleanup"), columns(labeled("After translation", mode), labeled("Writing systems", scripts)), custom, group.message, note, save), reset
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
	w.SetContent(container.NewPadded(container.NewBorder(header, nil, nil, nil, container.NewVScroll(body))))
	w.Resize(fyne.NewSize(540, 440))
	w.Show()
}
