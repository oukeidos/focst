package main

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/residue"
)

func scriptLabel(name string) string {
	return strings.ReplaceAll(name, "_", " ")
}

func scriptGuidance(selected []string) string {
	for _, name := range selected {
		switch name {
		case "Braille", "SignWriting", "Inherited":
			return scriptLabel(name) + " has no standalone letters for the cleanup check. Symbols and combining marks are skipped."
		}
	}
	if slices.Contains(selected, "Han") {
		return "Han is used in Chinese, Japanese and Korean. Intentional characters can also match."
	}
	return "Shared writing systems can also match names and intentional quotations."
}

// Prefer familiar examples. For the rest, derive samples from the same
// Unicode tables that the detector uses, including supplementary planes.
func preferredSample(name string) string {
	switch name {
	case "Hiragana":
		return "あ い う"
	case "Katakana":
		return "ア イ ウ"
	case "Han":
		return "漢 字 丸"
	case "Hangul":
		return "가 나 다"
	case "Arabic":
		return "ا ب ت"
	case "Cyrillic":
		return "А Б В"
	case "Common":
		return "ー 〆"
	case "Braille":
		return "⠁ ⠃ ⠉"
	case "SignWriting":
		return "𝠀 𝠁 𝠂"
	case "Inherited":
		return "◌́ ◌̈ ◌̃"
	}
	return ""
}

func scriptSample(name string, hasGlyph func(rune) bool) string {
	var letters []string
	for _, example := range strings.Fields(preferredSample(name)) {
		// Keep each dotted circle and its combining mark together.
		if !strings.ContainsFunc(example, func(r rune) bool { return !hasGlyph(r) }) {
			letters = append(letters, example)
		}
	}
	if len(letters) > 0 {
		return strings.Join(letters, " ")
	}

	// A font may cover a different part of the script than the preferred examples.
	table := unicode.Scripts[name]
	add := func(lo, hi, stride rune) {
		for r := lo; r <= hi && len(letters) < 3; r += stride {
			if !hasGlyph(r) {
				continue
			}
			switch {
			case unicode.IsLetter(r), (name == "Braille" || name == "SignWriting") && unicode.IsSymbol(r) && r != '\u2800':
				letters = append(letters, string(r))
			case name == "Inherited" && unicode.IsMark(r) && hasGlyph('◌'):
				letters = append(letters, "◌"+string(r))
			}
		}
	}
	for _, span := range table.R16 {
		add(rune(span.Lo), rune(span.Hi), rune(span.Stride))
	}
	for _, span := range table.R32 {
		add(rune(span.Lo), rune(span.Hi), rune(span.Stride))
	}
	return strings.Join(letters, " ")
}

func matchingScripts(query string, catalog []residue.Script) []string {
	key := strings.ToLower(strings.ReplaceAll(scriptLabel(strings.TrimSpace(query)), "-", " "))
	var names []string
	for _, script := range catalog {
		if strings.Contains(strings.ToLower(scriptLabel(script.Name)), key) {
			names = append(names, script.Name)
		}
	}
	if len(names) > 0 {
		return names
	}
	// Search the pasted text using cleanup's normalization. Shared marks
	// like the long vowel mark in タワー should not add a third script.
	names = residue.ScriptsPresent(query, catalog)
	// Symbol-only scripts are searchable even though cleanup skips symbols.
	for _, name := range []string{"Braille", "SignWriting", "Inherited"} {
		if strings.ContainsFunc(query, func(r rune) bool { return unicode.Is(unicode.Scripts[name], r) }) {
			names = append(names, name)
		}
	}
	if len(names) > 1 {
		names = slices.DeleteFunc(names, func(s string) bool { return s == "Common" })
		if len(names) > 1 {
			names = slices.DeleteFunc(names, func(s string) bool { return s == "Inherited" })
		}
	}
	return names
}

func chooseScripts(w fyne.Window, initial []string, changed func([]string)) {
	samples := writingSystemSamples()
	var catalog []residue.Script
	for _, name := range residue.SupportedScripts() {
		catalog = append(catalog, residue.Script{Name: name, Table: unicode.Scripts[name]})
	}
	selected := slices.Clone(initial)
	search := widget.NewEntry()
	placeholder := "Search by name or character"
	if strings.ContainsRune(samples["Han"], '丸') {
		placeholder += ", e.g. hira or 丸"
	}
	search.SetPlaceHolder(placeholder)
	count := bold("")
	hint := caption("")
	empty := container.NewCenter(widget.NewLabel("No matches. Try a name or paste a letter."))
	const selectedHeader, allHeader = "Selected", "All writing systems"
	var rows []string
	list := widget.NewList(func() int { return len(rows) }, func() fyne.CanvasObject {
		return container.NewBorder(nil, nil, widget.NewIcon(theme.CheckButtonIcon()), widget.NewLabel(""), widget.NewLabel(""))
	}, func(id widget.ListItemID, obj fyne.CanvasObject) {
		row := obj.(*fyne.Container)
		defer row.Refresh()
		items := row.Objects
		label, icon, sample := items[0].(*widget.Label), items[1].(*widget.Icon), items[2].(*widget.Label)
		name := rows[id]
		header := name == selectedHeader || name == allHeader
		label.TextStyle.Bold = header
		label.SetText(scriptLabel(name))
		if header {
			icon.Hide()
			sample.SetText("")
			return
		}
		icon.Show()
		if slices.Contains(selected, name) {
			icon.SetResource(theme.CheckButtonCheckedIcon())
		} else {
			icon.SetResource(theme.CheckButtonIcon())
		}
		sample.SetText(samples[name])
	})
	refresh := func() {
		matches := matchingScripts(search.Text, catalog)
		rows = nil
		if strings.TrimSpace(search.Text) == "" {
			if len(selected) > 0 {
				rows = append(rows, selectedHeader)
				rows = append(rows, selected...)
			}
			if len(selected) < len(matches) {
				rows = append(rows, allHeader)
			}
			matches = slices.DeleteFunc(matches, func(s string) bool { return slices.Contains(selected, s) })
		}
		rows = append(rows, matches...)
		empty.Hide()
		if len(rows) == 0 {
			empty.Show()
		}
		count.SetText(fmt.Sprintf("%d selected", len(selected)))
		if len(selected) == 0 {
			hint.SetText("With no selection, your previous setting stays in effect.")
		} else {
			hint.SetText(scriptGuidance(selected))
		}
		list.Refresh()
	}
	list.OnSelected = func(id widget.ListItemID) {
		name := rows[id]
		list.Unselect(id)
		if name == selectedHeader || name == allHeader {
			return
		}
		if i := slices.Index(selected, name); i >= 0 {
			selected = slices.Delete(selected, i, i+1)
		} else {
			selected = append(selected, name)
		}
		if len(selected) == 0 {
			changed(initial)
		} else {
			changed(slices.Clone(selected))
		}
		refresh()
	}
	search.OnChanged = func(string) {
		refresh()
		list.ScrollToTop()
	}
	refresh()
	top := stack(4, caption("Check the translation for text left in these writing systems."), search)
	done := widget.NewButton("Done", nil)
	footer := stack(4, widget.NewSeparator(), hint, container.NewBorder(nil, nil, count, done))
	body := container.NewBorder(top, footer, nil, nil, container.NewStack(list, empty))
	d := dialog.NewCustomWithoutButtons("Choose writing systems", body, w)
	done.OnTapped = d.Hide
	d.Resize(fyne.NewSize(470, 540).Min(w.Canvas().Size()))
	d.Show()
	w.Canvas().Focus(search)
}
