package main

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/residue"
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
	picker := func() fyne.CanvasObject {
		t.Helper()
		popup, ok := p.window.Canvas().Overlays().Top().(*widget.PopUp)
		if !ok {
			t.Fatal("missing writing systems picker")
		}
		return popup.Content
	}
	press(t, picker(), "Done")
	if !p.flush() || scripts.Selected != automaticScripts || a.config.CleanupScripts != residue.AutoScripts {
		t.Fatal("empty picker changed automatic settings")
	}
	scripts.SetSelected(customScripts)
	search := widgets[*widget.Entry](picker())[0]
	list := widgets[*widget.List](picker())[0]
	if list.Length() != len(residue.SupportedScripts())+1 {
		t.Fatal("expected header and full script list")
	}
	list.ScrollToBottom()
	search.SetText("123")
	if list.Length() != 0 {
		t.Fatal("expected no results for numbers")
	}
	search.SetText("hira")
	list.Select(0)
	if app.Preferences().String("CleanupScripts") != "Hiragana" {
		t.Fatal("selection did not save immediately")
	}
	search.SetText("東京タワー")
	if list.Length() != 2 {
		t.Fatalf("unexpected number of results: %d", list.Length())
	}
	list.Select(0)
	list.Select(1)
	press(t, picker(), "Done")
	if scripts.Selected != customScripts || a.config.CleanupScripts != "Hiragana, Han, Katakana" {
		t.Fatal(a.config.CleanupScripts)
	}
	press(t, p.content, "Katakana  ×")
	press(t, p.content, "Add writing systems")
	list = widgets[*widget.List](picker())[0]
	list.Select(1)
	list.Select(1)
	press(t, picker(), "Done")
	if a.config.CleanupScripts != "Hiragana, Han" {
		t.Fatal("empty selection lost previous settings")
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

func TestWritingSystemSearchAndExamples(t *testing.T) {
	catalog, _, err := residue.ParseScriptList(strings.Join(residue.SupportedScripts(), ","))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range catalog {
		sample := scriptSample(s.Name, func(rune) bool { return true })
		if sample == "" {
			t.Errorf("no sample for %s", s.Name)
		}
		for _, r := range sample {
			if r != ' ' && r != '◌' && !unicode.Is(s.Table, r) {
				t.Errorf("%s sample includes %U", s.Name, r)
			}
		}
	}
	for query, want := range map[string][]string{
		" HIRA ": {"Hiragana"}, "old-italic": {"Old_Italic"},
		"リエ": {"Katakana"}, "ﾘｴ": {"Katakana"}, "丸": {"Han"},
		"こんにちは": {"Hiragana"}, "東京タワー": {"Han", "Katakana"},
		"Привет": {"Cyrillic"}, "가나다": {"Hangul"}, "123": nil, "⠁": {"Braille"},
	} {
		if got := matchingScripts(query, catalog); !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
		}
	}
}

func TestWritingSystemChipsFromPreferences(t *testing.T) {
	app := guiFixture(t)
	app.Preferences().SetString("CleanupScripts", "old-italic, hAN, Han")
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	p.selectPage("Advanced")
	scripts := widgets[*settingSelect](p.content)[1]
	if scripts.Selected != customScripts {
		t.Fatal("saved custom scripts missing")
	}
	press(t, p.content, "Old Italic  ×")
	if a.config.CleanupScripts != "Han" {
		t.Fatal("wrong chip removed")
	}
	press(t, p.content, "Han  ×")
	if scripts.Selected != automaticScripts || app.Preferences().String("CleanupScripts") != "auto" {
		t.Fatal("last chip did not restore automatic selection")
	}
}

func TestScriptSampleFontCoverage(t *testing.T) {
	for _, tc := range []struct{ name, glyphs, want string }{
		{"Hiragana", "あいう", "あ い う"},
		{"Hiragana", "いう", "い う"},
		{"Hiragana", "かきく", "か き く"},
		{"Hiragana", "ABC", ""},
		{"Inherited", "◌", ""},
		{"Inherited", "◌\u0301", "◌\u0301"},
		{"Braille", "⠿", "⠿"},
		{"Kawi", "", ""},
		{"Kawi", "\U00011F04", "\U00011F04"},
	} {
		got := scriptSample(tc.name, func(r rune) bool { return strings.ContainsRune(tc.glyphs, r) })
		if got != tc.want {
			t.Errorf("%s with %q: got %q, want %q", tc.name, tc.glyphs, got, tc.want)
		}
	}
}
