package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/translation"
	"github.com/oukeidos/focst/internal/translator"
)

func TestResumeAfterFailureAndSecondInterruption(t *testing.T) {
	dir := t.TempDir()
	input := writeSyntheticSRT(t, dir)
	f, err := os.OpenFile(input, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n3\n00:00:05,000 --> 00:00:06,000\n三番です\n")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if !strings.Contains(body.Messages[0].Content, "원래 지시문") || strings.Contains(body.Messages[0].Content, "변경됨") || body.Model != "vendor/original" || !strings.Contains(body.Messages[0].Content, "original-name") {
			t.Error("lost original settings")
		}
		n := calls.Add(1)
		if n == 1 {
			http.Error(w, `{"error":{"message":"invalid key","code":401}}`, 401)
			return
		}
		var q translation.RequestData
		if err := json.Unmarshal([]byte(body.Messages[1].Content), &q); err != nil {
			t.Error(err)
			return
		}
		item := q.Target[0]
		if int(item.ID) != int(n)-1 {
			t.Errorf("chunk replayed at request %d, cue %v", n, item.ID)
		}
		content, _ := json.Marshal(translation.ResponseData{Translations: []translation.TranslatedSegment{{ID: item.ID, Text: "번역 완료"}}})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": string(content)}}}})
	}))
	defer srv.Close()
	cfg := Config{InputPath: input, OutputPath: filepath.Join(dir, "out.srt"), Provider: ProviderOpenRouter, APIKey: "secret-key", BaseURL: srv.URL, Model: "vendor/original", SourceLang: "ja", TargetLang: "ko", NamesMapping: map[string]string{"name": "original-name"}, ChunkSize: 1, MinChunkSize: 1, MaxChunkSize: 1, SentenceAwareChunks: true, Concurrency: 1, TranslationRetryAttempts: 1}
	cfg.Instructions = "  원래 지시문  "
	cfg.RepairResidue = true
	cfg.ResidueScripts = "hiragana,katakana"
	cfg.SaveResidueCandidatesPath = filepath.Join(dir, "residue.json")
	cfg.ResidueReportPath = filepath.Join(dir, "report.md")
	result, err := RunTranslation(context.Background(), cfg)
	if err == nil || result.RecoveryLogPath == "" {
		t.Fatalf("missing recovery on auth failure: %+v %v", result, err)
	}
	cfg.LogPath = result.RecoveryLogPath
	saved, err := recovery.LoadSessionLog(cfg.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.SubtitleProfile == nil || saved.SubtitleProfile.CPS != 12 || saved.SubtitleProfile.CPL != 16 {
		t.Fatal(saved.SubtitleProfile)
	}
	if saved.ChunkPlan == nil || saved.NamesID == "" || !reflect.DeepEqual(saved.ChunkStates, []string{"failed", "pending", "pending"}) {
		t.Fatal(saved)
	}
	raw, _ := os.ReadFile(cfg.LogPath)
	if strings.Contains(string(raw), "secret-key") || strings.Contains(string(raw), "original-name") {
		t.Fatal("credentials or dictionary text in log")
	}
	// A new job completed while the first job was stopped.
	if saved.OutputHash != recovery.NoOutput || saved.ResidueScripts != cfg.ResidueScripts {
		t.Fatal(saved)
	}
	if err = os.WriteFile(cfg.OutputPath, []byte("another job"), 0600); err != nil {
		t.Fatal(err)
	}
	originalPath := cfg.OutputPath
	cfg.RepairResidue = false
	cfg.ResidueScripts, cfg.SaveResidueCandidatesPath, cfg.ResidueReportPath = "", "", ""
	cfg.Instructions = "변경됨"
	cfg.Model = "other/model"
	cfg.NamesMapping = nil
	if _, err = RunRepair(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "dictionary") || calls.Load() != 1 {
		t.Fatal(err)
	}
	cfg.NamesMapping = map[string]string{"name": "original-name"}
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		cfg.OnProgress = func(p translator.TranslationProgress) {
			if p.State == translator.StateCompleted {
				cancel()
			}
		}
		partial, repairErr := RunRepair(ctx, cfg)
		err = repairErr
		if partial.Status != TranslationStatusPartialSuccess || partial.FailedChunks != 2-i || partial.OutputPath == originalPath || partial.RecoveryLogPath != cfg.LogPath {
			t.Fatal(partial, err)
		}
		cfg.OutputPath = partial.OutputPath
		cancel()
		if err == nil {
			t.Fatal("unexpected success")
		}
		l, e := recovery.LoadSessionLog(cfg.LogPath)
		if e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(l.SubtitleProfile, saved.SubtitleProfile) {
			t.Fatal("subtitle profile changed after retry", l.SubtitleProfile)
		}
		if len(l.FailedChunks) != 2-i || l.ChunkStates[i] != "completed" || !reflect.DeepEqual(saved.ChunkPlan, l.ChunkPlan) {
			t.Fatalf("unexpected state %+v, %v", l, err)
		}
	}
	cfg.OnProgress = nil
	if _, err = RunRepair(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(originalPath); err != nil || string(b) != "another job" {
		t.Fatal("clobbered newer job", err)
	}
	for _, name := range []string{"residue.json", "report.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(cfg.OutputPath)
	if err != nil || calls.Load() != 4 || strings.Count(string(data), "번역 완료") != 3 {
		t.Fatal(err, calls.Load(), string(data))
	}
}
