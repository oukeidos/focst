package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/translation"
	"github.com/oukeidos/focst/internal/userconfig"
)

func isolateCLI(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(name, dir)
	}
	t.Setenv("OPENROUTER_ENV_FILE", "")
	return dir
}

func mustCLI(t *testing.T, args ...string) string {
	t.Helper()
	out, err := executeCommand(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

func TestModeSelection(t *testing.T) {
	isolateCLI(t)
	if !strings.Contains(mustCLI(t, "config", "show"), "Effective mode: gemini") {
		t.Fatal("fresh default")
	}
	mustCLI(t, "config", "set", "mode", "local")
	mustCLI(t, "config", "set", "model", "local-saved")
	mustCLI(t, "config", "set", "model", "cloud-saved", "--mode", "openrouter")
	mustCLI(t, "config", "set", "reasoning-effort", "high", "--mode", "openrouter")
	for _, tc := range []struct {
		args                []string
		mode, model, effort string
	}{
		{nil, "local", "local-saved", ""},
		{[]string{"--mode", "openrouter"}, "openrouter", "cloud-saved", "high"},
		{[]string{"--mode", "openrouter", "--model", "one-time", "--reasoning-effort="}, "openrouter", "one-time", ""},
		{[]string{"--mode", "gemini"}, "gemini", "gemini-4-hydrogen", ""},
	} {
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		if err := cmd.ParseFlags(tc.args); err != nil {
			t.Fatal(err)
		}
		cfg, err := modeSettings(cmd, &opts.modeOptions, "")
		if err != nil || cfg.Provider != tc.mode || cfg.Model != tc.model || cfg.OpenRouterReasoningEffort != tc.effort {
			t.Fatalf("unexpected settings for %v: %+v %v", tc.args, cfg, err)
		}
	}
	mustCLI(t, "config", "unset", "mode")
	cfg, _, err := userconfig.LoadDefault()
	if err != nil || cfg.Mode != "" || cfg.Local.Model != "local-saved" || cfg.OpenRouter.Model != "cloud-saved" {
		t.Fatal(cfg, err)
	}
}

func TestRejectOptionsBeforeAuth(t *testing.T) {
	dir := isolateCLI(t)
	stubs, restore := withKeyStubs(t, false, "", "", "")
	defer restore()
	for _, tc := range [][]string{
		{"--thinking-level", "none"}, {"--model", "gemini-4-carbon", "--thinking-level", "xhigh"},
		{"--mode", "local", "--thinking-level", "low"}, {"--mode", "openrouter", "--thinking-level", "high"},
		{"--mode="}, {"--mode", "typo"}, {"--auto-glossary"}, {"--llama-server-mode", "start"}, {"--mode", "local", "--source-echo"}, {"--mode", "openrouter", "--no-prompt-cpl"}, {"--mode", "local", "--reasoning-effort", "high"}, {"--mode", "local", "--env-only"}, {"--post-polish"}, {"--auto-phrase-anchors"},
	} {
		for _, prefix := range [][]string{nil, {"translate"}} {
			args := append(prefix, "in.srt", filepath.Join(dir, "out.srt"))
			if _, err := executeCommand(t, append(args, tc...)...); err == nil {
				t.Fatalf("accepted %v", tc)
			}
		}
	}
	if stubs.keyCalls != 0 || stubs.envCalls != 0 {
		t.Fatal("queried credentials")
	}
	for _, sub := range []string{"--help", "translate", "completion"} {
		args := []string{sub}
		if sub == "translate" {
			args = append(args, "--help")
		} else if sub == "completion" {
			args = append(args, "bash")
		}
		out := mustCLI(t, args...)
		if strings.Contains(out, "phrase-anchors") || strings.Contains(out, "post-polish") {
			t.Fatal("removed feature exposed")
		}
	}
}

type mockAPITransport func(*http.Request) (*http.Response, error)

func (f mockAPITransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNamesOpenAIModel(t *testing.T) {
	dir := isolateCLI(t)
	t.Setenv("OPENAI_API_KEY", "test-key")
	defer httpclient.SetDefaultClientForTesting(&http.Client{Transport: mockAPITransport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			Model string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		if r.URL.Path != "/v1/responses" || req.Model != "gpt-6.2-sol" {
			t.Errorf("unexpected names request: %s %s", r.URL.Path, req.Model)
		}
		payload := `{"status":"completed","output":[{"type":"web_search_call","status":"completed"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"characters\":[{\"ja\":\"花\",\"ko\":\"하나\"}]}"}]}]}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})})()
	mustCLI(t, "names", filepath.Join(dir, "names.json"), "--title", "Example", "--env-only")
}

func TestOpenRouterNamesModelSelection(t *testing.T) {
	var saved userconfig.Config
	check := func(forNames bool, want string, args ...string) {
		t.Helper()
		cmd := newNamesCmd()
		var opts modeOptions
		cmd.ResetFlags()
		addProviderFlags(cmd, &opts)
		if err := cmd.ParseFlags(args); err != nil {
			t.Fatal(err)
		}
		cfg, err := resolveCloudSettings(cmd, &opts, forNames, saved)
		if err != nil || cfg.Model != want {
			t.Fatalf("model = %q, want %q, err = %v", cfg.Model, want, err)
		}
	}
	check(false, "openai/gpt-5.6-sol")
	check(true, "openai/gpt-6.2-sol")
	saved.OpenRouter.Model = "custom/translation"
	check(true, "openai/gpt-6.2-sol")
	saved.OpenRouter.NamesModel = "custom/names"
	check(true, "custom/names")
	check(true, "custom/override", "--model", "custom/override")
	check(false, "custom/translation")
}

func TestCLIGeminiDefaultAndOverride(t *testing.T) {
	dir := isolateCLI(t)
	t.Setenv("GEMINI_API_KEY", "test-key")
	input := filepath.Join(dir, "in.srt")
	if err := os.WriteFile(input, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\nworld\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	cases := []struct {
		model, level string
	}{
		{"gemini-4-hydrogen", ""},
		{"gemini-4-hydrogen", "LOW"},
		{"gemini-custom-saved", "MEDIUM"},
		{"gemini-helium", "XHIGH"},
		{"gemini-custom-saved", ""},
		{"gemini-helium", "MINIMAL"},
		{"gemini-custom-saved", "HIGH"},
		{"gemini-helium", ""},
	}
	defer httpclient.SetDefaultClientForTesting(&http.Client{Transport: mockAPITransport(func(r *http.Request) (*http.Response, error) {
		i := int(calls.Add(1)) - 1
		if i >= len(cases) || !strings.HasSuffix(r.URL.Path, "/models/"+cases[i].model+":generateContent") {
			return nil, fmt.Errorf("unexpected model %s", r.URL.Path)
		}
		var body struct {
			Contents         []struct{ Parts []struct{ Text string } }
			GenerationConfig map[string]json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		if _, ok := body.GenerationConfig["temperature"]; ok {
			t.Errorf("unexpected temperature for %s", cases[i].model)
		}
		raw, sent := body.GenerationConfig["thinkingConfig"]
		var thinking struct{ ThinkingLevel string }
		if sent {
			if err := json.Unmarshal(raw, &thinking); err != nil {
				return nil, err
			}
		}
		if sent != (cases[i].level != "") || thinking.ThinkingLevel != cases[i].level {
			t.Errorf("request %d: thinkingConfig = %s, want level %q", i, raw, cases[i].level)
		}
		req := body.Contents[0].Parts[0].Text
		if !strings.Contains(req, `"lines":["Hello","world"]`) || strings.Contains(req, "source_text") {
			t.Errorf("wrong request %s", req)
		}
		content := `{"translations":[{"id":1,"line1":"안녕","line2":"세상"}]}`
		payload := fmt.Sprintf(`{"candidates":[{"content":{"role":"model","parts":[{"text":%q}]},"finishReason":"STOP"}]}`, content)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})})()
	for i := range cases {
		out := filepath.Join(dir, fmt.Sprintf("out%d.srt", i))
		args := []string{input, out, "--env-only", "--no-preprocess", "--no-postprocess", "--concurrency", "1"}
		switch i {
		case 1:
			mustCLI(t, "config", "set", "mode", "local")
			args = append(args, "--thinking-level", "low")
		case 2:
			mustCLI(t, "config", "set", "model", "gemini-custom-saved", "--mode", "gemini")
			mustCLI(t, "config", "set", "thinking-level", "medium", "--mode", "gemini")
		case 3, 5:
			args = append(args, "--model", "gemini-helium", "--thinking-level", strings.ToLower(cases[i].level))
		case 4:
			args = append(args, "--thinking-level=")
		case 6:
			args = append(args, "--thinking-level", "high")
		case 7:
			mustCLI(t, "config", "unset", "thinking-level", "--mode", "gemini")
			args = append(args, "--model", "gemini-helium")
		}
		if i > 0 {
			args = append([]string{"translate", "--mode", "gemini"}, args...)
		}
		mustCLI(t, args...)
		data, err := os.ReadFile(out)
		if err != nil || !strings.Contains(string(data), "안녕\n세상") {
			t.Fatal(string(data), err)
		}
	}
	if int(calls.Load()) != len(cases) {
		t.Fatal("unexpected Gemini request count")
	}
}

func TestCLILocalEchoAndRepair(t *testing.T) {
	for _, v := range []int{5, 7} {
		t.Run(fmt.Sprintf("v%d", v), func(t *testing.T) { testLocalRepair(t, v) })
	}
}
func testLocalRepair(t *testing.T, version int) {
	dir := isolateCLI(t)
	input, output := filepath.Join(dir, "in.srt"), filepath.Join(dir, "out.srt")
	if err := os.WriteFile(input, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:00:03,000 --> 00:00:04,000\nWorld\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected credential")
		}
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"saved-local"}]}`)
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected call %s", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		var body struct {
			Model    string
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.Model != "saved-local" {
			t.Errorf("wrong model %s", body.Model)
		}
		var req translation.RequestData
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &req); err != nil {
			t.Error(err)
			return
		}
		row := req.Target[0]
		n := calls.Add(1)
		if n == 2 {
			row.SourceText = "drift"
		}
		content, _ := json.Marshal(translation.ResponseData{Translations: []translation.TranslatedSegment{{ID: row.ID, SourceText: row.SourceText, Text: fmt.Sprintf("번역%d", n)}}})
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%q}}]}`, string(content))
	}))
	defer server.Close()
	mustCLI(t, "config", "set", "mode", "local")
	mustCLI(t, "config", "set", "model", "saved-local")
	endpoint := server.URL + "/v1"
	_, err := executeCommand(t, "translate", input, output, "--llama-base-url", endpoint, "--no-preprocess", "--no-postprocess", "--chunk-size", "1", "--no-sentence-aware-chunks", "--translation-retry-attempts", "1")
	if err == nil || !strings.Contains(err.Error(), "Partial Success") {
		t.Fatalf("expected partial result, got %v", err)
	}
	logPath := filepath.Join(dir, "out_recovery.json")
	log, err := recovery.LoadSessionLog(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if log.Provider != "local" || log.LogVersion != 7 || log.Concurrency != 1 || !log.RequestSettings.SourceEcho || len(log.FailedChunks) != 1 {
		t.Fatalf("invalid log: %+v", log)
	}
	if version == 5 {
		log.LogVersion = 5
		log.Provider = "llama.cpp"
		log.RequestSettings = nil
		data, err := json.Marshal(log)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(logPath, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	mustCLI(t, "config", "set", "model", "new-model")
	mustCLI(t, "config", "set", "mode", "openrouter")
	mustCLI(t, "repair", logPath, "--llama-base-url", endpoint)
	data, err := os.ReadFile(output)
	if err != nil || !strings.Contains(string(data), "번역1") || !strings.Contains(string(data), "번역3") || calls.Load() != 3 {
		t.Fatal(string(data), err, calls.Load())
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatal("log not removed")
	}
}

func TestAuxiliaryCommandsAndOpenRouterAuth(t *testing.T) {
	dir := isolateCLI(t)
	for _, sub := range [][]string{{"residue", "repair", "--help"}, {"glossary", "extract", "--help"}} {
		if !strings.Contains(mustCLI(t, sub...), "--mode") {
			t.Errorf("cannot select provider on %v", sub)
		}
	}
	if strings.Contains(mustCLI(t, "residue", "detect", "--help"), "api-key") {
		t.Fatal("detection must be offline")
	}
	cmd := newRootCmd()
	opts := modeOptions{envOnly: true}
	t.Setenv("OPENROUTER_API_KEY", "test-secret")
	cfg, err := modeSettings(cmd, &opts, "openrouter")
	if err != nil {
		t.Fatal(err)
	}
	if err := authorize(&cfg, &opts); err != nil || cfg.APIKey != "test-secret" {
		t.Fatal("env-only auth failed", err)
	}
	path := filepath.Join(dir, "api.env")
	if err := os.WriteFile(path, []byte("OPENROUTER_API_KEY=selected-key\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opts.openRouterEnvFile = path
	if err := authorize(&cfg, &opts); err == nil {
		t.Fatal("accepted conflicting credentials")
	}
	opts.envOnly = false
	if err := authorize(&cfg, &opts); err != nil || cfg.APIKey != "selected-key" {
		t.Fatal("file selection failed", err)
	}
	opts.openRouterEnvFile = path + ".missing"
	if err := authorize(&cfg, &opts); err == nil {
		t.Fatal("ignored missing explicit env file")
	}
}

func TestLocalDoesNotFollowRedirects(t *testing.T) {
	isolateCLI(t)
	var calls atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	c := httpclient.NewEndpointClient(0)
	res, err := c.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if calls.Load() != 0 {
		t.Fatal("followed redirect")
	}
}
