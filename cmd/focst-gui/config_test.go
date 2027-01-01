package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

func copyCloudPreset(t *testing.T, p *settingsPanel, name string) {
	t.Helper()
	press(t, p.content, "Duplicate")
	entry, ok := p.window.Canvas().Focused().(*widget.Entry)
	if !ok {
		t.Fatal("missing copy name field")
	}
	entry.SetText(name)
	entry.OnSubmitted(name)
	if got := widgets[*settingSelect](p.content)[0].Selected; got != name {
		t.Fatalf("got %q after copying to %q", got, name)
	}
}

func TestCloudEditorCustomModelRoundTrip(t *testing.T) {
	p := guiFixture(t).Preferences()
	for _, tc := range []struct{ provider, service, id, level string }{
		{"OpenRouter", "openrouter", "deepseek/deepseek-v4.1-flash-1214", "none"},
		{"Google", "gemini", "gemini-experimental", modelDefault},
		{"OpenAI", "openai", "custom-version", "low"},
	} {
		sel := selection{Cloud: pipeline.CloudPresets()[0].Choice()}
		sel.Cloud.Model = "vendor/legacy"
		sel.save(p)
		sel = loadSelection(p)
		if sel.CloudName == "" {
			t.Fatal("unnamed model was not migrated")
		}
		panel := &settingsPanel{}
		a := &focstApp{config: AppConfig{Selection: sel, TargetLang: "ko"}}
		s := &a.config.Selection
		view := a.cloudEditor(panel)
		fields := widgets[*settingSelect](view)
		preset := fields[0]
		if slices.Contains(preset.Options, "Custom") {
			t.Fatal("retired slot still in menu")
		}
		fields[1].SetSelected(tc.provider)
		model := widgets[*settingEntry](view)[0]
		model.SetText(tc.id)
		fields[2].SetSelected(tc.level)
		model.OnSubmitted(model.Text)
		if s.Cloud.Provider != tc.service || s.Cloud.Model != tc.id || preset.Selected != sel.CloudName || s.CloudName != sel.CloudName {
			t.Fatal(s)
		}
		if saved := loadSelection(p); saved != *s {
			t.Fatal(saved)
		}
		preset.SetSelected("GPT-6 Luna")
		if s.Cloud.Model != "openai/gpt-6-luna" {
			t.Fatal(s)
		}

		saved := loadSelection(p)
		if saved.Cloud != s.Cloud || strings.Contains(p.String("TranslationSelection"), "\"Custom\"") {
			t.Fatal(saved)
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
	copyCloudPreset(t, p, "Cloud copy")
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
	alias := widgets[*settingEntry](p.content)[0]
	alias.SetText("demo-change")
	alias.FocusLost()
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
	s := selection{Profile: "My local profile", Cloud: pipeline.CloudPresets()[0].Choice()}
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
	save("Duplicate", "Sol fast")
	reasoning.SetSelected("low")
	limit.SetSelectedIndex(1)
	edit[1].SetText("4")
	edit[2].SetText("8192")
	save("Duplicate", "Second")
	reasoning.SetSelected("xhigh")
	edit[1].SetText("8")
	save("Rename", "Sol 정밀")
	want := s.Cloud
	want.Level, want.PresetLevel, want.PromptCPL, want.Concurrency, want.MaxTokens = "low", false, true, 4, 8192
	want2 := want
	want2.Level, want2.Concurrency = "xhigh", 8
	read := loadSelection(app.Preferences())
	if read.Cloud != want2 || read.CloudName != "Sol 정밀" || read.Profile != s.Profile {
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
	if err != nil || len(stored) != 1 || stored["Sol fast"] != want || a.config.Selection.Cloud != s.Cloud || a.config.Selection.CloudName != "" {
		t.Fatal(stored, err, a.config.Selection)
	}
}

func TestRetireMigratedCloudSlot(t *testing.T) {
	p := guiFixture(t).Preferences()
	p.SetString("Model", "gemini-4-carbon")
	old := legacyGoogleChoice(p)
	save := func(active cloudChoice, name string) {
		raw, err := json.Marshal(map[string]any{"Profile": "Gemma", "Local": true, "Cloud": active, "CloudName": name, "Custom": old})
		if err != nil {
			t.Fatal(err)
		}
		p.SetString("TranslationSelection", string(raw))
	}
	save(old, "")
	got := loadSelection(p)
	if got.Cloud != pipeline.CloudPresets()[0].Choice() || !got.Local || got.Profile != "Gemma" {
		t.Fatal(got)
	}
	if strings.Contains(p.String("TranslationSelection"), "\"Custom\"") || loadSelection(p) != got {
		t.Fatal("retired slot survived migration")
	}
	a := &focstApp{config: AppConfig{Selection: got}}
	items, err := a.quickItems()
	if err != nil || len(items) != len(pipeline.CloudPresets()) {
		t.Fatal(items, err)
	}
	edited := old
	edited.Concurrency = 3
	save(edited, "")
	got = loadSelection(p)
	if got.Cloud != edited || got.CloudName == "" || loadSelection(p) != got {
		t.Fatal(got)
	}
	saved, err := pipeline.LoadSavedPresets()
	if err != nil || len(saved) != 1 || saved[got.CloudName] != edited {
		t.Fatal(saved, err)
	}
	if err := saved.Change("", "Carbon", old); err != nil {
		t.Fatal(err)
	}
	save(old, "Carbon")
	if got := loadSelection(p); got.Cloud != old || got.CloudName != "Carbon" {
		t.Fatal(got)
	}
}

func TestNewCloudPresetDialog(t *testing.T) {
	app := guiFixture(t)
	w := app.NewWindow("Settings")
	w.Resize(fyne.NewSize(700, 620))
	panel := &settingsPanel{window: w}
	original := pipeline.CloudPresets()[2].Choice()
	original.Concurrency, original.PromptCPL = 2, true
	original.MaxTokens = 4567
	original.Overrides.Cleanup = "repair"
	saved := pipeline.SavedPresets{}
	if err := saved.Change("", "Original", original); err != nil {
		t.Fatal(err)
	}
	initial := selection{CloudName: "Original", Cloud: original}
	a := &focstApp{config: AppConfig{Selection: initial, TargetLang: "ko"}}
	view := a.cloudEditor(panel)
	w.SetContent(view)
	w.Show()
	preset := widgets[*settingSelect](view)[0]
	open := func() *widget.PopUp {
		t.Helper()
		press(t, view, "New preset")
		pop, ok := w.Canvas().Overlays().Top().(*widget.PopUp)
		if !ok {
			t.Fatal("no creation dialog")
		}
		return pop
	}
	press(t, open().Content, "Cancel")
	if a.config.Selection != initial || preset.Selected != "Original" {
		t.Fatal(a.config.Selection, preset.Selected)
	}
	for _, tc := range []struct{ route, service, model string }{
		{"OpenRouter", "openrouter", "vendor/model"},
		{"OpenAI", "openai", "gpt-6-luna"},
		{"Google", "gemini", "gemini-helium"},
	} {
		pop := open()
		form := widgets[*widget.Form](pop.Content)[0]
		name := form.Items[0].Widget.(*widget.Entry)
		route := form.Items[1].Widget.(*widget.Select)
		model := form.Items[2].Widget.(*widget.Entry)
		if name.Text != "" || route.Selected != "OpenRouter" || model.Text != "" {
			t.Fatal("inherited old values")
		}
		name.SetText("Original")
		if name.Validate() == nil {
			t.Fatal("duplicate accepted")
		}
		name.SetText(tc.route + " test")
		route.SetSelected(tc.route)
		if model.Validate() == nil {
			t.Fatal("missing model accepted")
		}
		model.SetText(tc.model)
		press(t, pop.Content, "Create")
		want := cloudChoice{Provider: tc.service, Model: tc.model, Concurrency: 7, MaxTokens: pipeline.DefaultCloudMaxTokens}
		got := loadSelection(app.Preferences())
		if got.Cloud != want || got.CloudName != name.Text || preset.Selected != name.Text {
			t.Fatal(got, preset.Selected)
		}
	}
	actual, err := pipeline.LoadSavedPresets()
	if err != nil || len(actual) != 4 || actual["Original"] != original {
		t.Fatal(actual, err)
	}
}

func TestLocalPresetLifecycle(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	press(t, p.content, "Local")
	picker := widgets[*settingSelect](p.content)[0]
	canvas := p.window.Canvas()
	overlay := func() fyne.CanvasObject {
		t.Helper()
		pop, ok := canvas.Overlays().Top().(*widget.PopUp)
		if !ok {
			t.Fatal("missing preset dialog")
		}
		return pop.Content
	}
	if picker.Selected != "" || len(picker.Options) != 0 || !picker.Disabled() {
		t.Fatal(picker.Options)
	}
	press(t, p.content, "New preset")
	pop := overlay()
	canvas.Focused().(*widget.Entry).SetText("Gemma")
	if modes := widgets[*settingSelect](pop); len(modes) != 1 || modes[0].Selected != localServerModes[0] {
		t.Fatal("expected only the server mode selector")
	}
	fields := widgets[*settingEntry](pop)
	path := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	press(t, pop, "Create")
	if canvas.Overlays().Top() == nil || a.config.Selection.Profile != "" {
		t.Fatal("accepted missing model path")
	}
	fields[0].SetText(path)
	fields[1].SetText("draft.gguf")
	press(t, pop, "Create")
	want := llamaserver.DefaultProfile()
	want.Launch.ModelPath = path
	want.Launch.MTP = true
	want.Launch.MTPPath = "draft.gguf"
	original := want
	check := func(name string, count int) {
		t.Helper()
		stored, err := llamaserver.LoadProfiles()
		sel := loadSelection(app.Preferences())
		if err != nil || len(stored) != count || !sel.Local || sel.Profile != name || picker.Selected != name || !reflect.DeepEqual(stored[name], want) {
			t.Fatal(stored, err, sel, picker.Selected)
		}
	}
	check("Gemma", 1)
	press(t, p.content, "New preset")
	press(t, overlay(), "Cancel")
	check("Gemma", 1)
	copyOrRename := func(action, name string) {
		t.Helper()
		press(t, p.content, action)
		e := canvas.Focused().(*widget.Entry)
		e.SetText(name)
		e.OnSubmitted(name)
	}
	copyOrRename("Duplicate", "Copy")
	check("Copy", 2)
	copyOrRename("Rename", "Renamed")
	check("Renamed", 2)
	fields = widgets[*settingEntry](p.content)
	fields[0].SetText("")
	fields[0].FocusLost()
	if p.flushFor("local") {
		t.Fatal("invalid alias committed")
	}
	check("Renamed", 2)
	fields[0].SetText("updated")
	fields[0].TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	want.Launch.ModelAlias = "updated"
	check("Renamed", 2)
	server := presetSection(t, p.content, "Server settings · Managed llama.cpp")
	for _, c := range widgets[*settingCheck](server.Detail) {
		if c.Text == "Use MTP" {
			c.SetChecked(false)
		}
	}
	want.Launch.MTP = false
	check("Renamed", 2)
	del := func() {
		press(t, p.content, "Delete")
		press(t, overlay(), "Delete")
	}
	del()
	want = original
	check("Gemma", 1)
	del()
	want = llamaserver.Profile{}
	check("", 0)
	if _, err := a.config.Selection.config(); err == nil {
		t.Fatal("last preset deletion allowed translation")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestNamedCloudOverrides(t *testing.T) {
	app := guiFixture(t)
	saved := pipeline.SavedPresets{}
	original := pipeline.CloudPresets()[0].Choice()
	for _, name := range []string{"First", "Second"} {
		if err := saved.Change("", name, original); err != nil {
			t.Fatal(err)
		}
	}
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	defer a.closeSettings(a.panel)
	view := a.panel.content
	picker := widgets[*settingSelect](view)[0]
	box := widgets[*widget.Accordion](view)[0]
	if !box.Visible() || !widgets[*settingSelect](box.Items[0].Detail)[0].Disabled() {
		t.Fatal("built-in advanced settings must be visible and read-only")
	}
	picker.SetSelected("First")
	if !box.Visible() {
		t.Fatal("missing custom overrides")
	}
	box.Open(0)
	detail := box.Items[0].Detail
	toggles := widgets[*settingSelect](detail)
	if toggles[0].Selected != "Use global (On)" {
		t.Fatal(toggles[0].Selected)
	}
	toggles[0].SetSelected("Off")
	toggles[1].SetSelected(cleanupOff)
	toggles[2].SetSelected("Off")
	toggles[3].SetSelected("Off")
	toggles[6].SetSelected("Off")
	ctx := widgets[*settingEntry](detail)[1]
	ctx.SetText("0")
	ctx.OnSubmitted("0")
	picker.SetSelected("Second")
	if box.Items[0].Title != "Advanced translation settings · Global defaults" || ctx.Text != "" {
		t.Fatal("overrides leaked to another preset")
	}
	picker.SetSelected("First")
	if box.Items[0].Title != "Advanced translation settings · 6 custom values" || ctx.Text != "0" {
		t.Fatal("overrides lost")
	}
	s := loadSelection(app.Preferences())
	cfg, err := s.config()
	if err != nil {
		t.Fatal(err)
	}
	a.config.CleanupMode = cleanupRepair
	a.config.SaveCleanupReport = true
	a.config.applyAdvanced(&cfg)
	if cfg.AutoGlossary || cfg.SentenceAwareChunks || !cfg.NoPreprocess || !cfg.NoLangPostprocess || cfg.ContextSize != 0 || cfg.DetectResidue || cfg.RepairResidue || cfg.AutoResidueReport {
		t.Fatal("cloud overrides not applied")
	}
	saved, err = pipeline.LoadSavedPresets()
	if err != nil || saved["Second"] != original || saved["First"] != s.Cloud {
		t.Fatal(saved, err)
	}
	press(t, detail, "Reset all to global")
	saved, err = pipeline.LoadSavedPresets()
	if err != nil || saved["First"] != original {
		t.Fatal(saved, err)
	}
	picker.SetSelected("GPT-6 Luna")
	if !box.Visible() || !ctx.Disabled() {
		t.Fatal("switching back to a built-in preset should lock the fields")
	}
}

func TestBuiltinCloudDuplicate(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	defer a.closeSettings(p)
	picker := widgets[*settingSelect](p.content)[0]
	box := widgets[*widget.Accordion](p.content)[0]
	box.Open(0)
	detail := box.Items[0].Detail
	checkControls := func(locked bool) {
		t.Helper()
		if picker.Disabled() || !box.Visible() || !box.Items[0].Open {
			t.Fatal("preset picker and advanced details must remain accessible")
		}
		for _, view := range []fyne.CanvasObject{p.content, detail} {
			for _, field := range widgets[*settingSelect](view) {
				if field != picker && (field.Disabled() != locked || field.Visible() == locked) {
					t.Fatalf("unexpected select state for %q, locked=%v", field.Selected, locked)
				}
			}
			for _, field := range widgets[*settingEntry](view) {
				if field.Disabled() != locked || field.Visible() == locked {
					t.Fatalf("unexpected entry state for %q, locked=%v", field.Text, locked)
				}
			}
		}
	}
	for _, builtin := range pipeline.CloudPresets() {
		picker.SetSelected(builtin.DisplayName)
		checkControls(true)
		press(t, p.content, "Duplicate")
		if entry := p.window.Canvas().Focused().(*widget.Entry); entry.Text != builtin.DisplayName+" Copy" {
			t.Fatal(entry.Text)
		}
		press(t, p.window.Canvas().Overlays().Top().(*widget.PopUp).Content, "Cancel")
		if a.config.Selection.Cloud != builtin.Choice() || picker.Selected != builtin.DisplayName {
			t.Fatal("cancel changed the built-in preset")
		}
		saved, err := pipeline.LoadSavedPresets()
		if err != nil || len(saved) != 0 {
			t.Fatal("cancel created a copy", err)
		}
	}
	sol := pipeline.CloudPresets()[0]
	picker.SetSelected(sol.DisplayName)
	copyCloudPreset(t, p, "Personal Sol")
	checkControls(false)
	if a.config.Selection.Cloud != sol.Choice() {
		t.Fatal("copy lost model settings")
	}
	widgets[*settingSelect](detail)[0].SetSelected("Off")
	widgets[*settingSelect](p.content)[2].SetSelected("low")
	picker.SetSelected(sol.DisplayName)
	checkControls(true)
	if a.config.Selection.Cloud != sol.Choice() || widgets[*settingSelect](detail)[0].Selected != "Use global (On)" {
		t.Fatal("edited the original")
	}
	picker.SetSelected("Personal Sol")
	checkControls(false)
	s := loadSelection(app.Preferences())
	cfg, err := s.config()
	if err != nil {
		t.Fatal(err)
	}
	a.config.applyAdvanced(&cfg)
	if s.CloudName != "Personal Sol" || cfg.AutoGlossary || cfg.ReasoningEffort != "low" || !a.config.CloudGlossary {
		t.Fatal("copy did not retain its own settings")
	}
}

func TestCloudPresetActionsAndGroups(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	defer a.closeSettings(p)
	picker := widgets[*settingSelect](p.content)[0]
	if len(picker.Options) != len(pipeline.CloudPresets()) {
		t.Fatal("creation action in selector", picker.Options)
	}
	original := picker.Selected
	copyCloudPreset(t, p, original+" Copy")
	advanced := translationOverrides(t, p.content)
	widgets[*settingSelect](advanced.Detail)[1].SetSelected(cleanupRepair)
	source := a.config.Selection.Cloud
	picker.SetSelected(original)
	press(t, p.content, "Duplicate")
	entry := p.window.Canvas().Focused().(*widget.Entry)
	if entry.Text != original+" Copy 2" {
		t.Fatal("name collision", entry.Text)
	}
	entry.SetText(original + " Copy")
	if entry.Validate() == nil {
		t.Fatal("duplicate name accepted")
	}
	press(t, p.window.Canvas().Overlays().Top().(*widget.PopUp).Content, "Cancel")
	picker.Tapped(nil)
	menu := p.window.Canvas().Focused().(*widget.PopUpMenu)
	menu.ActivatePrevious()
	menu.TriggerLast()
	if picker.Selected != original+" Copy" {
		t.Fatal("custom group not selectable", picker.Selected)
	}
	copyCloudPreset(t, p, "New preset…")
	if a.config.Selection.Cloud != source {
		t.Fatal("duplicate lost settings")
	}
	widgets[*settingSelect](advanced.Detail)[1].SetSelected(cleanupOff)
	saved, err := pipeline.LoadSavedPresets()
	if err != nil || saved[original+" Copy"] != source || saved["New preset…"].Overrides.Cleanup != "off" {
		t.Fatal("changed source", err)
	}
	picker.SetSelected(original)
	picker.SetSelected("New preset…")
	if p.window.Canvas().Overlays().Top() != nil || a.config.Selection.CloudName != "New preset…" {
		t.Fatal("preset name treated as an action")
	}
}
