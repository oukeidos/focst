package main

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Read-only values use normal text contrast instead of faded disabled controls.
type presetFields []func(bool)

func (fields *presetFields) field(label string, input interface {
	fyne.CanvasObject
	fyne.Disableable
}, value func() string) fyne.CanvasObject {
	text := caption("")
	*fields = append(*fields, func(readOnly bool) {
		if readOnly {
			input.Disable()
			input.Hide()
			text.SetText(value())
			text.Show()
		} else {
			text.Hide()
			input.Enable()
			input.Show()
		}
	})
	return labeled(label, container.NewStack(input, text))
}

func (fields presetFields) refresh(readOnly bool) {
	for _, refresh := range fields {
		refresh(readOnly)
	}
}

type presetStore[T any] interface {
	Names() []string
	CheckName(name, replacing string) error
	Change(from, to string, value T) error
}

// Both editors use the same selection and save rules. Only creation needs
// provider-specific fields. A cancelled dialog never changes the active preset.
type presetMenu[T any] struct {
	window     fyne.Window
	kind       string
	store      presetStore[T]
	loadErr    error
	builtins   []string
	group      *autoFields
	current    func() T
	pick       func(string)
	create     func(*widget.Entry, func(string, T))
	selector   *settingSelect
	label      string
	allowDraft bool
}

func (m *presetMenu[T]) options() []string {
	values := append(slices.Clone(m.builtins), m.store.Names()...)
	if m.allowDraft && len(values) > 0 {
		values = append([]string{"Free text"}, values...)
	}
	return values
}

// Keep headings out of the list of selectable names, including when using
// arrow keys or when a user names a preset after a menu action.
func (s *settingSelect) showPresetGroups() {
	menu := fyne.NewMenu("")
	headings := map[int]string{}
	group := func(title string, names []string) {
		if len(names) == 0 {
			return
		}
		if len(menu.Items) > 0 {
			menu.Items = append(menu.Items, fyne.NewMenuItemSeparator())
		}
		headings[len(menu.Items)] = title
		menu.Items = append(menu.Items, fyne.NewMenuItemSeparator())
		for _, name := range names {
			item := fyne.NewMenuItem(name, func() { s.SetSelected(name) })
			item.Checked = name == s.Selected
			menu.Items = append(menu.Items, item)
		}
	}
	group("Built-in", s.Options[:s.builtinCount])
	group("Custom", s.Options[s.builtinCount:])
	c := fyne.CurrentApp().Driver().CanvasForObject(s)
	pop := widget.NewPopUpMenu(menu, c)
	// Plain labels remain legible and do not receive keyboard focus.
	for i, title := range headings {
		pop.Items[i] = inset(0, 0, 8, 0, bold(title))
	}
	pop.Resize(fyne.NewSize(s.Size().Width, pop.MinSize().Height))
	pop.ShowAtRelativePosition(fyne.NewPos(0, s.Size().Height), s)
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

func availablePresetName[T any](store presetStore[T], base string) string {
	// Try at most one more candidate than there are names. Other validation
	// errors (such as a malformed legacy name) belong in the name field.
	count := len(store.Names())
	name := base
	for i := 2; i <= count+1 && store.CheckName(name, "") != nil; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}

func (m *presetMenu[T]) duplicate() {
	if !m.group.flush() {
		return
	}
	source := m.label
	if source == "" && m.allowDraft {
		source = "Free text"
	}
	if source == "" {
		return
	}
	entry := m.nameField("")
	entry.SetText(availablePresetName(m.store, source+" Copy"))
	m.showNameDialog("Duplicate preset", "Duplicate", "", entry,
		widget.NewFormItem("Source", caption(source)))
}

func (m *presetMenu[T]) showNameDialog(title, action, from string, entry *widget.Entry, items ...*widget.FormItem) {
	value := m.current()
	items = append(items, widget.NewFormItem("Name", entry))
	d := dialog.NewForm(title, action, "Cancel", items, func(ok bool) {
		if name := strings.TrimSpace(entry.Text); ok && name != "" && name != from {
			m.change(from, name, value)
		}
	}, m.window)
	entry.OnSubmitted = func(string) { d.Submit() }
	d.Resize(fyne.NewSize(min(520, m.window.Canvas().Size().Width-32), d.MinSize().Height))
	d.Show()
	m.window.Canvas().Focus(entry)
}

func (m *presetMenu[T]) build(initial string) fyne.CanvasObject {
	m.selector = options(m.options(), "")
	m.selector.builtinCount = len(m.builtins)
	m.selector.PlaceHolder = "Select preset"
	if m.allowDraft {
		m.selector.PlaceHolder = "Free text"
	}
	create := widget.NewButtonWithIcon("New preset", theme.ContentAddIcon(), func() {
		if m.group.flush() {
			m.create(m.nameField(""), func(name string, value T) { m.change("", name, value) })
		}
	})
	duplicate := widget.NewButtonWithIcon("Duplicate", theme.ContentCopyIcon(), m.duplicate)
	rename := widget.NewButton("Rename", func() {
		if m.group.flush() {
			m.showNameDialog("Rename preset", "Rename", m.label, m.nameField(m.label))
		}
	})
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
	remove.Importance = widget.LowImportance
	bar := container.NewHBox(create, duplicate, layout.NewSpacer(), rename, remove)
	status := caption("")
	update := func() {
		builtin := slices.Contains(m.builtins, m.label)
		editable := m.label != "" && !builtin && m.loadErr == nil
		if editable {
			rename.Show()
			remove.Show()
		} else {
			rename.Hide()
			remove.Hide()
		}
		if m.loadErr != nil || (m.label == "" && !m.allowDraft) {
			duplicate.Disable()
		} else {
			duplicate.Enable()
		}
		if len(m.selector.Options) == 0 {
			m.selector.Disable()
		} else {
			m.selector.Enable()
		}
		status.Show()
		switch {
		case m.loadErr != nil:
			create.Disable()
			status.SetText(m.loadErr.Error())
			status.Importance = widget.DangerImportance
		case builtin:
			status.SetText("Built-in preset · Read-only. Choose Duplicate to customize a copy.")
		case editable:
			status.SetText("Changes save automatically to this preset.")
		default:
			status.Hide()
		}
		bar.Refresh()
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
		m.label = label
		m.pick(label)
		update()
	}
	return stack(4, labeled("Preset", m.selector), bar, status)
}
