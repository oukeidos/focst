package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/pipeline"
)

func widgets[T fyne.CanvasObject](o fyne.CanvasObject) []T {
	if t, ok := o.(T); ok {
		return []T{t}
	}
	var result []T
	switch v := o.(type) {
	case *fyne.Container:
		for _, child := range v.Objects {
			result = append(result, widgets[T](child)...)
		}
	case *container.Scroll:
		return widgets[T](v.Content)
	case *container.ThemeOverride:
		return widgets[T](v.Content)
	}
	return result
}

func press(t *testing.T, view fyne.CanvasObject, label string) {
	t.Helper()
	for _, b := range widgets[*widget.Button](view) {
		if b.Text == label && !b.Disabled() {
			b.OnTapped()
			return
		}
	}
	t.Fatalf("missing button %s", label)
}

func TestSavedJobActions(t *testing.T) {
	app := guiFixture(t)
	w := app.NewWindow("FoCST")
	w.Resize(mainWindowSize)
	a := newFocstApp(w)
	w.Show()
	path := filepath.Join(t.TempDir(), "saved.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	a.job = &jobView{log: path}
	a.display(StateCanceled)
	h := a.home
	if !h.fresh.Visible() || h.action.Text != "Resume" || h.fresh.Position().X+h.fresh.Size().Width > h.action.Position().X {
		t.Fatal("missing or overlapping saved job controls")
	}
	h.orbit.Tapped(nil)
	if a.state != StateCanceled {
		t.Fatal("result icon changed the job")
	}
	h.fresh.OnTapped()
	if a.state != StateIdle || a.job != nil || h.fresh.Visible() {
		t.Fatal("did not return to idle")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	a.display(StateCanceled)
	if h.fresh.Visible() || h.action.Text != "New translation" {
		t.Fatal("resume without a log")
	}
}

func TestPanelAutoSaveAndAdvanced(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	copyCloudPreset(t, p, "My preset")
	cloud := widgets[*settingSelect](p.content)
	cloud[3].SetSelectedIndex(1)
	p.selectPage("Languages")
	press(t, p.content, "Swap languages")
	if !strings.Contains(cloud[3].Selected, "Japanese") || a.config.SourceLang != "ko" {
		t.Fatal(cloud[3].Selected)
	}
	p.selectPage("Advanced")
	fields := widgets[*settingEntry](p.content)
	if !strings.Contains(fields[4].PlaceHolder, "3") {
		t.Fatal("missing automatic attempts")
	}
	for i, s := range []string{"80", "0", "81", "90", "4", "95"} {
		fields[i].SetText(s)
	}
	if p.flush() {
		t.Fatal("accepted inconsistent bounds")
	}
	fields[2].SetText("70")
	fields[4].SetText("bad")
	if p.flush() {
		t.Fatal("accepted invalid attempts")
	}
	fields[4].SetText("4")
	p.selectPage("Translation")
	cloud[1].SetSelected("OpenAI")
	p.selectPage("Advanced")
	if fields[5].Disabled() || fields[5].Text != "95" || !strings.Contains(fields[4].PlaceHolder, "3") {
		t.Fatal("direct provider options")
	}
	p.selectPage("Translation")
	cloud[1].SetSelected("OpenRouter")
	p.selectPage("Advanced")
	if fields[5].Disabled() || fields[5].Text != "95" {
		t.Fatal("timeout lost")
	}
	p.window.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyEscape})
	a.loadConfig()
	c := a.config
	if c.SourceLang != "ko" || c.TargetLang != "ja" || !c.Selection.Cloud.PromptCPL {
		t.Fatal(c)
	}
	for _, service := range []string{"openrouter", "local", "gemini", "openai"} {
		cfg := pipeline.Config{Provider: service}
		c.applyAdvanced(&cfg)
		if cfg.ChunkSize != 80 || cfg.ContextSize != 0 || !cfg.SentenceAwareChunks || cfg.MinChunkSize != 70 || cfg.MaxChunkSize != 90 || cfg.TranslationRetryAttempts != 4 {
			t.Fatal(c)
		}
		if cfg.TranslationTimeout != 95*time.Second {
			t.Fatal(cfg.TranslationTimeout)
		}
	}
	a.showSettingsWindow()
	p = a.panel
	p.selectPage("Advanced")
	checks := widgets[*settingCheck](p.content)
	for _, check := range checks {
		if check.Text == "Sentence-aware" {
			check.SetChecked(false)
		}
	}
	if !a.config.FixedChunks {
		t.Fatal("did not switch to fixed chunks")
	}
	press(t, p.content, "Reset defaults")
	if a.config.FixedChunks || a.config.ChunkSize != 100 || a.config.Attempts != 0 {
		t.Fatal("reset did not update settings")
	}
	p.window.Close()
	a.loadConfig()
	if a.config.ChunkSize != 100 {
		t.Fatal("reset did not persist")
	}
}

func TestNamesPreferences(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	if a.config.NamesProvider != "openrouter" {
		t.Fatal(a.config.NamesProvider)
	}
	app.Preferences().SetString("Model", "gemini-experimental")
	a.loadConfig()
	if a.config.NamesProvider != "openai" {
		t.Fatal(a.config.NamesProvider)
	}
	prior := a.config.Selection
	a.showSettingsWindow()
	defer a.currentSettingsWin.Close()
	p := a.panel
	p.selectPage("Names")
	view := p.pages["Names"]
	var provider *settingSelect
	for _, v := range widgets[*settingSelect](view) {
		if v.Selected == "OpenAI" {
			provider = v
		}
	}
	if provider == nil {
		t.Fatal("provider")
	}
	fields := widgets[*settingEntry](view)
	if !fields[0].Disabled() || fields[0].Text != metadata.DefaultOpenAINamesModel {
		t.Fatal("direct model")
	}
	provider.SetSelected("OpenRouter")
	fields[0].SetText("vendor/model")
	fields[1].SetText("11111")
	provider.SetSelected("OpenAI")
	provider.SetSelected("OpenRouter")

	a.loadConfig()
	if a.config.NamesProvider != "openrouter" || a.config.NamesModel != "vendor/model" || a.config.ExtractionMaxTokens != 11111 || a.config.Selection != prior {
		t.Fatal(a.config)
	}
}

type namesTransport func(*http.Request) (*http.Response, error)

func (f namesTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNamesRequests(t *testing.T) {
	for _, service := range []string{"openrouter", "openai"} {
		t.Run(service, func(t *testing.T) {
			expected := "vendor/model"
			if service == "openai" {
				expected = metadata.DefaultOpenAINamesModel
			}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Model      string
					Limit      int `json:"max_output_tokens"`
					Reasoning  struct{ Effort string }
					ToolChoice string `json:"tool_choice"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
				}
				if !strings.HasSuffix(r.URL.Path, "/responses") || r.Header.Get("Authorization") != "Bearer mock" || req.Model != expected || req.Limit != 11111 || req.Reasoning.Effort != "medium" || req.ToolChoice != "required" {
					t.Error(req, r.URL)
				}
				fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"characters\":[{\"ja\":\"ソラ\",\"ko\":\"소라\"}]}"}]},{"type":"web_search_call","status":"completed"}]}`)
			})
			server := httptest.NewServer(handler)
			defer server.Close()
			restore := httpclient.SetDefaultClientForTesting(&http.Client{Transport: namesTransport(func(r *http.Request) (*http.Response, error) {
				if service != "openai" || r.URL.Host != "api.openai.com" {
					t.Error("unexpected route")
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				return w.Result(), nil
			})})
			defer restore()
			req := extractionRequest{provider: service, model: "vendor/model", source: "ja", target: "ko", workType: "movie", title: "Sky", limit: 11111}
			m, err := req.extract(context.Background(), pipeline.Config{BaseURL: server.URL, APIKey: "mock"})
			if err != nil || m["ソラ"] != "소라" {
				t.Fatal(m, err)
			}
		})
	}
}

func TestNamesValidateRows(t *testing.T) {
	guiFixture(t)
	rows := []*nameRow{{field("a"), field("b")}, {field(" a "), field("c")}}
	if _, err := readNames(rows); err == nil {
		t.Fatal("duplicate")
	}
	rows[1].source.SetText("")
	if _, err := readNames(rows); err == nil {
		t.Fatal("empty")
	}
	rows[1].source.SetText("d")
	if m, err := readNames(rows); err != nil || m["d"] != "c" {
		t.Fatal(m, err)
	}
}

func TestSessionDictionaryAndLocalPreset(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	p.selectPage("Names")
	press(t, p.content, "Dictionary")
	press(t, p.content, "Add name")
	fields := widgets[*settingEntry](p.content)
	fields[0].SetText("ソラ")
	fields[1].SetText("소라")
	if !p.namesDirty || len(a.config.NamesMapping) > 0 {
		t.Fatal("unexpected active mapping during edit")
	}
	press(t, p.content, "Use for session")
	if p.namesDirty || a.config.NamesMapping["ソラ"] != "소라" {
		t.Fatal("session dictionary not active")
	}
	p.selectPage("Translation")
	press(t, p.content, "Local")
	press(t, p.content, "New preset")
	pop := p.window.Canvas().Overlays().Top().(*widget.PopUp)
	name := p.window.Canvas().Focused().(*widget.Entry)
	name.SetText("Test preset")
	widgets[*settingSelect](pop.Content)[0].SetSelected("External server")
	fields = widgets[*settingEntry](pop.Content)
	fields[2].SetText("http://localhost:9931/v1")
	fields[3].SetText("test-model")
	press(t, pop.Content, "Create")
	press(t, p.content, "Cloud")
	press(t, p.content, "Local")
	if a.config.Selection.Profile != "Test preset" || a.panel != p {
		t.Fatal("did not activate local preset")
	}
	widgets[*settingEntry](p.content)[0].SetText("changed-model")
	p.selectPage("Advanced")
	press(t, p.content, "Reset defaults")
	cfg, err := a.config.Selection.config()
	if err != nil || cfg.Provider != "local" || cfg.Model != "changed-model" || cfg.BaseURL != "http://localhost:9931/v1" || a.config.NamesMapping["ソラ"] != "소라" {
		t.Fatal(err, cfg.Provider, cfg.Model, cfg.BaseURL)
	}
}

func TestAutoSaveEntryAndEscape(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	copyCloudPreset(t, p, "My preset")
	canvas := p.window.Canvas()
	fields := widgets[*settingEntry](p.content)
	model, count := fields[0], fields[1]
	prior := a.config.Selection.Cloud
	canvas.Focus(model)
	model.SetText("vendor/new-model")
	if a.config.Selection.Cloud != prior {
		t.Fatal("stored partial ID")
	}
	canvas.Focus(count)
	if got := loadSelection(app.Preferences()).Cloud.Model; got != "vendor/new-model" {
		t.Fatal("focus loss did not commit model", got)
	}
	count.SetText("0")
	count.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if a.config.Selection.Cloud.Concurrency != prior.Concurrency || p.flush() {
		t.Fatal("stored invalid concurrency")
	}
	count.SetText("11")
	count.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if loadSelection(app.Preferences()).Cloud.Concurrency != 11 {
		t.Fatal("enter did not commit")
	}
	count.SetText("12")
	count.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if a.panel != nil || loadSelection(app.Preferences()).Cloud.Concurrency != 12 {
		t.Fatal("escape failed to save and close")
	}
}

func TestInvalidEntriesDoNotOverwriteOtherSettings(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.showSettingsWindow()
	p := a.panel
	defer p.window.Close()
	p.selectPage("Advanced")
	fields := widgets[*settingEntry](p.content)
	fields[0].SetText("201")
	fields[1].SetText("2")
	fields[4].SetText("x")
	for _, cb := range widgets[*settingCheck](p.content) {
		if cb.Text == "Preprocessing" {
			cb.SetChecked(false)
		}
	}
	if p.flush() {
		t.Fatal("invalid settings accepted")
	}
	a.loadConfig()
	if a.config.ChunkSize != 100 || a.config.ContextSize != 2 || a.config.Attempts != 0 || !a.config.NoPreprocess {
		t.Fatal(a.config)
	}
	a.closeSettings(p)
	if a.panel == nil || p.window.Canvas().Overlays().Top() == nil {
		t.Fatal("closed without warning")
	}
}

func TestAutoSaveLanguagesRefreshNames(t *testing.T) {
	app := guiFixture(t)
	a := newFocstApp(app.NewWindow("FoCST"))
	a.config.NamesMapping = map[string]string{"ソラ": "소라"}
	a.showSettingsWindow()
	p := a.panel
	defer p.window.Close()
	p.selectPage("Languages")
	press(t, p.content, "Swap languages")
	if app.Preferences().String("SourceLang") != "ko" || len(a.config.NamesMapping) != 0 {
		t.Fatal("language or dictionary not updated")
	}
	p.selectPage("Names")
	press(t, p.content, "Add name")
	p.selectPage("Languages")
	press(t, p.content, "Swap languages")
	if a.config.SourceLang != "ko" || !p.namesDirty {
		t.Fatal("lost dictionary draft")
	}
}
