package pipeline

import (
	"testing"

	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/srt"
)

func TestSharedSentenceAwarePlanAndRecovery(t *testing.T) {
	rows := make([]srt.Segment, 112)
	for i := range rows {
		rows[i] = srt.Segment{ID: i + 1, Lines: []string{"text"}}
	}
	rows[101].Lines = []string{"終わり｡"}
	for _, provider := range []string{ProviderGemini, ProviderOpenAI, ProviderOpenRouter, ProviderLocal} {
		t.Run(provider, func(t *testing.T) {
			cfg, _ := (Config{Provider: provider, APIKey: "mock", ChunkSize: 100, ContextSize: 5, Concurrency: 1, SentenceAwareChunks: true}).Normalize()
			if err := cfg.Validate(); err != nil {
				t.Fatal(err)
			}
			_, p, err := chunker.PlanChunks(rows, cfg.ChunkPlanOptions())
			if err != nil || len(p.Chunks) != 2 || p.Chunks[0].EndID != 102 {
				t.Fatalf("unexpected plan %+v, %v", p, err)
			}
			log := recovery.SessionLog{
				LogVersion: recovery.CurrentLogVersion,
				Provider:   provider,
				InputPath:  "in.srt", OutputPath: "out.srt",
				InputHash: "sha256:a", SegmentsChecksum: "sha256:b",
				Model: cfg.Model, MaxTokens: cfg.MaxTokens, RequestSettings: requestSettings(cfg),
				SourceLang: "ja", TargetLang: "ko",
				ChunkSize: cfg.ChunkSize, ContextSize: cfg.ContextSize, Concurrency: cfg.Concurrency,
				SentenceAwareChunks:  cfg.SentenceAwareChunks,
				ChunkBoundaryPlanner: cfg.ChunkBoundaryPlanner,
				MinChunkSize:         cfg.MinChunkSize, MaxChunkSize: cfg.MaxChunkSize,
				ChunkPlan: &p, TotalChunks: len(p.Chunks),
				FailedChunks: []int{1}, Status: "Partial",
			}
			if err := log.Validate(); err != nil {
				t.Fatal(err)
			}
			chunks, err := chunker.ChunksFromPlan(rows, 5, *log.ChunkPlan)
			if err != nil || chunks[1].Target[0].ID != 103 || chunks[1].Context.Before[0].ID != 98 {
				t.Fatalf("incorrect resume: %v", err)
			}
			cfg.ChunkBoundaryPlanner = ChunkBoundaryPlannerOff
			cfg, _ = cfg.Normalize()
			if cfg.ChunkPlanOptions().EnableSentenceAware {
				t.Error("off ignored")
			}
		})
	}
}
