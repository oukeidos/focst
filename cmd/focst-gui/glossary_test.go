package main

import (
	"testing"

	"fyne.io/fyne/v2/widget"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/pipeline"
)

func TestCloudGlossarySettings(t *testing.T) {
	app := guiFixture(t)
	w := app.NewWindow("FoCST")
	a := newFocstApp(w)
	w.Show()
	a.showSettingsWindow()
	p := a.panel
	p.selectPage("Advanced")
	checks := widgets[*settingCheck](p.content)
	auto, review := checks[0], checks[1]
	if auto.Text != "Automatic glossary" || !auto.Checked || review.Checked || review.Disabled() {
		t.Fatal("wrong defaults")
	}
	for _, provider := range []string{"gemini", "openai", "openrouter", "local"} {
		cfg := pipeline.Config{Provider: provider}
		a.config.applyAdvanced(&cfg)
		if cfg.AutoGlossary != (provider != "local") {
			t.Error(provider)
		}
	}
	local := checks[2]
	if local.Checked {
		t.Fatal("local glossary should default to off")
	}
	local.SetChecked(true)
	review.SetChecked(true)
	auto.SetChecked(false)
	var reload AppConfig
	reload.loadOptions(app.Preferences())
	if !review.Disabled() || reload.CloudGlossary || !reload.ReviewGlossary || !reload.LocalGlossary {
		t.Fatal("settings lost")
	}
	press(t, p.content, "Reset defaults")
	if !auto.Checked || local.Checked || review.Checked || review.Disabled() {
		t.Fatal("did not reset")
	}
	a.closeSettings(p)
}

func TestCloudGlossaryEditor(t *testing.T) {
	app := guiFixture(t)
	w := app.NewWindow("Review")
	entries := []glossary.Entry{{Source: "A", Rendering: "Alpha"}, {Source: "B", Rendering: "Beta"}}
	var got []glossary.Entry
	body := glossaryEditor(entries, func(rows []glossary.Entry) { got = rows }, func() { t.Error("unexpected cancel") })
	w.SetContent(body)
	w.Show()
	editor := widgets[*widget.Entry](body)[0]
	editor.SetText("Edited")
	list := widgets[*widget.List](body)[0]
	list.Select(1)
	press(t, body, "Exclude")
	press(t, body, "Restore")
	if editor.Text != "Beta" {
		t.Fatal("restore failed")
	}
	press(t, body, "Exclude")
	press(t, body, "Translate")
	if len(got) != 1 || got[0].Rendering != "Edited" || got[0].Source != "A" || entries[0].Rendering != "Alpha" {
		t.Fatal(got)
	}
	press(t, body, "Skip glossary")
	if got != nil {
		t.Fatal("skip")
	}
}
