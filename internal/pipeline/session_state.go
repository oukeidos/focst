package pipeline

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/translator"
)

func checkInputSnapshot(path, expected string) error {
	current, err := recovery.HashFileHex(path)
	if err != nil {
		return fmt.Errorf("cannot verify the original input file: %w", err)
	}
	if current != expected {
		return fmt.Errorf("input file changed during translation. Restore the original file before resuming")
	}
	return nil
}

// Track attempt starts separately from successes. In a canceled parallel job
// some chunks will never have been submitted.
type chunkTracker struct {
	mu                sync.Mutex
	attempted, failed map[int]bool
	notify            func(translator.TranslationProgress)
}

func trackChunks(notify func(translator.TranslationProgress)) *chunkTracker {
	return &chunkTracker{failed: map[int]bool{}, attempted: map[int]bool{}, notify: notify}
}

func (t *chunkTracker) observe(p translator.TranslationProgress) {
	if p.State == translator.StateStarted || p.State == translator.StateFailed {
		t.mu.Lock()
		t.attempted[p.ChunkIndex] = true
		t.failed[p.ChunkIndex] = p.State == translator.StateFailed
		t.mu.Unlock()
	}
	if t.notify != nil {
		t.notify(p)
	}
}

func (t *chunkTracker) record(log *recovery.SessionLog, canceled bool) {
	states := make([]string, log.TotalChunks)
	for i := range states {
		states[i] = "completed"
	}
	for _, i := range log.FailedChunks {
		switch {
		case t.failed[i]:
			states[i] = "failed"
		case t.attempted[i] && canceled:
			states[i] = "interrupted"
		case t.attempted[i]:
			states[i] = "failed"
		case len(log.ChunkStates) == len(states) && log.ChunkStates[i] != "completed":
			states[i] = log.ChunkStates[i]
		default:
			states[i] = "pending"
		}
	}
	log.ChunkStates = states
}

func mappingID(names map[string]string) string {
	if len(names) == 0 {
		return ""
	}
	b, _ := json.Marshal(names)
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}

func localSummary(c Config) string {
	if c.Provider != ProviderLocal {
		return ""
	}
	l := c.LlamaServer
	if l.Mode == "external" || l.Mode == "" {
		return "external"
	}
	return fmt.Sprintf("%s / %s · ctx %d · slots %d · MTP %t · KV %s · reasoning %s", l.Mode, filepath.Base(l.ModelPath), l.CtxSize, l.Parallel, l.MTP, l.CacheType, l.Reasoning)
}
