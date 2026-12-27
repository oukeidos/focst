package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oukeidos/focst/internal/names"
	"github.com/oukeidos/focst/internal/openrouter"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

func TestCloudRepairPreservesSettingsAndPartialProgress(t *testing.T) {
	dir := t.TempDir()
	input := writeSyntheticSRT(t, dir)
	output := filepath.Join(dir, "out.srt")
	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, raw, 0600); err != nil {
		t.Fatal(err)
	}
	log := buildRecoveryLog(t, input, "out.srt", true)
	log.NamesPath = "names.json"
	log.NamesID = mappingID(map[string]string{"呼称": "original-name"})
	dictionary, e := names.EncodeMappings([]names.CharacterMapping{{Source: "呼称", Target: "original-name"}}, log.SourceLang, log.TargetLang)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, log.NamesPath), dictionary, 0600); e != nil {
		t.Fatal(e)
	}
	log.PromptCPL = true
	log.Provider = "openrouter"
	log.Model = "saved/model"
	log.BaseURL = "https://untrusted.invalid/steal"
	log.ChunkSize = 1
	log.TotalChunks = 2
	log.FailedChunks = []int{0, 1}
	log.NoPostprocess = true
	log.RequestSettings = &recovery.RequestSettings{Reasoning: &openrouter.ReasoningOptions{Effort: "medium"}, RetryAttempts: 1}
	log.OutputHash, err = recovery.HashFileHex(output)
	if err != nil {
		t.Fatal(err)
	}
	logPath := writeSessionLog(t, dir, log)
	var failSecond atomic.Bool
	failSecond.Store(true)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer fresh-key" {
			t.Error("wrong auth or route")
			http.Error(w, "bad request", 400)
			return
		}
		var body struct {
			Model     string                       `json:"model"`
			Reasoning *openrouter.ReasoningOptions `json:"reasoning"`
			Messages  []struct {
				Content string `json:"content"`
			} `json:"messages"`
			Format map[string]any `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if body.Model != "saved/model" || body.Reasoning == nil || body.Reasoning.Effort != "medium" {
			t.Errorf("settings not restored: %+v", body)
		}
		if !strings.Contains(body.Messages[0].Content, "original-name") {
			t.Error("file dictionary missing from repaired request")
		}
		schema, _ := json.Marshal(body.Format)
		if strings.Contains(string(schema), "source_text") || !strings.Contains(body.Messages[0].Content, "Keep each line to 16 characters") {
			t.Error("unexpected echo or missing CPL instruction")
		}
		var req translation.RequestData
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &req); err != nil {
			t.Error(err)
			return
		}
		item := req.Target[0]
		text := "번역 완료"
		if item.ID == 2 && failSecond.Load() {
			text = ""
		}
		content, _ := json.Marshal(translation.ResponseData{Translations: []translation.TranslatedSegment{{ID: item.ID, SourceText: item.SourceText, Text: text}}})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": string(content)}}}, "usage": map[string]int{"total_tokens": 3}})
	}))
	defer server.Close()
	cfg := Config{Provider: ProviderOpenRouter, LogPath: logPath, BaseURL: server.URL, APIKey: "fresh-key", Model: "current/default", ReasoningEffort: "none"}
	if _, err := RunRepair(context.Background(), cfg); err == nil {
		t.Fatal("expected partial failure")
	}
	remaining, _, err := recovery.LoadSessionLogWithHash(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining.FailedChunks) != 1 || remaining.FailedChunks[0] != 1 || remaining.Model != "saved/model" || remaining.RequestSettings.SourceEcho || !remaining.PromptCPL {
		t.Fatalf("progress not persisted: %+v", remaining)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "fresh-key") {
		t.Fatal("key persisted")
	}
	partial, err := srt.Load(output)
	if err != nil || strings.Join(partial[0].Lines, "\n") != "번역 완료" {
		t.Fatal(partial, err)
	}
	failSecond.Store(false)
	if _, err := RunRepair(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("completed chunks repeated: %d requests", calls.Load())
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatal("completed recovery log remains")
	}
}

func TestCloudRepairRejectsAmbiguousAndLegacySettings(t *testing.T) {
	c, _ := (Config{APIKey: "test"}).Normalize()
	if _, err := restoreRequestSettings(c, recovery.SessionLog{LogVersion: 5, Model: "saved"}); err == nil {
		t.Fatal("legacy defaults silently assumed")
	}
	c.RepairOverrides = map[string]bool{"model": true}
	c.Model = "override"
	got, err := restoreRequestSettings(c, recovery.SessionLog{LogVersion: recovery.CurrentLogVersion, Model: "saved", RequestSettings: &recovery.RequestSettings{RetryAttempts: 1}})
	if err != nil || got.Model != "override" {
		t.Fatal(got.Model, err)
	}
}

func TestGeminiRepairThinkingLevel(t *testing.T) {
	cfg := Config{Provider: ProviderGemini, GeminiThinkingLevel: "low"}
	log := recovery.SessionLog{Provider: ProviderGemini, Model: "gemini-helium", LogVersion: recovery.CurrentLogVersion, RequestSettings: requestSettings(cfg)}
	cfg.GeminiThinkingLevel = "high"
	got, err := restoreRequestSettings(cfg, log)
	if err != nil || got.GeminiThinkingLevel != "low" {
		t.Fatalf("restore level = %q, err = %v", got.GeminiThinkingLevel, err)
	}
	cfg.RepairOverrides = map[string]bool{"thinking-level": true}
	for _, level := range []string{"high", ""} {
		cfg.GeminiThinkingLevel = level
		got, err := restoreRequestSettings(cfg, log)
		if err != nil || got.GeminiThinkingLevel != level {
			t.Fatalf("override %q: level = %q, err = %v", level, got.GeminiThinkingLevel, err)
		}
	}
}

func TestRepairReasoningOverrideReplacesSavedMode(t *testing.T) {
	cfg := Config{Provider: ProviderOpenRouter, RepairOverrides: map[string]bool{"openrouter-reasoning-max-tokens": true}, OpenRouterReasoningMaxTokens: 1024}
	log := recovery.SessionLog{RequestSettings: &recovery.RequestSettings{Reasoning: &openrouter.ReasoningOptions{Effort: "high"}}}
	got, err := restoreRequestSettings(cfg, log)
	if err != nil || got.ReasoningEffort != "" || got.OpenRouterReasoningMaxTokens != 1024 {
		t.Fatal(got, err)
	}
}
