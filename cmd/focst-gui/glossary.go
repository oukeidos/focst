package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/glossary"
)

func (a *focstApp) glossarySettings(resetting *bool) (fyne.CanvasObject, func()) {
	c := &a.config
	auto, review := check("Automatic glossary", nil), check("Review before translation", nil)
	local := check("Automatic glossary", nil)
	local.SetChecked(c.LocalGlossary)
	auto.SetChecked(c.CloudGlossary)
	review.SetChecked(c.ReviewGlossary)
	update := func() {
		if auto.Checked {
			review.Enable()
		} else {
			review.Disable()
		}
		c.CloudGlossary, c.LocalGlossary, c.ReviewGlossary = auto.Checked, local.Checked, review.Checked
	}
	update()
	changed := func(bool) {
		update()
		if !*resetting {
			a.saveConfig()
		}
	}
	auto.OnChanged, review.OnChanged, local.OnChanged = changed, changed, changed
	return stack(2, bold("Cloud glossary"), columns(auto, review),
			caption("Send the full subtitle text to the translation model once to keep names and terms consistent. This adds time and cost. If generation fails, translation continues."),
			widget.NewSeparator(), columns(bold("Local glossary"), local), caption("Extract terms in several passes over groups of subtitle chunks. This adds local processing time.")),
		func() { auto.SetChecked(true); local.SetChecked(false); review.SetChecked(false) }
}

// The worker waits for an explicit choice or job cancellation. Only the UI
// touches the draft, and Cancel never continues with unreviewed terms.
func (a *focstApp) reviewGlossary(ctx context.Context, entries []glossary.Entry) ([]glossary.Entry, error) {
	type decision struct {
		rows []glossary.Entry
		err  error
	}
	done := make(chan decision, 1)
	var w fyne.Window
	a.safeDo("glossary.review", func() {
		if ctx.Err() != nil || a.closing {
			done <- decision{err: context.Canceled}
			return
		}
		w = fyne.CurrentApp().NewWindow("FoCST · Review glossary")
		finish := func(rows []glossary.Entry, err error) {
			if w == nil {
				return
			}
			w.SetCloseIntercept(nil)
			w.Close()
			w = nil
			done <- decision{rows, err}
		}
		cancel := func() { finish(nil, context.Canceled) }
		w.SetCloseIntercept(cancel)
		w.Canvas().SetOnTypedKey(func(e *fyne.KeyEvent) {
			if e.Name == fyne.KeyEscape {
				cancel()
			}
		})
		w.SetContent(glossaryEditor(entries, func(rows []glossary.Entry) { finish(rows, nil) }, cancel))
		w.Resize(fyne.NewSize(590, 540))
		w.Show()
		w.RequestFocus()
	})
	select {
	case d := <-done:
		return d.rows, d.err
	case <-ctx.Done():
		a.safeDo("glossary.close", func() {
			if w != nil {
				w.Close()
			}
		})
		return nil, ctx.Err()
	}
}

func glossaryEditor(entries []glossary.Entry, apply func([]glossary.Entry), cancel func()) fyne.CanvasObject {
	draft := slices.Clone(entries)
	current := -1
	edit := widget.NewEntry()
	edit.SetPlaceHolder("Leave blank to exclude this entry")
	source := caption("")
	list := widget.NewList(func() int { return len(draft) }, func() fyne.CanvasObject {
		l, r := widget.NewLabel(""), widget.NewLabel("")
		l.Truncation, r.Truncation = fyne.TextTruncateEllipsis, fyne.TextTruncateEllipsis
		return container.NewGridWithColumns(2, l, r)
	}, func(i widget.ListItemID, o fyne.CanvasObject) {
		cells := o.(*fyne.Container).Objects
		cells[0].(*widget.Label).SetText(draft[i].Source)
		text := draft[i].Rendering
		if strings.TrimSpace(text) == "" {
			text = "Excluded"
		}
		cells[1].(*widget.Label).SetText(text)
	})
	list.OnSelected = func(i widget.ListItemID) {
		current = i
		source.SetText(draft[i].Source)
		edit.SetText(draft[i].Rendering)
	}
	edit.OnChanged = func(s string) {
		if current >= 0 {
			draft[current].Rendering = strings.TrimSpace(s)
			list.RefreshItem(current)
		}
	}
	if len(draft) > 0 {
		list.Select(0)
	}
	reset := smallButton("Restore", func() {
		if current >= 0 {
			edit.SetText(entries[current].Rendering)
		}
	})
	clear := smallButton("Exclude", func() { edit.SetText("") })
	accept := widget.NewButton("Translate", func() { apply(glossary.CloudEntries(draft, nil)) })
	accept.Importance = widget.HighImportance
	header := stack(4, heading(fmt.Sprintf("Review glossary · %d", len(draft))), caption("Select an entry to edit its translation or exclude it for this job. Your name dictionary takes priority."), columns(bold("Source"), bold("Translation")), widget.NewSeparator())
	footer := stack(4, widget.NewSeparator(), source, container.NewBorder(nil, nil, nil, container.NewHBox(clear, reset), edit),
		container.NewBorder(nil, nil, smallButton("Cancel job", cancel), container.NewHBox(smallButton("Skip glossary", func() { apply(nil) }), accept)))
	return container.NewPadded(container.NewBorder(header, footer, nil, nil, list))
}
