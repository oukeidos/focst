package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/lang"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/srt"
)

func externalApp(t *testing.T, url string) *focstApp {
	t.Helper()
	app := guiFixture(t)
	profile := llamaserver.DefaultProfile()
	profile.Launch.Mode, profile.Launch.BaseURL, profile.Launch.ModelAlias = llamaserver.ModeExternal, url, "test"
	if err := llamaserver.SaveProfiles(llamaserver.Profiles{"Local": profile}); err != nil {
		t.Fatal(err)
	}
	s := loadSelection(app.Preferences())
	s.Local, s.Profile = true, "Local"
	s.save(app.Preferences())
	return newFocstApp(app.NewWindow("FoCST"))
}

func endpointField(t *testing.T, a *focstApp, url string) *settingEntry {
	t.Helper()
	a.showSettingsWindow()
	for _, field := range widgets[*settingEntry](presetSection(t, a.panel.content, "Server settings").Detail) {
		if field.Text == url {
			return field
		}
	}
	t.Fatal("missing server URL")
	return nil
}

func TestLocalPresetChangedInAnotherWindow(t *testing.T) {
	const first, second = "http://127.0.0.1:1234/v1", "http://127.0.0.1:2345/v1"
	a := externalApp(t, first)
	visible := endpointField(t, a, first)
	other := newFocstApp(fyne.CurrentApp().NewWindow("Other"))
	edit := endpointField(t, other, first)
	edit.SetText(second)
	edit.FocusLost()
	if visible.Text != first || !a.panel.flushFor("local") {
		t.Fatal("unexpected changes in the first window")
	}
	a.startTranslation(filepath.Join(t.TempDir(), "input.srt"))
	if a.job != nil || a.panel.window.Canvas().Overlays().Top() == nil {
		t.Fatal("started a job using a destination different from the one shown")
	}
	a.closeSettings(a.panel)
	endpointField(t, a, second)
	if cfg, err := a.config.Selection.config(); err != nil || cfg.BaseURL != second {
		t.Fatal("reopening Settings did not accept the reviewed server", err)
	}
}

func TestLocalProbeTracksSelectedEndpoint(t *testing.T) {
	const first, second = "http://127.0.0.1:1234/v1", "http://127.0.0.1:2345/v1"
	a := externalApp(t, first)
	edit := endpointField(t, a, first)
	started, release := make(chan struct{}), make(chan struct{})
	restore := httpclient.SetDefaultClientForTesting(&http.Client{Transport: namesTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == first+"/models" {
			close(started)
			<-release
		}
		w := httptest.NewRecorder()
		fmt.Fprint(w, `{"data":[{"id":"test"}]}`)
		return w.Result(), nil
	})})
	defer restore()
	connected := func() bool {
		for _, l := range widgets[*widget.Label](a.panel.content) {
			if l.Text == "Connected" {
				return true
			}
		}
		return false
	}
	press(t, a.panel.content, "Test connection")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("probe did not start")
	}
	edit.SetText(second)
	edit.FocusLost()
	close(release)
	a.workers.Wait()
	if connected() {
		t.Fatal("stale probe marked the new endpoint as connected")
	}
	press(t, a.panel.content, "Test connection")
	a.workers.Wait()
	if !connected() {
		t.Fatal("current probe was ignored")
	}
	edit.SetText("invalid")
	if connected() {
		t.Fatal("editing the server URL retained the previous status")
	}
}

func localSession(t *testing.T) (path, output string) {
	t.Helper()
	dir := t.TempDir()
	path, output = filepath.Join(dir, "job.json"), filepath.Join(dir, "out.srt")
	input := filepath.Join(dir, "in.srt")
	data := "1\n00:00:01,000 --> 00:00:02,000\n一\n\n2\n00:00:02,000 --> 00:00:03,000\n二\n\n3\n00:00:03,000 --> 00:00:04,000\n三\n"
	if err := os.WriteFile(input, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	segs, hash, err := srt.LoadSnapshot(input)
	if err != nil {
		t.Fatal(err)
	}
	log := &recovery.SessionLog{
		Provider: "local", Model: "test", InputPath: "in.srt", OutputPath: "out.srt",
		InputHash: hash, SegmentsChecksum: srt.SegmentsChecksumHex(segs),
		SourceLang: "ja", TargetLang: "ko", NoPreprocess: true, Status: "Partial Success",
		ChunkSize: 1, Concurrency: 1, MaxTokens: 512, TotalChunks: 3, FailedChunks: []int{1, 2},
		RequestSettings: &recovery.RequestSettings{SourceEcho: true, LocalSettings: "external", RetryAttempts: 1},
	}
	segs[0].Lines = []string{"하나"}
	if err := srt.Save(output, segs); err != nil {
		t.Fatal(err)
	}
	log.OutputHash, err = recovery.HashFileHex(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := recovery.SaveSessionLog(path, log); err != nil {
		t.Fatal(err)
	}
	return path, output
}

func TestLocalResumeChecksEditsBeforeAndAfterConfirmation(t *testing.T) {
	const first = "http://127.0.0.1:1234/v1"
	a := externalApp(t, first)
	path, _ := localSession(t)
	edit := endpointField(t, a, first)
	edit.SetText("invalid")
	a.startRepair(path)
	if a.window.Canvas().Overlays().Top() != nil || a.panel.window.Canvas().Overlays().Top() == nil {
		t.Fatal("invalid local preset was allowed to resume")
	}
	a.panel.window.Canvas().Overlays().Top().(*widget.PopUp).Hide()
	edit.SetText(first)
	a.startRepair(path)
	pop := a.window.Canvas().Overlays().Top().(*widget.PopUp)
	var message string
	for _, l := range widgets[*widget.Label](pop.Content) {
		message += l.Text
	}
	if !strings.Contains(message, first) {
		t.Fatal("resume confirmation did not identify the server", message)
	}
	edit.SetText("http://127.0.0.1:2345/v1")
	press(t, pop.Content, lang.L("Yes"))
	if a.job != nil || a.window.Canvas().Overlays().Top() == nil {
		t.Fatal("resumed despite a destination change during confirmation")
	}
}

func TestStopRepairAfterConcurrentOutputEdit(t *testing.T) {
	waiting := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"data":[{"id":"test"}]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "二") {
			fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"translations\":[{\"id\":2,\"source_text\":\"二\",\"text\":\"둘\"}]}"}}]}`)
			return
		}
		close(waiting)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	a := externalApp(t, server.URL+"/v1")
	path, output := localSession(t)
	a.startRepair(path)
	press(t, a.window.Canvas().Overlays().Top().(*widget.PopUp).Content, lang.L("Yes"))
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("translation did not start")
	}
	if err := os.WriteFile(output, []byte("external edit"), 0600); err != nil {
		a.cancelActive("test cleanup")
		a.workers.Wait()
		t.Fatal(err)
	}
	// The headless driver executes fyne.Do inline on the worker. Issue the
	// same cancellation without also updating widgets from the test thread.
	a.cancelActive("Stop & save")
	a.workers.Wait()
	if a.state != StateFailure || a.home.name.Text == "Progress saved" || !strings.Contains(a.job.problem, "output changed") {
		t.Fatal(a.state, a.home.name.Text, a.job.problem)
	}
	if len(a.job.done) != 1 || a.job.log != path || a.home.action.Text != "Resume" {
		t.Fatal("did not preserve the original retry state", a.job)
	}
	if a.job.output == "" || a.job.output == output || !strings.Contains(a.job.problem, "2 of 3") || !strings.Contains(a.job.problem, "1 of 3") {
		t.Fatal("subtitle copy and original progress must be distinguished", a.job)
	}
	if saved, err := srt.Load(a.job.output); err != nil || len(saved) != 3 || saved[1].Lines[0] != "둘" {
		t.Fatal("missing translated cue in subtitle copy", saved, err)
	}
}

func TestSaveErrorTakesPrecedenceOverStop(t *testing.T) {
	j := &jobView{}
	result := pipeline.TranslationResult{Status: pipeline.TranslationStatusPartialSuccess}
	if j.finish(result, errors.New("write failed"), true) != StateFailure || j.progressSaved {
		t.Fatal("failed partial write was hidden")
	}
	result.RecoveryLogPath = "saved.json"
	if j.finish(result, context.Canceled, true) != StateCanceled || !j.progressSaved || j.log != result.RecoveryLogPath {
		t.Fatal("confirmed recovery save lost")
	}
	result = pipeline.TranslationResult{Status: pipeline.TranslationStatusSuccess, OutputPath: "backup.srt"}
	if j.finish(result, errors.New("report failed"), false) != StateFailure || j.output != result.OutputPath || j.problem != "report failed" {
		t.Fatal("lost saved subtitle or supplementary error")
	}
}

func translationOverrides(t *testing.T, view fyne.CanvasObject) *widget.AccordionItem {
	t.Helper()
	return presetSection(t, view, "Advanced translation settings")
}

func presetSection(t *testing.T, view fyne.CanvasObject, title string) *widget.AccordionItem {
	t.Helper()
	for _, box := range widgets[*widget.Accordion](view) {
		if strings.HasPrefix(box.Items[0].Title, title) {
			return box.Items[0]
		}
	}
	t.Fatal("missing", title)
	return nil
}

func TestLocalPresetOverrides(t *testing.T) {
	a := externalApp(t, "http://127.0.0.1:1234/v1")
	a.showSettingsWindow()
	p := a.panel
	box := translationOverrides(t, p.content)
	selects := widgets[*settingSelect](box.Detail)
	fields := widgets[*settingEntry](box.Detail)
	if box.Open || box.Title != "Advanced translation settings · Global defaults" || selects[0].Selected != "Use global (Off)" || selects[1].Selected != "Use global (Detect only)" {
		t.Fatal(box.Title, selects[0].Selected, selects[1].Selected)
	}
	selects[1].SetSelected(cleanupRepair)
	selects[0].SetSelected("On")
	fields[1].SetText("0")
	fields[0].SetText("50")
	fields[2].SetText("60")
	if p.flush() {
		t.Fatal("accepted incompatible chunk bounds")
	}
	fields[2].SetText("40")
	fields[5].SetText("0")
	if !p.flush() || box.Title != "Advanced translation settings · 6 custom values" {
		t.Fatal(box.Title)
	}
	p.selectPage("Advanced")
	globals := widgets[*settingEntry](p.content)
	globals[4].SetText("6")
	globals[5].SetText("30")
	p.selectPage("Translation")
	if fields[4].PlaceHolder != "Use global (6)" || fields[5].Text != "0" {
		t.Fatal("global refresh changed preset")
	}
	a.closeSettings(p)
	saved, err := llamaserver.LoadProfiles()
	if err != nil || saved["Local"].Overrides.Cleanup != "repair" || a.config.CleanupMode != cleanupDetect || a.config.ContextSize != 5 {
		t.Fatal("preset changed global values", err)
	}
	a.loadConfig()
	a.showSettingsWindow()
	box = translationOverrides(t, a.panel.content)
	if box.Title != "Advanced translation settings · 6 custom values" || widgets[*settingSelect](box.Detail)[1].Selected != cleanupRepair {
		t.Fatal(box.Title)
	}
	a.config.CleanupMode = cleanupOff
	cfg, err := a.config.Selection.config()
	if err != nil {
		t.Fatal(err)
	}
	a.config.applyAdvanced(&cfg)
	if !cfg.DetectResidue || !cfg.RepairResidue || !cfg.AutoGlossary || cfg.ChunkSize != 50 || cfg.MinChunkSize != 40 || cfg.ContextSize != 0 || cfg.TranslationRetryAttempts != 6 || cfg.TranslationTimeout != 0 {
		t.Fatal("lost effective overrides")
	}
	press(t, box.Detail, "Reset all to global")
	cfg, err = a.config.Selection.config()
	if err != nil {
		t.Fatal(err)
	}
	a.config.applyAdvanced(&cfg)
	if box.Title != "Advanced translation settings · Global defaults" || cfg.AutoGlossary || cfg.RepairResidue || cfg.DetectResidue || cfg.ContextSize != 5 || cfg.TranslationTimeout != 30*time.Second {
		t.Fatal("reset did not restore global values")
	}
	a.closeSettings(a.panel)
}
