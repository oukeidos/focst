package pipeline

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/translator"
)

// One worker and one cue per request make the failure boundary deterministic.
func twoCueJob(t *testing.T) (Config, *pipelineGlossaryTestServer) {
	t.Helper()
	dir := t.TempDir()
	server := glossaryServer(t, ProviderLocal)
	t.Cleanup(server.Close)
	cfg := Config{
		InputPath: writeSyntheticSRT(t, dir), OutputPath: filepath.Join(dir, "out.srt"),
		Provider: ProviderLocal, Model: "test-model", BaseURL: server.URL + "/v1",
		SourceLang: "ja", TargetLang: "ko", ChunkSize: 1, Concurrency: 1,
		TranslationRetryAttempts: 1, DetectResidue: true, ResidueScripts: "auto",
	}
	return cfg, server
}

func checkpointBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestInitialInputChangesWhileTranslating(t *testing.T) {
	for _, partial := range []bool{false, true} {
		name := "complete"
		if partial {
			name = "partial"
		}
		t.Run(name, func(t *testing.T) {
			cfg, server := twoCueJob(t)
			original := checkpointBytes(t, cfg.InputPath)
			cfg.Overwrite = true
			if err := os.WriteFile(cfg.OutputPath, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg.OnProgress = func(p translator.TranslationProgress) {
				if p.State == translator.StateCompleted && p.ChunkIndex == 0 {
					if err := os.WriteFile(cfg.InputPath, bytes.ReplaceAll(original, []byte("合成都市"), []byte("別の町")), 0600); err != nil {
						t.Error(err)
					}
					server.failTranslation.Store(partial)
				}
			}
			result, err := RunTranslation(context.Background(), cfg)
			if err == nil || !strings.Contains(err.Error(), "input file changed") || result.Status == TranslationStatusSuccess {
				t.Fatalf("source edit not reported: %+v %v", result, err)
			}
			if string(checkpointBytes(t, cfg.OutputPath)) != "keep" || !bytes.Contains(checkpointBytes(t, result.OutputPath), []byte("번역")) {
				t.Fatal("previous output or translated cues lost")
			}
			if !partial {
				return
			}
			cfg.LogPath, cfg.OnProgress = result.RecoveryLogPath, nil
			server.failTranslation.Store(false)
			if _, err := RunRepair(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "input file content mismatch") {
				t.Fatalf("accepted a different source: %v", err)
			}
			if err := os.WriteFile(cfg.InputPath, original, 0600); err != nil {
				t.Fatal(err)
			}
			resumed, err := RunRepair(context.Background(), cfg)
			if err != nil || resumed.OutputPath != result.OutputPath || resumed.Status != TranslationStatusSuccess {
				t.Fatalf("restoring the original should allow resume: %+v %v", resumed, err)
			}
			server.assertCounts(t, 0, 0, 3)
		})
	}
}

type editingServer struct{ edit func() }

func (s editingServer) Ensure(_ context.Context, cfg llamaserver.LaunchConfig) (llamaserver.ManagedServer, func(context.Context) error, error) {
	s.edit()
	return llamaserver.ManagedServer{BaseURL: cfg.BaseURL}, nil, nil
}

func TestRepairRejectsInputChanges(t *testing.T) {
	for _, stage := range []string{"startup", "request", "cleanup"} {
		t.Run(stage, func(t *testing.T) {
			cfg, server := twoCueJob(t)
			cfg.OnProgress = func(p translator.TranslationProgress) {
				if p.State == translator.StateCompleted {
					server.failTranslation.Store(true)
				}
			}
			initial, err := RunTranslation(context.Background(), cfg)
			if err != nil || initial.Status != TranslationStatusPartialSuccess {
				t.Fatal(initial, err)
			}
			server.failTranslation.Store(false)
			cfg.LogPath, cfg.OnProgress = initial.RecoveryLogPath, nil
			log, partial := checkpointBytes(t, cfg.LogPath), checkpointBytes(t, cfg.OutputPath)
			original := checkpointBytes(t, cfg.InputPath)
			edit := func() {
				changed := bytes.ReplaceAll(original, []byte("合成都市"), []byte("別の町"))
				if err := os.WriteFile(cfg.InputPath, changed, 0600); err != nil {
					t.Error(err)
				}
			}
			switch stage {
			case "startup":
				cfg.LlamaManager = editingServer{edit}
			case "request":
				cfg.OnProgress = func(p translator.TranslationProgress) {
					if p.State == translator.StateStarted {
						edit()
					}
				}
			case "cleanup":
				cfg.OnCleanup = func(int, int) { edit() }
			}
			result, err := RunRepair(context.Background(), cfg)
			if err == nil || !strings.Contains(err.Error(), "input file changed") || result.RecoveryLogPath != "" || result.Status == TranslationStatusSuccess {
				t.Fatal(result, err)
			}
			if !bytes.Equal(log, checkpointBytes(t, cfg.LogPath)) || !bytes.Equal(partial, checkpointBytes(t, cfg.OutputPath)) {
				t.Fatal("edited source invalidated previous session")
			}
			if stage == "startup" {
				server.assertCounts(t, 0, 0, 2)
			} else {
				saved := checkpointBytes(t, result.OutputPath)
				if bytes.Contains(saved, []byte("別の町")) || !bytes.Contains(saved, []byte("번역 合成都市")) {
					t.Fatal("saved copy mixed two source versions")
				}
			}
		})
	}
}

func TestForcedRepairPreservesOriginalOnFailure(t *testing.T) {
	cfg, server := twoCueJob(t)
	cfg.AutoGlossary, cfg.WindowedGlossary, cfg.GlossaryRuns = true, true, 1
	cfg.OnProgress = func(p translator.TranslationProgress) {
		if p.State == translator.StateCompleted {
			server.failTranslation.Store(true)
		}
	}
	initial, err := RunTranslation(context.Background(), cfg)
	if err != nil || initial.Status != TranslationStatusPartialSuccess {
		t.Fatal(initial, err)
	}
	cfg.LogPath, cfg.ForceRepair, cfg.OnProgress = initial.RecoveryLogPath, true, nil
	original := map[string][]byte{}
	for _, path := range []string{cfg.OutputPath, cfg.LogPath, cfg.LogPath + ".glossary.json"} {
		original[path] = checkpointBytes(t, path)
	}
	checkOriginal := func() {
		t.Helper()
		for path, data := range original {
			if !bytes.Equal(data, checkpointBytes(t, path)) {
				t.Errorf("original changed: %s", path)
			}
		}
	}
	failed, err := RunRepair(context.Background(), cfg)
	if err == nil || failed.OutputPath != "" || failed.RecoveryLogPath != "" || failed.FailedChunks != 2 {
		t.Fatal(failed, err)
	}
	checkOriginal()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg.OnProgress = func(p translator.TranslationProgress) {
		if p.State == translator.StateStarted {
			cancel()
		}
	}
	stopped, err := RunRepair(ctx, cfg)
	if !errors.Is(err, context.Canceled) || stopped.OutputPath != "" || stopped.RecoveryLogPath != "" {
		t.Fatal(stopped, err)
	}
	checkOriginal()
	// This time the previously completed cue fails, but cue 2 succeeds.
	cfg.OnProgress = func(p translator.TranslationProgress) {
		if p.State == translator.StateStarted {
			server.failTranslation.Store(p.ChunkIndex == 0)
		}
	}
	retry, err := RunRepair(context.Background(), cfg)
	if err == nil || retry.Status != TranslationStatusPartialSuccess || retry.OutputPath == cfg.OutputPath || retry.RecoveryLogPath == cfg.LogPath {
		t.Fatal(retry, err)
	}
	checkOriginal()
	log, err := recovery.LoadSessionLog(retry.RecoveryLogPath)
	if err != nil || len(log.FailedChunks) != 1 || log.FailedChunks[0] != 0 || log.GlossaryPath != filepath.Base(retry.RecoveryLogPath)+".glossary.json" {
		t.Fatal(log, err)
	}
	// Completing one session must not delete the other's temporary glossary.
	cfg.ForceRepair, cfg.OnProgress = false, nil
	for _, path := range []string{retry.RecoveryLogPath, initial.RecoveryLogPath} {
		cfg.LogPath = path
		result, err := RunRepair(context.Background(), cfg)
		if err != nil || result.Status != TranslationStatusSuccess || result.RecoveryLogPath != "" {
			t.Fatal(result, err)
		}
		if bytes.Count(checkpointBytes(t, result.OutputPath), []byte("번역")) != 2 {
			t.Fatal("resume lost cues")
		}
		for _, file := range []string{path, path + ".glossary.json"} {
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Errorf("finished session left %s", file)
			}
		}
		if path == retry.RecoveryLogPath {
			checkOriginal()
		}
	}
	server.assertCounts(t, 1, 1, 8)
}
