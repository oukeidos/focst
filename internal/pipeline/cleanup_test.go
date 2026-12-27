package pipeline

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/residue"
	"github.com/oukeidos/focst/internal/srt"
)

// Exercise the product translation AND cleanup envelopes on all four routes.
func TestCleanupRoutes(t *testing.T) {
	for _, provider := range []string{ProviderOpenAI, ProviderGemini, ProviderOpenRouter, ProviderLocal} {
		t.Run(provider, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == "GET" {
					fmt.Fprint(w, `{"data":[{"id":"test"}],"status":"ok","models":[{"name":"test"}]}`)
					return
				}
				hits.Add(1)
				raw, _ := io.ReadAll(r.Body)
				body := string(raw)
				if strings.Contains(body, "detected_residue") == strings.Contains(body, "instruction-marker-123") {
					t.Error("custom instructions missing on translation or included on cleanup")
				}
				response := `{"translations":[{"id":1,"source_text":"名前は丸です","text":"이름은 丸입니다\n알겠어요"}]}`
				if strings.Contains(body, "detected_residue") {
					if !strings.Contains(body, "Fix only") || !strings.Contains(body, "알겠어요") || strings.Contains(body, "web_search") {
						t.Errorf("wrong cleanup payload %s", body)
					}
					response = `{"id":1,"source_text":"名前は丸です","text":"이름은 마루입니다\n알겠어요"}`
				}
				switch provider {
				case ProviderGemini:
					fmt.Fprintf(w, `{"candidates":[{"content":{"parts":[{"text":%q}]}}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":8,"thoughtsTokenCount":2,"totalTokenCount":30}}`, response)
				case ProviderOpenAI:
					fmt.Fprintf(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`, response)
				default:
					fmt.Fprintf(w, `{"choices":[{"finish_reason":"stop","message":{"content":%q}}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"cost":0.003}}`, response)
				}
			}))
			defer server.Close()
			dest, _ := url.Parse(server.URL)
			defer httpclient.SetDefaultClientForTesting(&http.Client{Transport: loopbackTransport{dest}})()
			dir := t.TempDir()
			cfg := Config{Instructions: "instruction-marker-123", Provider: provider, APIKey: "mock", BaseURL: server.URL + "/v1", SourceLang: "ja", TargetLang: "ko", ChunkSize: 10, Concurrency: 1, TranslationRetryAttempts: 1, NoPostprocess: true, NoPreprocess: true, InputPath: filepath.Join(dir, "input.srt"), ResidueScripts: "Han", TranslationTimeout: time.Second * 3}
			switch provider {
			case ProviderLocal:
				cfg.Model = "test"
				cfg.LlamaServer.Mode = llamaserver.ModeExternal
			case ProviderGemini:
				cfg.Model = "gemini-helium"
				cfg.GeminiThinkingLevel = "high"
			case ProviderOpenAI:
				cfg.Model = "gpt-6-luna"
				cfg.ReasoningEffort = "high"
			}
			if err := os.WriteFile(cfg.InputPath, []byte("1\n00:00:01,000 --> 00:00:01,900\n名前は丸です\n"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"off", "detect", "repair"} {
				hits.Store(0)
				cfg.OutputPath = filepath.Join(dir, mode+".srt")
				cfg.NoPostprocess = mode == "off"
				cfg.DetectResidue = mode != "off"
				cfg.RepairResidue = mode == "repair"
				if cfg.DetectResidue {
					cfg.SaveResidueCandidatesPath = cfg.OutputPath + ".json"
					cfg.ResidueReportPath = cfg.OutputPath + ".cleanup.md"
					cfg.AutoResidueReport = true
				}
				result, err := RunTranslation(context.Background(), cfg)
				if err != nil {
					t.Fatal(err)
				}
				out, err := srt.Load(cfg.OutputPath)
				if err != nil || len(out) != 1 || len(out[0].Lines) != 2 || out[0].Lines[1] != "알겠어요" {
					t.Fatal(out, err)
				}
				// The repair adds one grapheme. The end time must follow the
				// final 13-character line pair rather than the initial 12.
				expected := map[string]string{"off": "00:00:01,900", "detect": "00:00:02,000", "repair": "00:00:02,084"}
				if out[0].EndTime != expected[mode] || (result.SubtitleTiming == nil) != cfg.NoPostprocess {
					t.Fatal(mode, out, result.SubtitleTiming)
				}
				if cfg.DetectResidue {
					candidates, err := residue.LoadArtifact(cfg.SaveResidueCandidatesPath)
					if err != nil || candidates.Input.TranslatedSegmentsChecksum != srt.SegmentsChecksumHex(out) || len(candidates.Candidates) != result.Cleanup.Detected-result.Cleanup.Fixed {
						t.Fatal(mode, err, candidates)
					}
				}
				want := 1
				if cfg.RepairResidue {
					want = 2
				}
				if int(hits.Load()) != want || result.Usage.TotalTokenCount != want*30 {
					t.Fatalf("%s calls %d usage %+v", mode, hits.Load(), result.Usage)
				}
				c := result.Cleanup
				if !cfg.DetectResidue {
					if c != nil {
						t.Fatal("off still active")
					}
					continue
				}
				if c == nil || c.Requests != want-1 || c.Detected != 1 || c.Fixed != want-1 || c.Elapsed <= 0 || result.Timing.Elapsed < c.Elapsed {
					t.Fatalf("%s: %+v", mode, c)
				}
				if data, err := os.ReadFile(c.ReportPath); err != nil || !strings.Contains(string(data), "丸") {
					t.Fatal(err)
				}
				if cfg.RepairResidue != (out[0].Lines[0] == "이름은 마루입니다") {
					t.Error(out)
				}
				if provider == ProviderOpenRouter && result.Usage.Cost != float64(want)*0.003 {
					t.Error(result.Usage)
				}
				if (provider == ProviderOpenAI || provider == ProviderGemini) && (result.Usage.EstimatedUSD <= 0 || cfg.RepairResidue && result.Usage.EstimatedUSD != 2*c.Usage.EstimatedUSD) {
					t.Error(result.Usage)
				}
			}
		})
	}
}

func TestDetectOnlyRecovery(t *testing.T) {
	dir := t.TempDir()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			http.Error(w, "stop", 400)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"translations\":[{\"id\":1,\"text\":\"이름은 丸\"}]}"}}]}`)
	}))
	defer srv.Close()
	cfg := Config{Provider: ProviderOpenRouter, APIKey: "mock", BaseURL: srv.URL, SourceLang: "ja", TargetLang: "ko", ChunkSize: 10, Concurrency: 1, TranslationRetryAttempts: 1, InputPath: filepath.Join(dir, "src.srt"), OutputPath: filepath.Join(dir, "dest.srt"), DetectResidue: true, ResidueScripts: "Han"}
	if err := os.WriteFile(cfg.InputPath, []byte("1\n00:00:01,000 --> 00:00:03,000\n名前は丸です\n"), 0600); err != nil {
		t.Fatal(err)
	}
	res, err := RunTranslation(context.Background(), cfg)
	if err == nil || res.RecoveryLogPath == "" || res.Cleanup != nil {
		t.Fatalf("%+v %v", res, err)
	}
	log, err := recovery.LoadSessionLog(res.RecoveryLogPath)
	if err != nil || !log.ResidueDetectOnly {
		t.Fatal(log, err)
	}
	cfg.LogPath = res.RecoveryLogPath
	cfg.DetectResidue = false
	cfg.RepairResidue = true
	fixed, err := RunRepair(context.Background(), cfg)
	if err != nil || fixed.Cleanup == nil || fixed.Cleanup.Detected != 1 || fixed.Cleanup.Requests != 0 || n.Load() != 2 {
		t.Fatalf("%+v %v calls=%d", fixed, err, n.Load())
	}
}
