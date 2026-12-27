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

func visibleNativeName(l languageOption, hasGlyph func(rune) bool) string {
	if strings.EqualFold(l.Name, l.native) || strings.ContainsFunc(l.native, func(r rune) bool { return !hasGlyph(r) }) {
		return ""
	}
	return l.native
}

func chooseLanguage(w fyne.Window, title, current, opposite string, selected func(string)) {
	var d dialog.Dialog
	content, search := languagePicker(current, opposite, func(code string) {
		d.Hide()
		selected(code)
	})
	d = dialog.NewCustom(title, "Cancel", content, w)
	d.Resize(fyne.NewSize(520, 552).Min(w.Canvas().Size()))
	d.Show()
	w.Canvas().Focus(search)
}

// Keep the code with the row even when its English or native name is hidden.
func languagePicker(current, opposite string, selected func(string)) (fyne.CanvasObject, *widget.Entry) {
	search := widget.NewEntry()
	search.SetPlaceHolder("Search by English name, native name or code")
	search.ActionItem = widget.NewIcon(theme.SearchIcon())
	group := ""
	heading := bold("")

	back := widget.NewButtonWithIcon("All languages", theme.NavigateBackIcon(), nil)
	back.Importance = widget.LowImportance
	empty := container.NewCenter(widget.NewLabel("No matches. Try another name or code."))
	var rows []languageRow
	natives := pickerLabels().nativeNames
	list := widget.NewList(func() int { return len(rows) }, func() fyne.CanvasObject {
		name, native, code := widget.NewLabel(""), widget.NewLabel(""), widget.NewLabel("")
		name.Truncation = fyne.TextTruncateEllipsis
		native.Truncation = fyne.TextTruncateEllipsis
		native.Alignment = fyne.TextAlignTrailing
		code.TextStyle.Monospace = true
		return container.NewBorder(nil, nil, nil, container.NewHBox(code, widget.NewIcon(theme.ConfirmIcon())), container.NewGridWithColumns(2, name, native))
	}, func(id widget.ListItemID, obj fyne.CanvasObject) {
		row := rows[id]
		box := obj.(*fyne.Container)
		names := box.Objects[0].(*fyne.Container).Objects
		name, native := names[0].(*widget.Label), names[1].(*widget.Label)
		end := box.Objects[1].(*fyne.Container).Objects
		code, icon := end[0].(*widget.Label), end[1].(*widget.Icon)
		if row.count > 1 {
			name.SetText(row.groupName())
			native.SetText(fmt.Sprintf("%d options", row.count))
			code.SetText("")
			icon.SetResource(theme.NavigateNextIcon())
		} else {
			name.SetText(row.Name)
			native.SetText(natives[row.Code])
			code.SetText(row.Code)
			switch row.Code {
			case current:
				icon.SetResource(theme.ConfirmIcon())
			case opposite:
				icon.SetResource(pageIcon("Swap"))
			default:
				icon.SetResource(nil)
			}
		}
		box.Refresh()
	})
	top := stack(4, search, container.NewBorder(nil, nil, heading, back))
	refresh := func() {
		list.UnselectAll()
		rows = languageRows(search.Text, group)
		back.Hide()
		empty.Hide()
		switch {
		case len(rows) == 0:
			heading.SetText("No results")
			empty.Show()
		case strings.TrimSpace(search.Text) != "":
			heading.SetText(fmt.Sprintf("Matches · %d", len(rows)))
		case group != "":
			heading.SetText(group)
			back.Show()
		default:
			heading.SetText("All languages")
		}
		top.Refresh()
		list.Refresh()
		list.ScrollToTop()
	}
	back.OnTapped = func() { group = ""; refresh() }
	search.OnChanged = func(string) { group = ""; refresh() }
	list.OnSelected = func(id widget.ListItemID) {
		row := rows[id]
		if row.count > 1 {
			group = row.groupName()
			refresh()
			return
		}
		selected(row.Code)
	}
	search.OnSubmitted = func(s string) {
		if strings.TrimSpace(s) == "" {
			return
		}
		if l, err := language.ResolveInput(s); err == nil {
			selected(l.Code)
			return
		}
		if len(rows) == 1 || len(rows) > 1 && rows[0].rank == 0 && rows[1].rank != 0 {
			list.Select(0)
		}
	}
	refresh()

	return container.NewBorder(top, nil, nil, nil, container.NewStack(list, empty)), search
}
