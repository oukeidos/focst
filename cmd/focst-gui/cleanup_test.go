package main

import (
	"github.com/oukeidos/focst/internal/pipeline"
	"testing"
)

func TestCleanupSettingsAndReport(t *testing.T) {
	app := guiFixture(t)
	w := app.NewWindow("FoCST")
	w.Resize(mainWindowSize)
	a := newFocstApp(w)
	w.Show()
	a.showSettingsWindow()
	p := a.panel
	p.selectPage("Advanced")
	choices := widgets[*settingSelect](p.content)
	if len(choices) != 2 || choices[0].Selected != cleanupDetect || choices[1].Selected != automaticScripts {
		t.Fatalf("cleanup defaults: %#v", choices)
	}
	mode, scripts := choices[0], choices[1]
	mode.SetSelected(cleanupRepair)
	scripts.SetSelected(customScripts)
	fields := widgets[*settingEntry](p.content)
	spec := fields[len(fields)-1]
	spec.SetText("xyz")
	if p.flush() {
		t.Fatal("accepted invalid writing system")
	}
	spec.SetText("Hiragana, Han")
	if !p.flush() {
		t.Fatal("valid script not accepted")
	}
	checks := widgets[*settingCheck](p.content)
	checks[len(checks)-1].SetChecked(true)
	var reload AppConfig
	reload.loadOptions(app.Preferences())
	cfg := pipeline.Config{OutputPath: "result.srt"}
	reload.applyAdvanced(&cfg)
	if !cfg.RepairResidue || !cfg.AutoResidueReport || cfg.ResidueScripts != "Hiragana, Han" || cfg.ResidueReportPath != "result.srt.cleanup.md" {
		t.Fatalf("%+v", reload)
	}
	mode.SetSelected(cleanupOff)
	if !scripts.Disabled() || !checks[len(checks)-1].Disabled() {
		t.Fatal("disabled state")
	}
	press(t, p.content, "Reset defaults")
	if a.config.CleanupMode != cleanupDetect || a.config.SaveCleanupReport || a.config.CleanupScripts != "auto" {
		t.Fatal("reset failed")
	}
	a.closeSettings(p)
	a.job = &jobView{output: "result.srt", cleanup: &pipeline.CleanupResult{Detected: 4, Fixed: 3}}
	a.display(StateSuccess)
	if !a.home.report.Visible() || a.home.report.Text != "4 detected · 3 fixed · 1 left  ›" {
		t.Fatal(a.home.report.Text)
	}
	if size := w.Content().MinSize(); size.Height > mainWindowSize.Height || size.Width > mainWindowSize.Width {
		t.Errorf("cleanup exceeds main window %v", size)
	}
	a.home.report.OnTapped()
	a.display(StateIdle)
	if a.home.report.Visible() {
		t.Fatal("old cleanup still visible")
	}
}
