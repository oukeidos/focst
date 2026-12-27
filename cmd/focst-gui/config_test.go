package main

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/translator"
)

func guiFixture(t *testing.T) fyne.App {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(key, dir)
	}
	app := test.NewApp()
	t.Cleanup(app.Quit)
	return app
}

func TestSelectionMigration(t *testing.T) {
	p := guiFixture(t).Preferences()
	s := loadSelection(p)
	if s.Local || s.Cloud != pipeline.CloudPresets()[0].Choice() {
		t.Fatal(s)
	}
	p.SetString("Model", "gemini-experimental")
	p.SetString("ThinkingLevel", "high")
	p.SetBool("PromptCPL", true)
	s = loadSelection(p)
	if s.Cloud.Provider != "gemini" || s.Cloud.Model != "gemini-experimental" || !s.Cloud.PromptCPL || s.Cloud.Level != "high" {
		t.Fatal(s)
	}
}

func TestCloudEditorCustomModelRoundTrip(t *testing.T) {
	p := guiFixture(t).Preferences()
	for _, tc := range []struct{ provider, service, id, level string }{
		{"OpenRouter", "openrouter", "deepseek/deepseek-v4.1-flash-1214", "none"},
		{"Google", "gemini", "gemini-experimental", modelDefault},
		{"OpenAI", "openai", "custom-version", "low"},
	} {
		panel := &settingsPanel{}
		a := &focstApp{config: AppConfig{Selection: loadSelection(p), TargetLang: "ko"}}
		s := &a.config.Selection
		view := a.cloudEditor(panel)
		fields := widgets[*settingSelect](view)
		preset := fields[0]
		preset.SetSelected("Custom")
		fields[1].SetSelected(tc.provider)
		model := widgets[*settingEntry](view)[0]
		model.SetText(tc.id)
		fields[2].SetSelected(tc.level)
		model.OnSubmitted(model.Text)
		if s.Cloud.Provider != tc.service || s.Cloud.Model != tc.id || s.Cloud != s.Custom {
			t.Fatal(s)
		}
		original := s.Cloud
		preset.SetSelected("GPT-6 Luna")
		if s.Cloud.Model != "openai/gpt-6-luna" {
			t.Fatal(s)
		}

		saved := loadSelection(p)
		if saved.Custom != original || saved.Cloud != s.Cloud {
			t.Fatal(saved)
		}
		preset.SetSelected("Custom")
		if s.Cloud != original {
			t.Fatal(s)
		}
	}
}

func TestLocalSelectionAndOrbit(t *testing.T) {
	app := guiFixture(t)
	p := llamaserver.DefaultProfile()
	p.Launch.Mode = llamaserver.ModeExternal
	p.Launch.ModelAlias = "my-model"
	if err := llamaserver.SaveProfiles(llamaserver.Profiles{"demo": p}); err != nil {
		t.Fatal(err)
	}
	a := newFocstApp(app.NewWindow("FoCST"))
	s := a.config.Selection
	s.Local, s.Profile = true, "demo"
	cfg, err := s.config()
	if err != nil || cfg.Model != "my-model" || cfg.Provider != "local" {
		t.Fatal(cfg, err)
	}
	called := false
	a.withKey(cfg.Provider, "test.srt", func(key string) {
		called = true
		if key != "" {
			t.Fatal(key)
		}
	})
	if !called || a.home.name.Visible() {
		t.Fatal("unexpected idle state")
	}
	j := &jobView{done: map[int]bool{}}
	for _, i := range []int{2, 0, 2} {
		j.observe(translator.TranslationProgress{ChunkIndex: i, TotalChunks: 3, State: translator.StateCompleted})
	}
	a.job = j
	a.display(StateProcessing)
	if len(j.done) != 2 || a.home.orbit.number.Text != "67" || a.home.anim == nil {
		t.Fatal("invalid progress")
	}
	a.display(StateCanceled)
	if a.home.anim != nil {
		t.Fatal("animation still running")
	}
}

func TestRouteDraftsAndProfilePreservation(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	profile := llamaserver.DefaultProfile()
	l := &profile.Launch
	l.Mode = llamaserver.ModeExternal
	l.Threads = 6
	l.CacheRAM = "2048"
	l.Host = "localhost"
	l.LogFile = "saved.log"
	if err := llamaserver.SaveProfiles(llamaserver.Profiles{"demo": profile}); err != nil {
		t.Fatal(err)
	}
	a.config.Selection.Profile = "demo"
	a.showSettingsWindow()
	p := a.panel
	fields := widgets[*settingEntry](p.content)
	fields[1].SetText("6")
	if !p.flushFor("cloud") || !loadSelection(app.Preferences()).Cloud.PresetLevel {
		t.Fatal("lost preset level origin")
	}
	fields[0].SetText("vendor/example")
	if !p.flushFor("cloud") || a.config.Selection.Cloud.Level != "" {
		t.Fatal(a.config.Selection)
	}
	widgets[*settingSelect](p.content)[2].SetSelected("low")
	fields[0].SetText("vendor/other")
	if !p.flushFor("cloud") || a.config.Selection.Cloud.Level != "low" {
		t.Fatal("lost explicit effort")
	}
	fields[1].SetText("0")
	press(t, p.content, "Local")
	if !p.flushFor("local") || p.flushFor("cloud") {
		t.Fatal("hidden cloud validation")
	}
	widgets[*settingEntry](p.content)[1].SetText("demo-change")
	press(t, p.content, "Save profile")
	profiles, err := llamaserver.LoadProfiles()
	got := profiles["demo"].Launch
	if err != nil || got.ModelAlias != "demo-change" || got.Threads != 6 || got.CacheRAM != l.CacheRAM || got.Host != l.Host || got.LogFile != l.LogFile {
		t.Fatal(got, err)
	}
}

func TestNamedCloudPresets(t *testing.T) {
	app := guiFixture(t)
	w := app.NewWindow("Settings")
	w.Resize(fyne.NewSize(640, 600))
	p := &settingsPanel{window: w}
	scratch := cloudChoice{Provider: "gemini", Model: "gemini-helium", Level: "low", Concurrency: 3, MaxTokens: 4000}
	s := selection{Profile: "My local profile", Cloud: pipeline.CloudPresets()[0].Choice(), Custom: scratch}
	a := &focstApp{config: AppConfig{Selection: s, TargetLang: "ko"}}
	view := a.cloudEditor(p)
	w.SetContent(view)
	w.Show()
	fields := widgets[*settingSelect](view)
	preset, reasoning, limit := fields[0], fields[2], fields[3]
	edit := widgets[*settingEntry](view)
	save := func(action, name string) {
		t.Helper()
		press(t, view, action)
		entry, ok := w.Canvas().Focused().(*widget.Entry)
		if !ok {
			t.Fatal("missing name field")
		}
		entry.SetText(name)
		entry.OnSubmitted(name)
		if preset.Selected != name || a.config.Selection.CloudName != name {
			t.Fatal(preset.Selected, a.config.Selection)
		}
	}
	save("Save as…", "Sol fast")
	reasoning.SetSelected("low")
	limit.SetSelectedIndex(1)
	edit[1].SetText("4")
	edit[2].SetText("8192")
	save("Save as…", "Second")
	reasoning.SetSelected("xhigh")
	edit[1].SetText("8")
	save("Rename", "Sol 정밀")
	want := s.Cloud
	want.Level, want.PresetLevel, want.PromptCPL, want.Concurrency, want.MaxTokens = "low", false, true, 4, 8192
	want2 := want
	want2.Level, want2.Concurrency = "xhigh", 8
	read := loadSelection(app.Preferences())
	if read.Cloud != want2 || read.CloudName != "Sol 정밀" || read.Custom != scratch || read.Profile != s.Profile {
		t.Fatal(read)
	}
	edit[1].SetText("0")
	if p.flush() {
		t.Fatal("invalid edit accepted")
	}
	preset.SetSelected("Sol fast")
	if a.config.Selection.Cloud != want || !p.flush() {
		t.Fatal(a.config.Selection)
	}
	preset.SetSelected("GPT-6 Luna")
	if a.config.Selection.CloudName != "" {
		t.Fatal(a.config.Selection)
	}
	items, err := a.quickItems()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if strings.HasPrefix(item.Label, "Sol 정밀 · ") {
			item.Action()
		}
	}
	if a.config.Selection != read || !strings.Contains(a.routeLabel(), "Sol 정밀") {
		t.Fatal(a.config.Selection, a.routeLabel())
	}
	view = a.cloudEditor(p)
	press(t, view, "Delete")
	press(t, w.Canvas().Overlays().Top().(*widget.PopUp).Content, "Delete")
	stored, err := pipeline.LoadSavedPresets()
	if err != nil || len(stored) != 1 || stored["Sol fast"] != want || a.config.Selection.Cloud != scratch || a.config.Selection.CloudName != "" {
		t.Fatal(stored, err, a.config.Selection)
	}
}
