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
	"time"

	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/pipeline"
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

func TestTranslationDefaults(t *testing.T) {
	isolateCLI(t)
	for _, tc := range []struct {
		args   []string
		effort string
	}{
		{nil, "high"},
		{[]string{"--reasoning-effort="}, ""},
		{[]string{"--openrouter-reasoning-enabled=false"}, ""},
		{[]string{"--openrouter-reasoning-max-tokens=1024"}, ""},
		{[]string{"--model=deepseek/deepseek-v4.1-flash-1214"}, ""},
	} {
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		if err := cmd.ParseFlags(tc.args); err != nil {
			t.Fatal(err)
		}
		cfg, err := modeSettings(cmd, &opts.modeOptions, "")
		if err != nil || cfg.Provider != "openrouter" || cfg.ReasoningEffort != tc.effort ||
			(tc.args == nil && cfg.Model != "openai/gpt-6.2-sol") {
			t.Fatalf("unexpected defaults for %v: %+v %v", tc.args, cfg, err)
		}
	}
}

func TestModeSelection(t *testing.T) {
	isolateCLI(t)
	if !strings.Contains(mustCLI(t, "config", "show"), "Effective mode: openrouter") {
		t.Fatal("fresh default")
	}
	mustCLI(t, "config", "set", "reasoning-effort", "low", "--mode", "openai")
	mustCLI(t, "config", "set", "mode", "local")
	mustCLI(t, "config", "set", "model", "local-saved")
	mustCLI(t, "config", "set", "model", "cloud-saved", "--mode", "openrouter")
	mustCLI(t, "config", "set", "reasoning-effort", "high", "--mode", "openrouter")
	for _, tc := range []struct {
		args                []string
		mode, model, effort string
	}{
		{nil, "local", "local-saved", ""},
		{[]string{"--mode", "openai"}, "openai", "gpt-6.2-sol", "low"},
		{[]string{"--mode", "openai", "--reasoning-effort="}, "openai", "gpt-6.2-sol", ""},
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
		if err != nil || cfg.Provider != tc.mode || cfg.Model != tc.model || cfg.ReasoningEffort != tc.effort {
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
		{"--mode", "gemini", "--thinking-level", "none"}, {"--mode", "gemini", "--model", "gemini-4-carbon", "--thinking-level", "xhigh"},
		{"--mode", "local", "--thinking-level", "low"}, {"--mode", "openrouter", "--thinking-level", "high"},
		{"--mode="}, {"--mode", "typo"}, {"--mode", "openai", "--glossary-runs=2"}, {"--llama-server-mode", "start"}, {"--mode", "local", "--source-echo"}, {"--mode", "openrouter", "--no-prompt-cpl"}, {"--mode", "local", "--reasoning-effort", "high"}, {"--mode", "local", "--env-only"}, {"--post-polish"}, {"--auto-phrase-anchors"},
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
	mustCLI(t, "names", filepath.Join(dir, "names.json"), "--service", "openai", "--title", "Example", "--env-only")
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
	check(false, "openai/gpt-6.2-sol")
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
	mustCLI(t, "config", "set", "mode", "gemini")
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
		n := int(calls.Add(1)) - 1
		i := n / 2
		if i >= len(cases) || !strings.HasSuffix(r.URL.Path, "/models/"+cases[i].model+":generateContent") {
			return nil, fmt.Errorf("unexpected model %s", r.URL.Path)
		}
		var body struct {
			SystemInstruction struct{ Parts []struct{ Text string } }
			Contents          []struct{ Parts []struct{ Text string } }
			GenerationConfig  map[string]json.RawMessage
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
		if n%2 == 0 {
			if !strings.HasPrefix(req, "Japanese subtitles in order,") || body.GenerationConfig["responseJsonSchema"] != nil || body.GenerationConfig["responseMimeType"] != nil {
				t.Errorf("expected plain text glossary, got %s", req)
			}
			payload := `{"candidates":[{"content":{"role":"model","parts":[{"text":"{\"source\":\"Hello\",\"target\":\"안녕\"}"}]},"finishReason":"STOP"}]}`
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
		}
		if !strings.Contains(body.SystemInstruction.Parts[0].Text, `"target": "안녕"`) {
			t.Error("missing per-chunk glossary")
		}
		if !strings.Contains(req, `"source_text":"Hello\nworld"`) || strings.Contains(req, `"lines"`) {
			t.Errorf("wrong request %s", req)
		}
		content := `{"translations":[{"id":1,"text":"안녕\n세상"}]}`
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
	if int(calls.Load()) != 2*len(cases) {
		t.Fatal("unexpected Gemini request count")
	}
}

func TestCLILocalEchoAndRepair(t *testing.T) {
	dir := isolateCLI(t)
	input, output := filepath.Join(dir, "in.srt"), filepath.Join(dir, "out.srt")
	if err := os.WriteFile(input, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:00:03,000 --> 00:00:04,000\nWorld\nAgain\n"), 0600); err != nil {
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
			if row.SourceText != "World\nAgain" {
				t.Error("local source lost line break")
			}
			row.SourceText = "World Again"
		}
		content, _ := json.Marshal(translation.ResponseData{Translations: []translation.TranslatedSegment{{ID: row.ID, SourceText: row.SourceText, Text: fmt.Sprintf("번역%d\n두 번째 줄", n)}}})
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
	if log.Provider != "local" || log.LogVersion != recovery.CurrentLogVersion || log.Concurrency != 1 || !log.RequestSettings.SourceEcho || len(log.FailedChunks) != 1 {
		t.Fatalf("invalid log: %+v", log)
	}
	mustCLI(t, "config", "set", "model", "new-model")
	mustCLI(t, "config", "set", "mode", "openrouter")
	mustCLI(t, "repair", logPath, "--llama-base-url", endpoint)
	data, err := os.ReadFile(output)
	if err != nil || !strings.Contains(string(data), "번역1") || !strings.Contains(string(data), "번역3\n두 번째 줄") || calls.Load() != 3 {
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

func TestDirectOpenAITranslationAndRepair(t *testing.T) {
	dir := isolateCLI(t)
	t.Setenv("OPENAI_API_KEY", "openai-test")
	t.Setenv("OPENROUTER_API_KEY", "wrong-service")
	t.Setenv("GEMINI_API_KEY", "wrong-service")
	input, output := filepath.Join(dir, "in.srt"), filepath.Join(dir, "out.srt")
	if err := os.WriteFile(input, []byte("1\n00:00:01,000 --> 00:00:03,000\n君は？\n私？\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	defer httpclient.SetDefaultClientForTesting(&http.Client{Transport: mockAPITransport(func(r *http.Request) (*http.Response, error) {
		n := calls.Add(1)
		if r.URL.String() != "https://api.openai.com/v1/responses" || r.Header.Get("Authorization") != "Bearer openai-test" {
			return nil, fmt.Errorf("wrong endpoint or credential")
		}
		var req struct {
			Model     string
			Input     []struct{ Role, Content string }
			Tools     []any
			Reasoning struct{ Effort string }
			Max       int `json:"max_output_tokens"`
			Text      struct {
				Format struct {
					Type   string
					Strict bool
					Schema json.RawMessage
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		if n == 1 {
			if req.Model != "gpt-6-luna" || req.Max != 16384 || req.Reasoning.Effort != "high" || req.Text.Format.Type != "" || len(req.Tools) != 0 || !strings.HasPrefix(req.Input[1].Content, "Japanese subtitles in order,") {
				t.Errorf("incorrect glossary request %+v", req)
			}
			resp := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"source\":\"君\",\"target\":\"너\"}"}]}]}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(resp)), Header: make(http.Header), Request: r}, nil
		}
		if !strings.Contains(req.Input[0].Content, `"target": "너"`) {
			t.Error("missing glossary on translation or resume")
		}
		if req.Model != "gpt-6-luna" || req.Max != 16384 || len(req.Tools) != 0 || req.Reasoning.Effort != "high" || len(req.Input) != 2 || req.Input[0].Role != "system" || req.Input[1].Role != "user" || !strings.Contains(req.Input[0].Content, "Keep each line to 16 characters") || !strings.Contains(req.Input[1].Content, `"source_text":"君は？\n私？"`) || !req.Text.Format.Strict || req.Text.Format.Type != "json_schema" || strings.Contains(string(req.Text.Format.Schema), "source_text") {
			t.Errorf("incorrect request: %+v", req)
		}
		resp := `{"status":"completed","output":[{"type":"reasoning"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"translations\":[{\"id\":1,\"text\":\"넌?\\n내가?\"}]}"}]}],"usage":{"input_tokens":120,"output_tokens":40,"total_tokens":160,"input_tokens_details":{"cached_tokens":40},"output_tokens_details":{"reasoning_tokens":12}}}`
		if n == 2 {
			resp = strings.Replace(resp, "completed", "incomplete", 1)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(resp)), Header: make(http.Header), Request: r}, nil
	})})()
	_, err := executeCommand(t, "translate", input, output, "--mode", "openai", "--model", "openai/gpt-6-luna", "--env-only", "--prompt-cpl", "--max-tokens", "16384", "--no-preprocess", "--no-postprocess", "--concurrency", "1", "--translation-retry-attempts", "1")
	if err == nil {
		t.Fatal("incomplete response accepted")
	}
	path := filepath.Join(dir, "out_recovery.json")
	log, err := recovery.LoadSessionLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if !log.PromptCPL || log.Provider != "openai" || log.RequestSettings.SourceEcho || log.Model != "gpt-6-luna" {
		t.Fatalf("wrong recovery: %+v", log)
	}
	mustCLI(t, "repair", path, "--env-only", "--force-repair")
	data, err := os.ReadFile(output)
	if err != nil || !strings.Contains(string(data), "넌?\n내가?") || calls.Load() != 3 {
		t.Fatal(err, string(data), calls.Load())
	}
}

func TestTranslationPresetAndCustomSelection(t *testing.T) {
	isolateCLI(t)
	mustCLI(t, "config", "set", "mode", "local")
	mustCLI(t, "config", "set", "reasoning-effort", "low", "--mode", "openai")
	for _, tc := range []struct{ args, provider, model, level string }{
		{"--preset sol", "openrouter", "openai/gpt-6.2-sol", "high"},
		{"--preset luna --mode openai", "openai", "gpt-6-luna", "high"},
		{"--preset helium --thinking-level medium", "gemini", "gemini-helium", "medium"},
		{"--preset sol --reasoning-effort=", "openrouter", "openai/gpt-6.2-sol", ""},
		{"--mode openai --model custom", "openai", "custom", "low"},
		{"--mode openrouter --model vendor/custom", "openrouter", "vendor/custom", ""},
		{"--mode gemini --model custom", "gemini", "custom", ""},
		{"--preset helium --mode openai", "", "", ""},
		{"--mode local --model custom", "local", "custom", ""},
		{"--mode local --model myserver --llama-base-url http://127.0.0.1:8123/v1", "local", "myserver", ""},
	} {
		cmd := newRootCmd()
		var o translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &o)
		if err := cmd.ParseFlags(strings.Fields(tc.args)); err != nil {
			t.Fatal(err)
		}
		cfg, err := modeSettings(cmd, &o.modeOptions, "")
		if tc.provider == "" && err != nil {
			continue
		}
		if err != nil || cfg.Provider != tc.provider || cfg.Model != tc.model || cfg.ReasoningEffort+cfg.GeminiThinkingLevel != tc.level {
			t.Errorf("%s: %+v %v", tc.args, cfg, err)
		}
		if cfg.Provider == "local" && (cfg.LlamaServer.Mode == "external") != strings.Contains(tc.args, "--llama-base-url") {
			t.Fatal(cfg.LlamaServer)
		}
	}
}

func TestTranslationLimitsAvailableInAllModes(t *testing.T) {
	isolateCLI(t)
	for _, mode := range []string{"openrouter", "gemini", "openai", "local"} {
		t.Run(mode, func(t *testing.T) {
			cmd := newRootCmd()
			var opts translateOptions
			cmd.ResetFlags()
			addTranslateFlags(cmd, &opts)
			if err := cmd.ParseFlags([]string{"--mode", mode, "--translation-timeout=120s", "--translation-retry-attempts=4"}); err != nil {
				t.Fatal(err)
			}
			cfg, err := modeSettings(cmd, &opts.modeOptions, "")
			if err != nil || cfg.Provider != mode || opts.translationTimeout != 2*time.Minute || opts.translationRetryAttempts != 4 {
				t.Fatal(cfg.Provider, err)
			}
			repair := newRepairCmd()
			if err := repair.ParseFlags([]string{"--translation-timeout=0"}); err != nil {
				t.Fatal(err)
			}
			if err := checkFlags(repair, mode); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestOneOffReasoningAndNumericBounds(t *testing.T) {
	isolateCLI(t)
	mustCLI(t, "config", "set", "reasoning-effort", "high", "--mode", "openrouter")
	for _, tc := range []struct {
		args  string
		valid bool
	}{
		{"--openrouter-reasoning-enabled=false", true},
		{"--preset sol --openrouter-reasoning-max-tokens=1024", true},
		{"--openrouter-reasoning-max-tokens=1024", true},
		{"--preset sol --model vendor/custom", true},
		{"--openrouter-reasoning-enabled=false --reasoning-effort=high", false},
		{"--openrouter-reasoning-max-tokens=1024 --reasoning-effort=low", false},
		{"--concurrency=21", false}, {"--concurrency=0", false}, {"--max-tokens=-7", false},
		{"--chunk-size=201", false}, {"--context-size=21", false},
	} {
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		if err := cmd.ParseFlags(strings.Fields(tc.args)); err != nil {
			t.Fatal(err)
		}
		cfg, err := modeSettings(cmd, &opts.modeOptions, "")
		if (err == nil) != tc.valid || err == nil && cfg.ReasoningEffort != "" {
			t.Errorf("%s: effort=%q err=%v", tc.args, cfg.ReasoningEffort, err)
		}
	}
}

func TestNamesDefaultsAndSearchEvidence(t *testing.T) {
	dir := isolateCLI(t)
	if newNamesCmd().Flags().Lookup("service").DefValue != "openrouter" {
		t.Fatal("incorrect default")
	}
	t.Setenv("OPENAI_API_KEY", "dummy")
	defer httpclient.SetDefaultClientForTesting(&http.Client{Transport: mockAPITransport(func(r *http.Request) (*http.Response, error) {
		if _, ok := r.Context().Deadline(); !ok {
			t.Error("missing search deadline")
		}
		payload := `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"characters\":[{\"ja\":\"空\",\"ko\":\"소라\"}]}"}]}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})})()
	_, err := executeCommand(t, "names", filepath.Join(dir, "names.json"), "--service", "openai", "--title", "Example", "--env-only")
	if err == nil || !strings.Contains(err.Error(), "search evidence") {
		t.Fatal(err)
	}
}

func TestSavedCloudPresetCLI(t *testing.T) {
	isolateCLI(t)
	presets := pipeline.SavedPresets{}
	resolve := func(args ...string) (pipeline.Config, error) {
		t.Helper()
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		if err := cmd.ParseFlags(args); err != nil {
			t.Fatal(err)
		}
		cfg, err := modeSettings(cmd, &opts.modeOptions, "")
		applyTranslationLimits(cmd, &opts, &cfg)
		return cfg, err
	}
	for name, choice := range map[string]pipeline.CloudChoice{
		"Sol default": {Provider: "openrouter", Model: "openai/gpt-6.2-sol", Concurrency: 4, MaxTokens: 5000, PromptCPL: true},
		"Direct":      {Provider: "openai", Model: "gpt-6-luna", Level: "low", Concurrency: 2, MaxTokens: 7000},
		"Google":      {Provider: "gemini", Model: "gemini-helium", Level: "medium", Concurrency: 8, MaxTokens: 8000},
	} {
		if err := presets.Change("", name, choice); err != nil {
			t.Fatal(err)
		}
		cfg, err := resolve("--preset", name)
		if err != nil || cfg.Provider != choice.Provider || cfg.Model != choice.Model || cfg.ReasoningEffort+cfg.GeminiThinkingLevel != choice.Level || cfg.Concurrency != choice.Concurrency || cfg.MaxTokens != choice.MaxTokens || cfg.PromptCPL != choice.PromptCPL {
			t.Fatal(cfg, err)
		}
	}
	cfg, err := resolve("--preset", "Sol default", "--reasoning-effort", "low", "--concurrency", "9", "--max-tokens", "9000", "--prompt-cpl=false")
	if err != nil || cfg.ReasoningEffort != "low" || cfg.Concurrency != 9 || cfg.MaxTokens != 9000 || cfg.PromptCPL {
		t.Fatal(cfg, err)
	}
	if _, err := resolve("--preset", "Sol default", "--mode", "gemini"); err == nil {
		t.Fatal("allowed another provider")
	}
}

func TestLocalPresetFlagAliases(t *testing.T) {
	isolateCLI(t)
	profile := llamaserver.DefaultProfile()
	profile.Launch.Mode = llamaserver.ModeExternal
	profile.Launch.ModelAlias = "my-model"
	if err := llamaserver.SaveProfiles(llamaserver.Profiles{"My preset": profile}); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--local-preset", "--local-profile"} {
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		if err := cmd.ParseFlags([]string{flag, "My preset", "--max-tokens", "2345"}); err != nil {
			t.Fatal(err)
		}
		cfg, err := modeSettings(cmd, &opts.modeOptions, "")
		if err != nil || cfg.Provider != "local" || cfg.LlamaServer.Profile != "My preset" || cfg.Model != "my-model" || cfg.MaxTokens != 2345 {
			t.Fatal(flag, cfg, err)
		}
	}
}

func TestLocalPresetRequiresSavedProfile(t *testing.T) {
	isolateCLI(t)
	cmd := newRootCmd()
	var opts translateOptions
	cmd.ResetFlags()
	addTranslateFlags(cmd, &opts)
	if err := cmd.ParseFlags([]string{"--local-preset", "gemma-31b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := modeSettings(cmd, &opts.modeOptions, ""); err == nil || !strings.Contains(err.Error(), "unknown local preset") {
		t.Fatalf("expected an unknown local preset, got %v", err)
	}
	p := llamaserver.DefaultProfile()
	p.Launch.ModelPath = "main.gguf"
	p.Launch.ModelAlias = "my-model"
	p.Launch.MTP = true
	p.Launch.MTPPath = "draft.gguf"
	p.Launch.CacheType = "q8_0"
	p.MaxTokens = 7040
	if err := (llamaserver.Profiles{}).Change("", "gemma-31b", p); err != nil {
		t.Fatal(err)
	}
	cfg, err := modeSettings(cmd, &opts.modeOptions, "")
	if err != nil || cfg.Model != p.Launch.ModelAlias || cfg.MaxTokens != p.MaxTokens || !cfg.LlamaServer.MTP || cfg.LlamaServer.MTPPath != p.Launch.MTPPath || cfg.LlamaServer.CacheType != p.Launch.CacheType {
		t.Fatal(cfg, err)
	}
}

func TestCleanupFlags(t *testing.T) {
	isolateCLI(t)
	for _, provider := range []string{"openrouter", "openai", "gemini", "local"} {
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		if !opts.detectResidue || opts.repairResidue || opts.residueScripts != "auto" {
			t.Fatal("cleanup must default to offline detection")
		}
		if err := cmd.ParseFlags([]string{"--mode", provider, "--repair-residue", "--residue-scripts", "Katakana", "--residue-report", "check.md", "--save-residue-candidates", "check.json"}); err != nil {
			t.Fatal(err)
		}
		if err := checkFlags(cmd, provider); err != nil {
			t.Fatal(err)
		}
		if !opts.repairResidue || opts.residueScripts != "Katakana" {
			t.Fatal("cleanup flags ignored")
		}
	}
}

func TestLocalPresetResidueRepair(t *testing.T) {
	isolateCLI(t)
	p := llamaserver.DefaultProfile()
	p.Launch.Mode = llamaserver.ModeExternal
	profiles := llamaserver.Profiles{"plain": p}
	p.Overrides.Cleanup = userconfig.CleanupRepair
	profiles["repair"] = p
	if err := llamaserver.SaveProfiles(profiles); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		preset, flag   string
		detect, repair bool
	}{
		{"plain", "", true, false},
		{"repair", "", true, true},
		{"repair", "--repair-residue=false", true, false},
		{"repair", "--detect-residue=false", false, false},
		{"plain", "--repair-residue", true, true},
	} {
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		args := []string{"--local-preset", tc.preset}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		if err := cmd.ParseFlags(args); err != nil {
			t.Fatal(err)
		}
		cfg, err := modeSettings(cmd, &opts.modeOptions, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := applyTranslationOptions(cmd, &opts, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.DetectResidue != tc.detect || cfg.RepairResidue != tc.repair || cfg.ResidueScripts != "auto" {
			t.Errorf("%v got detect=%t repair=%t scripts=%q", args, cfg.DetectResidue, cfg.RepairResidue, cfg.ResidueScripts)
		}
	}
}

func TestTranslationPresetOverridesAndExplicitFlags(t *testing.T) {
	isolateCLI(t)
	o := userconfig.TranslationOverrides{
		AutoGlossary: userconfig.Explicit(false), Cleanup: userconfig.CleanupOff,
		ChunkSize: userconfig.Explicit(78), ContextSize: userconfig.Explicit(0), SentenceAware: userconfig.Explicit(false),
		Attempts: userconfig.Explicit(4), TimeoutSeconds: userconfig.Explicit(20),
		Preprocess: userconfig.Explicit(false), Postprocess: userconfig.Explicit(false),
		LangPreprocess: userconfig.Explicit(false), LangPostprocess: userconfig.Explicit(false),
	}
	choice := pipeline.CloudPresets()[0].Choice()
	choice.Overrides = o
	if err := (pipeline.SavedPresets{}).Change("", "cloud", choice); err != nil {
		t.Fatal(err)
	}
	p := llamaserver.DefaultProfile()
	p.Launch.Mode = llamaserver.ModeExternal
	p.Overrides = o
	if err := llamaserver.SaveProfiles(llamaserver.Profiles{"local": p}); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--preset=cloud", "--local-preset=local"} {
		resolve := func(args ...string) pipeline.Config {
			t.Helper()
			cmd := newRootCmd()
			var opts translateOptions
			cmd.ResetFlags()
			addTranslateFlags(cmd, &opts)
			if err := cmd.ParseFlags(append([]string{flag}, args...)); err != nil {
				t.Fatal(err)
			}
			cfg, err := modeSettings(cmd, &opts.modeOptions, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := applyTranslationOptions(cmd, &opts, &cfg); err != nil {
				t.Fatal(err)
			}
			return cfg
		}
		c := resolve()
		if c.ChunkSize != 78 || c.ContextSize != 0 || c.SentenceAwareChunks || c.AutoGlossary || c.DetectResidue || c.TranslationRetryAttempts != 4 || c.TranslationTimeout != 20*time.Second || !c.NoPreprocess || !c.NoPostprocess || !c.NoLangPreprocess || !c.NoLangPostprocess {
			t.Fatal("ignored preset", flag)
		}
		c = resolve("--chunk-size=40", "--context-size=4", "--no-sentence-aware-chunks=false", "--auto-glossary", "--repair-residue", "--no-preprocess=false", "--no-postprocess=false", "--no-lang-preprocess=false", "--no-lang-postprocess=false", "--translation-timeout=250ms", "--translation-retry-attempts=0")
		if c.ChunkSize != 40 || c.ContextSize != 4 || !c.SentenceAwareChunks || !c.AutoGlossary || !c.DetectResidue || !c.RepairResidue || c.TranslationRetryAttempts != 0 || c.TranslationTimeout != 250*time.Millisecond || c.NoPreprocess || c.NoPostprocess || c.NoLangPreprocess || c.NoLangPostprocess {
			t.Fatal("ignored explicit flags", flag)
		}
	}
}
