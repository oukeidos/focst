package pipeline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/translation"
)

func TestMergeMappingsNamesOverrideGlossary(t *testing.T) {
	got := mergeMappings(
		map[string]string{
			"架空田一郎": "가공다 이치로",
			"合成都市":  "합성 도시",
		},
		map[string]string{
			"架空田一郎": "수동 이치로",
		},
	)
	if got["架空田一郎"] != "수동 이치로" {
		t.Fatalf("names override did not win: %+v", got)
	}
	if got["合成都市"] != "합성 도시" {
		t.Fatalf("glossary-only mapping missing: %+v", got)
	}
}

func TestMappingOverrideCount(t *testing.T) {
	got := mappingOverrideCount(
		map[string]string{
			"架空田一郎": "가공다 이치로",
			"合成都市":  "합성 도시",
		},
		map[string]string{
			"架空田一郎": "수동 이치로",
			"仮想海":   "가상 바다",
		},
	)
	if got != 1 {
		t.Fatalf("mappingOverrideCount = %d, want 1", got)
	}
}

func TestRunTranslationAutoGlossaryInjectsWithoutSavingByDefault(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := writeSyntheticSRT(t, tmpDir)
	outputPath := filepath.Join(tmpDir, "out.srt")
	defaultGlossaryPath := filepath.Join(tmpDir, "out.glossary.json")
	defaultArtifactsDir := filepath.Join(tmpDir, "out.glossary")
	server := newPipelineGlossaryTestServer(t)
	defer server.Close()

	result, err := RunTranslation(context.Background(), Config{Provider: ProviderOpenRouter, APIKey: "test-key",
		InputPath:            inputPath,
		OutputPath:           outputPath,
		BaseURL:              server.URL + "/v1",
		Model:                "test-model",
		MaxTokens:            8192,
		TranslationTimeout:   time.Second,
		ChunkSize:            2,
		ContextSize:          0,
		Concurrency:          1,
		SentenceAwareChunks:  false,
		ChunkBoundaryPlanner: ChunkBoundaryPlannerOff,
		NoPreprocess:         true,
		NoPostprocess:        true,
		SourceLang:           "ja",
		TargetLang:           "ko",
		Overwrite:            true,
		AutoGlossary:         true,
		WindowedGlossary:     true,
		GlossaryRuns:         1,
		GlossaryWindowChunks: 3,
	})
	if err != nil {
		t.Fatalf("RunTranslation failed: %v", err)
	}
	if result.Status != TranslationStatusSuccess {
		t.Fatalf("status = %s, want success", result.Status)
	}
	server.assertCounts(t, 1, 1, 1)
	if !server.systemPromptContains("- 架空田一郎 -> 가공다 이치로") {
		t.Fatalf("translation system prompt did not include generated glossary mapping:\n%s", server.lastTranslationSystemPrompt())
	}
	if _, err := os.Stat(defaultGlossaryPath); !os.IsNotExist(err) {
		t.Fatalf("default glossary artifact should not be saved, stat err = %v", err)
	}
	if _, err := os.Stat(defaultArtifactsDir); !os.IsNotExist(err) {
		t.Fatalf("default glossary debug dir should not be created, stat err = %v", err)
	}
}

func TestRunTranslationAutoGlossarySavesAndInjectsWhenSavePathSet(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := writeSyntheticSRT(t, tmpDir)
	outputPath := filepath.Join(tmpDir, "out.srt")
	glossaryPath := filepath.Join(tmpDir, "out.glossary.json")
	artifactsDir := filepath.Join(tmpDir, "out.glossary")
	server := newPipelineGlossaryTestServer(t)
	defer server.Close()

	result, err := RunTranslation(context.Background(), Config{Provider: ProviderOpenRouter, APIKey: "test-key",
		InputPath:            inputPath,
		OutputPath:           outputPath,
		BaseURL:              server.URL + "/v1",
		Model:                "test-model",
		MaxTokens:            8192,
		TranslationTimeout:   time.Second,
		ChunkSize:            2,
		ContextSize:          0,
		Concurrency:          1,
		SentenceAwareChunks:  false,
		ChunkBoundaryPlanner: ChunkBoundaryPlannerOff,
		NoPreprocess:         true,
		NoPostprocess:        true,
		SourceLang:           "ja",
		TargetLang:           "ko",
		Overwrite:            true,
		AutoGlossary:         true,
		SaveGlossaryPath:     glossaryPath,
		GlossaryArtifactsDir: artifactsDir,
		WindowedGlossary:     true,
		GlossaryRuns:         1,
		GlossaryWindowChunks: 3,
	})
	if err != nil {
		t.Fatalf("RunTranslation failed: %v", err)
	}
	if result.Status != TranslationStatusSuccess {
		t.Fatalf("status = %s, want success", result.Status)
	}
	server.assertCounts(t, 1, 1, 1)
	if !server.systemPromptContains("- 架空田一郎 -> 가공다 이치로") {
		t.Fatalf("translation system prompt did not include generated glossary mapping:\n%s", server.lastTranslationSystemPrompt())
	}
	artifact, err := glossary.LoadArtifact(glossaryPath)
	if err != nil {
		t.Fatalf("generated glossary not loadable: %v", err)
	}
	if len(artifact.Entries) != 1 || artifact.Entries[0].Source != "架空田一郎" {
		t.Fatalf("unexpected generated artifact entries: %+v", artifact.Entries)
	}
	if artifact.RenderingSafetyFilter == nil || !artifact.RenderingSafetyFilter.Applied {
		t.Fatalf("generated artifact missing rendering safety filter metadata: %+v", artifact.RenderingSafetyFilter)
	}
	if _, err := os.Stat(filepath.Join(artifactsDir, "window_000", "run_001_prompt.txt")); err != nil {
		t.Fatalf("expected debug prompt artifact: %v", err)
	}
	if _, err := os.Stat(filepath.Join(artifactsDir, "rendering_safety_filter", "batch_001_prompt.txt")); err != nil {
		t.Fatalf("expected rendering safety filter artifact: %v", err)
	}
	out, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed to read output: %v", err)
	}
	if !strings.Contains(string(out), "번역 架空田一郎です") {
		t.Fatalf("output missing translated synthetic text:\n%s", string(out))
	}
}

func TestRunTranslationGlossaryFileReusesArtifactWithoutExtraction(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := writeSyntheticSRT(t, tmpDir)
	outputPath := filepath.Join(tmpDir, "out.srt")
	glossaryPath := filepath.Join(tmpDir, "existing.glossary.json")
	if err := glossary.SaveArtifact(glossaryPath, glossary.Artifact{
		Version:       1,
		PromptVersion: glossary.PromptVersion,
		SourceLang:    "ja",
		TargetLang:    "ko",
		Input: glossary.InputInfo{
			Path:                     "synthetic.srt",
			PreprocessedSegmentCount: 2,
			SegmentsChecksum:         "sha256:test",
		},
		Config: glossary.RunConfig{
			Model:                "test-model",
			BaseURL:              "http://127.0.0.1:9931/v1",
			MaxTokens:            8192,
			GlossaryRuns:         1,
			GlossaryWindowChunks: 3,
		},
		Entries: []glossary.Entry{{
			Source:        "架空田一郎",
			Rendering:     "기존 이치로",
			Confidence:    glossary.ConfidenceHigh,
			Votes:         map[string]int{"기존 이치로": 1},
			OccurrenceIDs: []int{1},
			WindowsSeen:   []int{0},
		}},
	}); err != nil {
		t.Fatalf("failed to save fixture glossary: %v", err)
	}
	server := newPipelineGlossaryTestServer(t)
	defer server.Close()

	result, err := RunTranslation(context.Background(), Config{Provider: ProviderOpenRouter, APIKey: "test-key",
		InputPath:            inputPath,
		OutputPath:           outputPath,
		BaseURL:              server.URL + "/v1",
		Model:                "test-model",
		MaxTokens:            8192,
		TranslationTimeout:   time.Second,
		ChunkSize:            2,
		ContextSize:          0,
		Concurrency:          1,
		SentenceAwareChunks:  false,
		ChunkBoundaryPlanner: ChunkBoundaryPlannerOff,
		NoPreprocess:         true,
		NoPostprocess:        true,
		SourceLang:           "ja",
		TargetLang:           "ko",
		Overwrite:            true,
		GlossaryPath:         glossaryPath,
	})
	if err != nil {
		t.Fatalf("RunTranslation failed: %v", err)
	}
	if result.Status != TranslationStatusSuccess {
		t.Fatalf("status = %s, want success", result.Status)
	}
	server.assertCounts(t, 0, 0, 1)
	if !server.systemPromptContains("- 架空田一郎 -> 기존 이치로") {
		t.Fatalf("translation system prompt did not include reused glossary mapping:\n%s", server.lastTranslationSystemPrompt())
	}
}

func TestRunGlossaryExtractionWritesArtifactWithoutTranslation(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := writeSyntheticSRT(t, tmpDir)
	glossaryPath := filepath.Join(tmpDir, "extract.glossary.json")
	artifactsDir := filepath.Join(tmpDir, "extract.glossary")
	server := newPipelineGlossaryTestServer(t)
	defer server.Close()

	result, err := RunGlossaryExtraction(context.Background(), Config{Provider: ProviderOpenRouter, APIKey: "test-key",
		InputPath:            inputPath,
		OutputPath:           glossaryPath,
		BaseURL:              server.URL + "/v1",
		Model:                "test-model",
		MaxTokens:            8192,
		TranslationTimeout:   time.Second,
		ChunkSize:            2,
		ContextSize:          0,
		Concurrency:          1,
		SentenceAwareChunks:  false,
		ChunkBoundaryPlanner: ChunkBoundaryPlannerOff,
		NoPreprocess:         true,
		SourceLang:           "ja",
		TargetLang:           "ko",
		Overwrite:            true,
		GlossaryArtifactsDir: artifactsDir,
		WindowedGlossary:     true,
		GlossaryRuns:         1,
		GlossaryWindowChunks: 3,
	})
	if err != nil {
		t.Fatalf("RunGlossaryExtraction failed: %v", err)
	}
	server.assertCounts(t, 1, 1, 0)
	if result.OutputPath != glossaryPath {
		t.Fatalf("output path = %q, want %q", result.OutputPath, glossaryPath)
	}
	artifact, err := glossary.LoadArtifact(glossaryPath)
	if err != nil {
		t.Fatalf("extracted glossary not loadable: %v", err)
	}
	if len(artifact.Entries) != 1 || artifact.Entries[0].Source != "架空田一郎" {
		t.Fatalf("unexpected extracted artifact entries: %+v", artifact.Entries)
	}
	if artifact.RenderingSafetyFilter == nil || !artifact.RenderingSafetyFilter.Applied {
		t.Fatalf("extracted artifact missing rendering safety filter metadata: %+v", artifact.RenderingSafetyFilter)
	}
	if _, err := os.Stat(filepath.Join(artifactsDir, "merged_glossary.json")); err != nil {
		t.Fatalf("expected merged debug artifact: %v", err)
	}
	if _, err := os.Stat(filepath.Join(artifactsDir, "merged_glossary.prefilter.json")); err != nil {
		t.Fatalf("expected prefilter debug artifact: %v", err)
	}
	if _, err := os.Stat(filepath.Join(artifactsDir, "rendering_safety_filter", "judgments.json")); err != nil {
		t.Fatalf("expected rendering safety filter judgments artifact: %v", err)
	}
}

func TestResolveRuntimeSessionLogFailsWhenGlossaryArtifactMissing(t *testing.T) {
	tmpDir := t.TempDir()
	inputPath := filepath.Join(tmpDir, "synthetic.srt")
	if err := os.WriteFile(inputPath, []byte("1\n00:00:01,000 --> 00:00:02,000\n架空田一郎です\n"), 0600); err != nil {
		t.Fatalf("failed to write input: %v", err)
	}
	logPath := filepath.Join(tmpDir, "out_recovery.json")
	_, err := resolveRuntimeSessionLog(logPath, &recovery.SessionLog{
		InputPath:    "synthetic.srt",
		GlossaryPath: "missing.glossary.json",
	})
	if err == nil || !strings.Contains(err.Error(), "glossary_path not found") {
		t.Fatalf("expected missing glossary artifact error, got %v", err)
	}
}

type pipelineGlossaryTestServer struct {
	failTranslation atomic.Bool
	*httptest.Server
	mu                       sync.Mutex
	glossaryRequests         int
	renderingSafetyRequests  int
	translationRequests      int
	translationSystemPrompts []string
}

func newPipelineGlossaryTestServer(t *testing.T) *pipelineGlossaryTestServer {
	return glossaryServer(t, ProviderOpenRouter)
}
func glossaryServer(t *testing.T, mode string) *pipelineGlossaryTestServer {
	t.Helper()
	state := &pipelineGlossaryTestServer{}
	state.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expectedKey := "Bearer test-key"
		if mode == ProviderLocal {
			expectedKey = ""
		}
		if r.Header.Get("Authorization") != expectedKey {
			http.Error(w, "missing auth", 401)
			return
		}
		if mode == ProviderLocal && r.URL.Path == "/v1/models" {
			_, _ = w.Write([]byte(`{"data":[{"id":"test-model"}]}`))
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		responseFormat, _ := payload["response_format"].(map[string]any)
		formatType, _ := responseFormat["type"].(string)
		messages, _ := payload["messages"].([]any)
		systemPrompt := messageContent(messages, 0)
		userPrompt := messageContent(messages, 1)

		w.Header().Set("Content-Type", "application/json")
		switch formatType {
		case "", "text":
			if (mode == ProviderLocal) != (formatType == "text") {
				t.Errorf("unexpected %s text request format %q", mode, formatType)
			}
			switch systemPrompt {
			case glossary.SystemPrompt:
				state.mu.Lock()
				state.glossaryRequests++
				state.mu.Unlock()
				writeChatContent(t, w, "| Source | Korean rendering |\n| --- | --- |\n| 架空田一郎 | 가공다 이치로 |\n", 5, 7)
			case glossary.RenderingSafetyFilterSystemPrompt:
				state.mu.Lock()
				state.renderingSafetyRequests++
				state.mu.Unlock()
				writeChatContent(t, w, "| Row | Expected strategy | Fit | Decision |\n| --- | --- | --- | --- |\n| 1 | name_form | fits | keep |\n", 3, 4)
			default:
				http.Error(w, "unexpected text system prompt", http.StatusBadRequest)
			}
		case "json_schema", "json_object":
			if (mode == ProviderLocal) != (formatType == "json_object") {
				t.Errorf("unexpected %s translation request format %q", mode, formatType)
			}
			state.mu.Lock()
			state.translationRequests++
			state.translationSystemPrompts = append(state.translationSystemPrompts, systemPrompt)
			state.mu.Unlock()
			if state.failTranslation.Load() {
				writeChatContent(t, w, `{"translations":[]}`, 2, 3)
				return
			}
			var req translation.RequestData
			if err := json.Unmarshal([]byte(userPrompt), &req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			resp := translation.ResponseData{}
			for _, segment := range req.Target {
				resp.Translations = append(resp.Translations, translation.TranslatedSegment{
					ID:         segment.ID,
					SourceText: segment.SourceText,
					Text:       "번역 " + segment.SourceText,
				})
			}
			content, err := json.Marshal(resp)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeChatContent(t, w, string(content), 11, 13)
		default:
			http.Error(w, "unexpected response_format", http.StatusBadRequest)
		}
	}))
	return state
}

func (s *pipelineGlossaryTestServer) assertCounts(t *testing.T, glossaryRequests, renderingSafetyRequests, translationRequests int) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.glossaryRequests != glossaryRequests || s.renderingSafetyRequests != renderingSafetyRequests || s.translationRequests != translationRequests {
		t.Fatalf("requests = glossary:%d rendering_safety:%d translation:%d, want glossary:%d rendering_safety:%d translation:%d", s.glossaryRequests, s.renderingSafetyRequests, s.translationRequests, glossaryRequests, renderingSafetyRequests, translationRequests)
	}
}

func (s *pipelineGlossaryTestServer) systemPromptContains(needle string) bool {
	return strings.Contains(s.lastTranslationSystemPrompt(), needle)
}

func (s *pipelineGlossaryTestServer) lastTranslationSystemPrompt() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.translationSystemPrompts) == 0 {
		return ""
	}
	return s.translationSystemPrompts[len(s.translationSystemPrompts)-1]
}

func messageContent(messages []any, index int) string {
	if index >= len(messages) {
		return ""
	}
	msg, _ := messages[index].(map[string]any)
	content, _ := msg["content"].(string)
	return content
}

func writeChatContent(t *testing.T, w http.ResponseWriter, content string, promptTokens, completionTokens int) {
	t.Helper()
	body := map[string]any{
		"choices": []map[string]any{{
			"message": map[string]any{
				"role":    "assistant",
				"content": content,
			},
		}},
		"usage": map[string]any{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
			"total_tokens":      promptTokens + completionTokens,
		},
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Fatalf("failed to write response: %v", err)
	}
}

func writeSyntheticSRT(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "synthetic.srt")
	content := `1
00:00:01,000 --> 00:00:02,000
架空田一郎です

2
00:00:03,000 --> 00:00:04,000
合成都市へ行く
`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("failed to write fixture srt: %v", err)
	}
	return path
}

func TestRecoveryGlossaryLifetime(t *testing.T) {
	for _, mode := range []string{ProviderOpenRouter, ProviderLocal} {
		t.Run(mode, func(t *testing.T) { testRecoveryGlossaryLifetime(t, mode) })
	}
}
func testRecoveryGlossaryLifetime(t *testing.T, mode string) {
	dir := t.TempDir()
	server := glossaryServer(t, mode)
	defer server.Close()
	server.failTranslation.Store(true)
	cfg := Config{Provider: mode, APIKey: "test-key", BaseURL: server.URL + "/v1", Model: "test-model", InputPath: writeSyntheticSRT(t, dir), OutputPath: filepath.Join(dir, "out.srt"), SourceLang: "ja", TargetLang: "ko", ChunkSize: 2, Concurrency: 1, NoPreprocess: true, NoPostprocess: true, AutoGlossary: true, WindowedGlossary: true, GlossaryRuns: 1, TranslationRetryAttempts: 1}
	result, err := RunTranslation(context.Background(), cfg)
	if err != nil || result.Status != TranslationStatusFailure {
		t.Fatalf("translation %+v %v", result, err)
	}
	path := result.RecoveryLogPath
	data, err := os.ReadFile(path + ".glossary.json")
	if err != nil {
		t.Fatal(err)
	}
	repair := Config{Provider: mode, LogPath: path, APIKey: cfg.APIKey, BaseURL: cfg.BaseURL, ForceRepair: true}
	if err := os.WriteFile(path+".glossary.json", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := RunRepair(context.Background(), repair); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("modified artifact: %v", err)
	}
	if err := os.WriteFile(path+".glossary.json", data, 0600); err != nil {
		t.Fatal(err)
	}
	server.failTranslation.Store(false)
	if _, err := RunRepair(context.Background(), repair); err != nil {
		t.Fatal(err)
	}
	server.assertCounts(t, 1, 1, 2)
	if !server.systemPromptContains("가공다 이치로") {
		t.Fatal("missing glossary on repair")
	}
	for _, file := range []string{path, path + ".glossary.json"} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("expected cleanup of %s: %v", file, err)
		}
	}
}
