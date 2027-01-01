package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// Fyne delivers key events to the focused control instead of the canvas.
// Let open menus and dialogs handle their own Escape key.
func forwardEscape(o fyne.CanvasObject, key *fyne.KeyEvent) bool {
	if key.Name != fyne.KeyEscape {
		return false
	}
	c := fyne.CurrentApp().Driver().CanvasForObject(o)
	if c == nil || c.Overlays().Top() != nil || c.OnTypedKey() == nil {
		return false
	}
	c.OnTypedKey()(key)
	return true
}

type settingEntry struct {
	widget.Entry
	commit func()
}

func field(value string) *settingEntry {
	e := &settingEntry{}
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip)
	e.ExtendBaseWidget(e)
	e.SetText(value)
	return e
}

func (e *settingEntry) TypedKey(key *fyne.KeyEvent) {
	if !forwardEscape(e, key) {
		e.Entry.TypedKey(key)
	}
}

func (e *settingEntry) FocusLost() {
	e.Entry.FocusLost()
	if e.commit != nil {
		e.commit()
	}
}

type settingSelect struct {
	widget.Select
	builtinCount int
}

func options(values []string, value string) *settingSelect {
	s := &settingSelect{}
	s.Options = values
	s.PlaceHolder = "Select…"
	s.ExtendBaseWidget(s)
	s.SetSelected(value)
	return s
}

func (s *settingSelect) Tapped(event *fyne.PointEvent) {
	if s.builtinCount == 0 {
		s.Select.Tapped(event)
	} else if !s.Disabled() {
		s.showPresetGroups()
	}
}

func (s *settingSelect) TypedKey(key *fyne.KeyEvent) {
	if s.builtinCount > 0 && !s.Disabled() {
		switch key.Name {
		case fyne.KeySpace, fyne.KeyDown, fyne.KeyUp:
			s.showPresetGroups()
			return
		}
	}
	if !forwardEscape(s, key) {
		s.Select.TypedKey(key)
	}
}

type settingCheck struct{ widget.Check }

func check(label string, changed func(bool)) *settingCheck {
	c := &settingCheck{}
	c.Text, c.OnChanged = label, changed
	c.ExtendBaseWidget(c)
	return c
}

func (c *settingCheck) TypedKey(key *fyne.KeyEvent) {
	if !forwardEscape(c, key) {
		c.Check.TypedKey(key)
	}
}

// Validate related fields together. An unfinished edit never replaces the
// last valid configuration or blocks unrelated settings from being saved.
type autoFields struct {
	scope   string
	dirty   bool
	message *widget.Label
	save    func() error
}

func (p *settingsPanel) auto(save func() error, fields ...*settingEntry) *autoFields {
	g := &autoFields{save: save, message: caption("")}
	g.message.Importance = widget.DangerImportance
	g.message.Hide()
	for _, e := range fields {
		changed := e.OnChanged
		e.OnChanged = func(text string) {
			g.dirty = true
			if changed != nil {
				changed(text)
			}
		}
		e.commit = func() { g.flush() }
		e.OnSubmitted = func(string) { g.flush() }
	}
	p.groups = append(p.groups, g)
	return g
}

func (g *autoFields) changed() {
	g.dirty = true
	g.flush()
}

func (g *autoFields) flush() bool {
	if !g.dirty {
		return true
	}
	if err := g.save(); err != nil {
		g.message.SetText("Not saved · " + err.Error())
		g.message.Show()
		return false
	}
	g.dirty = false
	g.message.Hide()
	return true
}

func (p *settingsPanel) flush() bool { return p.flushFor("") }

// A draft for a different service must not block an otherwise valid job.
func (p *settingsPanel) flushFor(scope string) bool {
	valid := !p.languageIncomplete
	for _, g := range p.groups {
		if scope != "" && g.scope != "" && scope != g.scope {
			continue
		}
		if !g.flush() {
			valid = false
		}
	}
	return valid
}
