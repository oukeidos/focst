package main

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

type presetStore[T any] interface {
	Names() []string
	CheckName(name, replacing string) error
	Change(from, to string, value T) error
}

// Both editors use the same selection and save rules. Only creation needs
// provider-specific fields. A cancelled dialog never changes the active preset.
type presetMenu[T any] struct {
	window          fyne.Window
	kind            string
	store           presetStore[T]
	loadErr         error
	builtins        []string
	group           *autoFields
	current         func() T
	pick            func(string)
	create          func(*widget.Entry, func(string, T))
	selector        *settingSelect
	label, newLabel string
	allowDraft      bool
}

func (m *presetMenu[T]) options() []string {
	values := append(slices.Clone(m.builtins), m.store.Names()...)
	if m.allowDraft && len(values) > 0 {
		values = append([]string{"Free text"}, values...)
	}
	m.newLabel = "New preset…"
	if m.loadErr == nil {
		// Existing names must remain accessible even if they match the action.
		for slices.Contains(values, m.newLabel) {
			m.newLabel = "+ " + m.newLabel
		}
		values = append(values, m.newLabel)
	}
	return values
}

func (m *presetMenu[T]) display(label string) {
	m.label = label
	changed := m.selector.OnChanged
	m.selector.OnChanged = nil
	if label == "" {
		m.selector.ClearSelected()
	} else {
		m.selector.SetSelected(label)
	}
	m.selector.OnChanged = changed
}

func (m *presetMenu[T]) change(from, to string, value T) {
	if err := m.store.Change(from, to, value); err != nil {
		dialog.ShowError(err, m.window)
		return
	}
	m.selector.SetOptions(m.options())
	if to == "" && !m.allowDraft {
		if len(m.builtins) > 0 {
			to = m.builtins[0]
		} else if names := m.store.Names(); len(names) > 0 {
			to = names[0]
		}
	}
	if to == "" {
		m.selector.ClearSelected()
	} else {
		m.selector.SetSelected(to)
	}
}

func (m *presetMenu[T]) nameField(from string) *widget.Entry {
	entry := widget.NewEntry()
	entry.SetText(from)
	entry.SetPlaceHolder("Preset name")
	entry.Validator = func(value string) error {
		return m.store.CheckName(strings.TrimSpace(value), from)
	}
	return entry
}

func (m *presetMenu[T]) saveAs(from string) {
	if !m.group.flush() {
		return
	}
	title, action := "Save "+m.kind+" preset", "Save"
	if from != "" {
		title, action = "Rename "+m.kind+" preset", "Rename"
	}
	entry := m.nameField(from)
	d := dialog.NewForm(title, action, "Cancel", []*widget.FormItem{widget.NewFormItem("Name", entry)}, func(ok bool) {
		if name := strings.TrimSpace(entry.Text); ok && name != "" && name != from {
			m.change(from, name, m.current())
		}
	}, m.window)
	entry.OnSubmitted = func(string) { d.Submit() }
	d.Resize(fyne.NewSize(420, d.MinSize().Height))
	d.Show()
	m.window.Canvas().Focus(entry)
}

func (m *presetMenu[T]) build(initial string) fyne.CanvasObject {
	m.selector = options(m.options(), "")
	m.selector.PlaceHolder = "No preset"
	if !m.allowDraft && len(m.builtins) == 0 {
		m.selector.PlaceHolder = "Select preset"
	}
	saveAs := widget.NewButton("Save as…", func() { m.saveAs("") })
	rename := widget.NewButton("Rename", func() { m.saveAs(m.label) })
	remove := widget.NewButton("Delete", func() {
		name := m.label
		message := fmt.Sprintf("Delete %q from this computer?", name)
		if m.kind == "local" {
			message += "\nModel files and running servers will be left in place."
		}
		d := dialog.NewConfirm("Delete "+m.kind+" preset?", message, func(ok bool) {
			if ok {
				var zero T
				m.change(name, "", zero)
			}
		}, m.window)
		d.SetConfirmText("Delete")
		d.SetConfirmImportance(widget.DangerImportance)
		d.Show()
	})
	status := caption("Edits save automatically. Choose Save as… first to keep the original.")
	update := func() {
		if m.label == "" || slices.Contains(m.builtins, m.label) {
			rename.Disable()
			remove.Disable()
			status.Hide()
		} else {
			rename.Enable()
			remove.Enable()
			status.Show()
		}
		if m.loadErr != nil || (!m.allowDraft && len(m.builtins) == 0 && m.label == "") {
			saveAs.Disable()
		} else {
			saveAs.Enable()
		}
		if m.loadErr != nil {
			status.SetText(m.loadErr.Error())
			status.Importance = widget.DangerImportance
			status.Show()
		}
	}
	m.display(initial)
	update()
	m.selector.OnChanged = func(label string) {
		if m.allowDraft {
			if !m.group.flush() {
				m.display(m.label)
				return
			}
			if label == "Free text" {
				label = ""
				m.display("")
			}
		}
		if label == m.newLabel {
			m.display(m.label)
			m.create(m.nameField(""), func(name string, value T) { m.change("", name, value) })
			return
		}
		m.label = label
		m.pick(label)
		update()
	}
	bar := container.NewBorder(nil, nil, nil, container.NewHBox(saveAs, rename, remove), m.selector)
	return stack(4, labeled("Preset", bar), status)
}
