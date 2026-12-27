package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/srt"
)

func TestRegionalAdaptationPreservesTimesAndUnchangedText(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []struct{ Content string } }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) < 2 {
			t.Error("bad request", err)
			return
		}
		prompt := body.Messages[0].Content
		for _, phrase := range []string{"English (United States)", "English (United Kingdom)", "regional adaptation", "Keep already correct text unchanged", "42 characters"} {
			if !strings.Contains(prompt, phrase) {
				t.Error("missing", phrase)
			}
		}
		writeChatContent(t, w, `{"translations":[{"id":1,"text":"Hello!"},{"id":2,"text":"My favourite colour."}]}`, 2, 3)
	}))
	defer server.Close()
	cfg := Config{
		Provider: ProviderOpenRouter, APIKey: "test", BaseURL: server.URL, Model: "test", InputPath: filepath.Join(dir, "in.srt"), OutputPath: filepath.Join(dir, "out.srt"),
		SourceLang: "EN_us", TargetLang: "en-GB", ChunkSize: 100, Concurrency: 1, PromptCPL: true, TranslationRetryAttempts: 1,
	}
	if err := os.WriteFile(cfg.InputPath, []byte("1\n00:00:00,000 --> 00:00:00,500\nHello!\n\n2\n00:00:00,500 --> 00:00:01,000\nMy favorite color.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RunTranslation(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	got, err := srt.Load(cfg.OutputPath)
	if err != nil || len(got) != 2 || got[0].EndTime != "00:00:00,500" || got[1].EndTime != "00:00:01,000" || got[0].Lines[0] != "Hello!" || got[1].Lines[0] != "My favourite colour." {
		t.Fatal(got, err)
	}
	cfg.TargetLang = "en"
	cfg.OnConfirmOverwrite = func(string) bool { t.Fatal("overwrite confirmation before language check"); return false }
	if _, err := RunTranslation(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "ambiguous target") {
		t.Fatal(err)
	}
}
