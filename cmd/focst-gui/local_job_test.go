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
	for _, field := range widgets[*settingEntry](a.panel.content) {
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

func TestLocalPresetResidueRepair(t *testing.T) {
	a := externalApp(t, "http://127.0.0.1:1234/v1")
	a.showSettingsWindow()
	var repair *settingCheck
	for _, c := range widgets[*settingCheck](a.panel.content) {
		if c.Text == "Repair detected text for this preset" {
			repair = c
		}
	}
	if repair == nil || repair.Checked {
		t.Fatal("local repair should be available and off by default")
	}
	repair.SetChecked(true)
	a.closeSettings(a.panel)
	saved, err := llamaserver.LoadProfiles()
	if err != nil || !saved["Local"].RepairResidue || a.config.CleanupMode != cleanupDetect {
		t.Fatal("repair must be saved only in the local preset", err)
	}
	a.showSettingsWindow()
	found := false
	for _, c := range widgets[*settingCheck](a.panel.content) {
		if c.Text == repair.Text {
			found = c.Checked
		}
	}
	if !found {
		t.Fatal("reopened preset lost its repair setting")
	}
	a.closeSettings(a.panel)
	cfg, err := a.config.Selection.config()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode                   string
		provider               string
		preset, detect, repair bool
	}{
		{cleanupDetect, pipeline.ProviderLocal, true, true, true},
		{cleanupDetect, pipeline.ProviderLocal, false, true, false},
		{cleanupDetect, pipeline.ProviderOpenRouter, false, true, false},
		{cleanupOff, pipeline.ProviderLocal, true, false, false},
		{cleanupRepair, pipeline.ProviderLocal, false, true, true},
		{cleanupRepair, pipeline.ProviderOpenRouter, false, true, true},
	} {
		c := a.config
		c.CleanupMode = tc.mode
		job := pipeline.Config{Provider: tc.provider}
		if tc.preset {
			job = cfg
		}
		c.applyAdvanced(&job)
		if job.RepairResidue != tc.repair || job.DetectResidue != tc.detect || job.ResidueScripts != "auto" {
			t.Errorf("%+v got detect=%t repair=%t scripts=%q", tc, job.DetectResidue, job.RepairResidue, job.ResidueScripts)
		}
	}
}
