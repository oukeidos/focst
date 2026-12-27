package main

import (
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
	if s.Local || s.Cloud != presetChoice(pipeline.CloudPresets()[0]) {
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
		panel := &settingsPanel{draft: AppConfig{Selection: loadSelection(p), TargetLang: "ko"}}
		s := &panel.draft.Selection
		view, apply := cloudEditor(panel)
		fields := widgets[*widget.Select](view)
		preset := fields[0]
		preset.SetSelected("Custom")
		fields[1].SetSelected(tc.provider)
		model := widgets[*widget.Entry](view)[0]
		model.SetText(tc.id)
		fields[2].SetSelected(tc.level)
		if err := apply(); err != nil {
			t.Fatal(err)
		}
		if s.Cloud.Provider != tc.service || s.Cloud.Model != tc.id || s.Cloud != s.Custom {
			t.Fatal(s)
		}
		original := s.Cloud
		preset.SetSelected("GPT-6 Luna")
		if err := apply(); err != nil || s.Cloud.Model != "openai/gpt-6-luna" {
			t.Fatal(s, err)
		}
		a := &focstApp{config: AppConfig{Selection: *s}}
		a.saveConfig()
		saved := loadSelection(p)
		if saved.Custom != original || saved.Cloud != s.Cloud {
			t.Fatal(saved)
		}
		preset.SetSelected("Custom")
		if err := apply(); err != nil || s.Cloud != original {
			t.Fatal(s, err)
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
