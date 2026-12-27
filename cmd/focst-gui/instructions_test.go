package main

import (
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/userconfig"
)

func TestInstructionEditor(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	p.selectPage("Instructions")
	picker := widgets[*settingSelect](p.content)[0]
	editor := widgets[*settingEntry](p.content)[0]
	enabled := widgets[*settingCheck](p.content)[0]
	if enabled.Checked || editor.Text != "" || !editor.MultiLine || picker.Selected != "" || !slices.Equal(picker.Options, []string{"New preset…"}) {
		t.Fatal("expected empty initial state")
	}
	canvas := p.window.Canvas()
	submit := func(name string) {
		t.Helper()
		e := canvas.Focused().(*widget.Entry)
		e.SetText(name)
		e.OnSubmitted(name)
		if picker.Selected != name {
			t.Fatalf("selection %q, want %q", picker.Selected, name)
		}
	}
	const draft = "첫째 줄\nSecond line 👋"
	editor.SetText(draft)
	editor.FocusLost()
	if a.config.Instructions.Active() != "" || a.home.name.Visible() {
		t.Fatal("disabled text active")
	}
	enabled.SetChecked(true)
	if a.config.Instructions.Active() != draft || !a.home.name.Visible() {
		t.Fatal("missing draft")
	}
	press(t, p.content, "Save as…")
	submit("영화")
	editor.SetText("영화 대사")
	picker.SetSelected("New preset…")
	submit("Docs")
	if editor.Text != "" || a.home.name.Visible() {
		t.Fatal("new preset copied old instructions")
	}
	editor.SetText("Formal")
	press(t, p.content, "Rename")
	submit("News")
	p.selectPage("Translation")
	press(t, p.content, "Local")
	p.selectPage("Instructions")
	if a.config.Instructions.Active() != "Formal" || !strings.Contains(a.home.name.Text, "News") {
		t.Fatal("model change lost instructions")
	}
	picker.SetSelected("Free text")
	if picker.Selected != "" || editor.Text != draft {
		t.Fatal("lost draft", picker.Selected, editor.Text)
	}
	picker.SetSelected("영화")
	if editor.Text != "영화 대사" {
		t.Fatal(editor.Text)
	}
	press(t, p.content, "Delete")
	press(t, canvas.Overlays().Top().(*widget.PopUp).Content, "Delete")
	s, err := userconfig.LoadInstructions()
	if err != nil || enabled.Checked || s.Active() != "" || s.Selected != "" || s.Draft != draft || len(s.Presets) != 1 || s.Presets["News"] != "Formal" {
		t.Fatal(s, err)
	}
	picker.SetSelected("News")
	enabled.SetChecked(true)
	p.selectPage("Languages")
	a.loadConfig()
	if a.config.Instructions.Active() != "Formal" {
		t.Fatal("lost instructions on reload")
	}
}
