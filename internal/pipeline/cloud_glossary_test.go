package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/translation"
)

func TestCloudGlossaryPipeline(t *testing.T) {
	for _, mode := range []string{"review", "cancel", "invalid", "truncated", "none", "off"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			var generate, translate atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Messages  []struct{ Content string }
					Format    json.RawMessage `json:"response_format"`
					Reasoning struct{ Effort string }
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if req.Reasoning.Effort != "high" {
					t.Error("missing reasoning effort")
				}
				system, user := req.Messages[0].Content, req.Messages[1].Content
				if strings.Contains(system, "custom-guidance") != (req.Format != nil) || strings.Contains(user, "custom-guidance") {
					t.Error("expected instructions only in the translation system prompt")
				}
				if req.Format == nil {
					generate.Add(1)
					if !strings.Contains(system, "Read the full Japanese subtitles") || !strings.Contains(user, "架空田一郎です") || !strings.Contains(user, "合成都市へ行く") {
						t.Error("wrong full work prompt")
					}
					text := `{"source":"架空田一郎","target":"이치로"}
{"source":"合成都市","target":"합성 도시"}`
					reason := "stop"
					switch mode {
					case "invalid":
						text = "bad"
					case "truncated":
						reason = "length"
					case "none":
						text = "NONE"
					}
					fmt.Fprintf(w, `{"choices":[{"finish_reason":%q,"message":{"content":%q}}],"usage":{"total_tokens":10,"cost":0.15}}`, reason, text)
					return
				}
				translate.Add(1)
				var data translation.RequestData
				if err := json.Unmarshal([]byte(user), &data); err != nil {
					t.Error(err)
					return
				}
				id := data.Target[0].ID
				if !strings.Contains(system, "合成都市 -> 사전") || strings.Contains(system, "합성 도시") || strings.Contains(user, "glossary") {
					t.Error("manual dictionary or cue data changed")
				}
				want := mode == "review" && id == 1
				if strings.Contains(system, "Reference glossary:") != want || strings.Contains(system, `"target": "수정"`) != want {
					t.Errorf("wrong glossary for cue %d", id)
				}
				writeChatContent(t, w, fmt.Sprintf(`{"translations":[{"id":%d,"text":"번역"}]}`, id), 2, 3)
			}))
			defer server.Close()
			cfg := Config{
				Provider: ProviderOpenRouter, APIKey: "test", BaseURL: server.URL, Model: "test", ReasoningEffort: "high",
				InputPath: writeSyntheticSRT(t, dir), OutputPath: filepath.Join(dir, "out.srt"), SourceLang: "ja", TargetLang: "ko",
				ChunkSize: 1, ContextSize: 1, Concurrency: 2, NoPreprocess: true, NoPostprocess: true,
				Instructions: "custom-guidance", AutoGlossary: mode != "off", NamesMapping: map[string]string{"合成都市": "사전"}, TranslationRetryAttempts: 1,
			}
			if mode == "review" || mode == "cancel" {
				cfg.SaveGlossaryPath = filepath.Join(dir, "terms.json")
				cfg.ReviewGlossary = func(ctx context.Context, rows []glossary.Entry) ([]glossary.Entry, error) {
					if mode == "cancel" {
						return nil, context.Canceled
					}
					rows[0].Rendering = "수정"
					return rows, nil
				}
			}
			res, err := RunTranslation(context.Background(), cfg)
			if (mode != "off" && generate.Load() != 1) || (mode == "off" && generate.Load() != 0) {
				t.Fatal("wrong generation count", generate.Load())
			}
			if mode == "cancel" {
				if !errors.Is(err, context.Canceled) || translate.Load() != 0 || res.Usage.TotalTokenCount != 10 {
					t.Fatal("canceled review", res, err)
				}
				if _, err := os.Stat(cfg.SaveGlossaryPath); !os.IsNotExist(err) {
					t.Fatal("saved rejected glossary")
				}
				return
			}
			if err != nil || res.Status != TranslationStatusSuccess || translate.Load() != 2 {
				t.Fatal(res, err)
			}
			if (res.GlossaryStatus == GlossaryFallback) != (mode == "invalid" || mode == "truncated") {
				t.Fatal("fallback", res.GlossaryStatus)
			}
			if mode != "off" && (res.Usage.TotalTokenCount != 20 || res.Usage.Cost != 0.15) {
				t.Fatal(res.Usage)
			}
			if mode == "review" {
				cfg.AutoGlossary = false
				cfg.ReviewGlossary = nil
				cfg.GlossaryPath, cfg.SaveGlossaryPath = cfg.SaveGlossaryPath, ""
				cfg.OutputPath = filepath.Join(dir, "again.srt")
				if res, err = RunTranslation(context.Background(), cfg); err != nil || res.Status != TranslationStatusSuccess || generate.Load() != 1 || translate.Load() != 4 {
					t.Fatal(res, err)
				}
			}
		})
	}
}

func TestCloudGlossaryProtectInput(t *testing.T) {
	dir := t.TempDir()
	input := writeSyntheticSRT(t, dir)
	cfg, _ := (Config{Provider: ProviderOpenRouter, APIKey: "test", ChunkSize: 1, InputPath: input, AutoGlossary: true, SaveGlossaryPath: input}).Normalize()
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "save-glossary") {
		t.Fatal(err)
	}
}
