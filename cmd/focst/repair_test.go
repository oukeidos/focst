package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/translation"
)

func TestShouldPrintRepairStats(t *testing.T) {
	t.Run("empty_result", func(t *testing.T) {
		if shouldPrintRepairStats(pipeline.RepairResult{}) {
			t.Fatalf("expected false for empty result")
		}
	})

	t.Run("model_present", func(t *testing.T) {
		if !shouldPrintRepairStats(pipeline.RepairResult{Model: "gemini-3.8-flash"}) {
			t.Fatalf("expected true when model is present")
		}
	})

	t.Run("usage_present", func(t *testing.T) {
		result := pipeline.RepairResult{
			Usage: translation.UsageMetadata{TotalTokenCount: 42},
		}
		if !shouldPrintRepairStats(result) {
			t.Fatalf("expected true when usage is present")
		}
	})
}

func TestRunRepair_StatsPrinting(t *testing.T) {
	_, restoreKeys := withKeyStubs(t, false, "", "", "dummy-env-key")
	defer restoreKeys()

	prevRunRepairPipeline := runRepairPipeline
	prevPrintRepairStatsFunc := printRepairStatsFunc
	defer func() {
		runRepairPipeline = prevRunRepairPipeline
		printRepairStatsFunc = prevPrintRepairStatsFunc
	}()

	args := []string{filepath.Join(t.TempDir(), "session.json")}
	if err := os.WriteFile(args[0], []byte(`{"log_version":8,"max_tokens":32768,"provider":"gemini","request_settings":{},"model":"gemini-test","input_path":"in.srt","output_path":"out.srt","input_hash":"sha256:a","segments_checksum":"sha256:b","chunk_size":1,"concurrency":1,"source_lang":"ja","target_lang":"ko","failed_chunks":[0],"total_chunks":1,"status":"Failure"}`), 0600); err != nil {
		t.Fatal(err)
	}
	opts := &repairOptions{modeOptions: modeOptions{envOnly: true}}

	t.Run("early_failure_skips_stats", func(t *testing.T) {
		runRepairPipeline = func(_ context.Context, _ pipeline.Config) (pipeline.RepairResult, error) {
			return pipeline.RepairResult{}, errors.New("invalid recovery log")
		}
		statsCalls := 0
		printRepairStatsFunc = func(_ string, _ translation.UsageMetadata, _ translation.Timing, _ string) {
			statsCalls++
		}

		err := runRepair(newRepairCmd(), args, opts)
		if err == nil {
			t.Fatalf("expected error")
		}
		if statsCalls != 0 {
			t.Fatalf("expected stats to be skipped, got %d calls", statsCalls)
		}
	})

	t.Run("failure_with_usage_prints_stats", func(t *testing.T) {
		runRepairPipeline = func(_ context.Context, _ pipeline.Config) (pipeline.RepairResult, error) {
			return pipeline.RepairResult{
				Model: "gemini-3.8-flash",
				Usage: translation.UsageMetadata{TotalTokenCount: 100},
			}, errors.New("repair failed after api calls")
		}
		statsCalls := 0
		printRepairStatsFunc = func(_ string, _ translation.UsageMetadata, _ translation.Timing, _ string) {
			statsCalls++
		}

		err := runRepair(newRepairCmd(), args, opts)
		if err == nil {
			t.Fatalf("expected error")
		}
		if statsCalls != 1 {
			t.Fatalf("expected stats to be printed once, got %d calls", statsCalls)
		}
	})

	t.Run("failed_full_retry_reports_separate_log", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "new session.json")
		runRepairPipeline = func(_ context.Context, _ pipeline.Config) (pipeline.RepairResult, error) {
			return pipeline.RepairResult{RecoveryLogPath: path}, errors.New("partial retry")
		}
		cmd := newRepairCmd()
		var stderr bytes.Buffer
		cmd.SetErr(&stderr)
		forced := *opts
		forced.forceRepair = true
		if err := runRepair(cmd, args, &forced); err == nil || !bytes.Contains(stderr.Bytes(), []byte(path)) {
			t.Fatalf("missing retry log location: %v, %s", err, stderr.String())
		}
	})

	t.Run("success_prints_stats", func(t *testing.T) {
		runRepairPipeline = func(_ context.Context, _ pipeline.Config) (pipeline.RepairResult, error) {
			return pipeline.RepairResult{}, nil
		}
		statsCalls := 0
		printRepairStatsFunc = func(_ string, _ translation.UsageMetadata, _ translation.Timing, _ string) {
			statsCalls++
		}

		err := runRepair(newRepairCmd(), args, opts)
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
		if statsCalls != 1 {
			t.Fatalf("expected stats to be printed once, got %d calls", statsCalls)
		}
	})
}
