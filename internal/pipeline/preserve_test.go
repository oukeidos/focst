package pipeline

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oukeidos/focst/internal/srt"
)

func TestRejectUnusableExportBeforeTranslation(t *testing.T) {
	cfg, server := twoCueJob(t)
	dir := filepath.Dir(cfg.InputPath)
	out := cfg.OutputPath
	for _, target := range []string{"missing parent", "directory", "report directory", "candidate directory"} {
		t.Run(target, func(t *testing.T) {
			c := cfg
			switch target {
			case "missing parent":
				c.OutputPath = filepath.Join(dir, "missing", "result.srt")
			case "directory":
				c.OutputPath = dir
			case "report directory":
				c.ResidueReportPath = dir
			case "candidate directory":
				c.SaveResidueCandidatesPath = dir
			}
			if result, err := RunTranslation(context.Background(), c); err == nil || result.OutputPath != "" {
				t.Fatal(result, err)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatal("unexpected output", err)
			}
			server.assertCounts(t, 0, 0, 0)
		})
	}
}

func TestExportFailurePreservesTranslation(t *testing.T) {
	for _, target := range []string{"lost output folder", "report", "candidates", "unrepresentable STL"} {
		t.Run(target, func(t *testing.T) {
			cfg, server := twoCueJob(t)
			dir := filepath.Dir(cfg.InputPath)
			for _, key := range []string{"TMPDIR", "TEMP", "TMP"} {
				t.Setenv(key, dir)
			}
			dest := filepath.Join(dir, "results")
			if err := os.Mkdir(dest, 0700); err != nil {
				t.Fatal(err)
			}
			cfg.OutputPath = filepath.Join(dest, "out.srt")
			cfg.ResidueReportPath = filepath.Join(dir, "report.md")
			cfg.SaveResidueCandidatesPath = filepath.Join(dir, "candidates.json")
			if target == "unrepresentable STL" {
				cfg.OutputPath = filepath.Join(dest, "out.stl")
			}
			// Introduce a write failure AFTER all paid requests have succeeded.
			cfg.OnCleanup = func(int, int) {
				var err error
				switch target {
				case "lost output folder":
					err = os.Rename(dest, dest+".moved")
				case "report":
					err = os.Mkdir(cfg.ResidueReportPath, 0700)
				case "candidates":
					err = os.WriteFile(cfg.SaveResidueCandidatesPath, []byte("other job"), 0600)
				}
				if err != nil {
					t.Error(err)
				}
			}
			res, err := RunTranslation(context.Background(), cfg)
			if err == nil || res.OutputPath == "" || !strings.Contains(err.Error(), res.OutputPath) {
				t.Fatalf("expected actionable error pointing to saved output, got %+v %v", res, err)
			}
			server.assertCounts(t, 0, 0, 2)
			rows, err := srt.Load(res.OutputPath)
			if err != nil || len(rows) != 2 || !strings.Contains(rows[0].Lines[0], "번역") || !strings.Contains(rows[1].Lines[0], "번역") {
				t.Fatal(rows, err)
			}
			if target == "report" || target == "candidates" {
				if res.OutputPath != cfg.OutputPath {
					t.Fatal("optional output blocked subtitle save")
				}
				if target == "candidates" && string(checkpointBytes(t, cfg.SaveResidueCandidatesPath)) != "other job" {
					t.Fatal("concurrent output replaced")
				}
			} else if res.Status == TranslationStatusSuccess || res.OutputPath == cfg.OutputPath || filepath.Ext(res.OutputPath) != ".srt" {
				t.Fatal("missing fallback", res)
			}
		})
	}
}

func TestCleanupAuthErrorKeepsTranslatedSubtitles(t *testing.T) {
	dir := t.TempDir()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "detected_residue") {
			http.Error(w, "secret body", 401)
			return
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, `{"translations":[{"id":1,"text":"첫째 です"},{"id":2,"text":"둘째 行く"}]}`)
	}))
	defer srv.Close()
	cfg := Config{Provider: ProviderOpenRouter, APIKey: "test", BaseURL: srv.URL, SourceLang: "ja", TargetLang: "ko", ChunkSize: 10, Concurrency: 1, TranslationRetryAttempts: 1, InputPath: writeSyntheticSRT(t, dir), OutputPath: filepath.Join(dir, "out.srt"), RepairResidue: true, ResidueScripts: "Hiragana"}
	res, err := RunTranslation(context.Background(), cfg)
	if err != nil || res.Status != TranslationStatusSuccess || res.Cleanup == nil || res.Cleanup.Detected != 2 || requests.Load() != 2 || !strings.Contains(res.Cleanup.RequestError, "Authentication") || strings.Contains(res.Cleanup.RequestError, "secret body") {
		t.Fatal(res.Cleanup, err, requests.Load())
	}
	if data := string(checkpointBytes(t, cfg.OutputPath)); !strings.Contains(data, "첫째") || !strings.Contains(data, "둘째") {
		t.Fatal(data)
	}
}
