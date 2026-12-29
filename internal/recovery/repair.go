package recovery

import (
	"context"
	"fmt"

	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translator"
)

// LoadInput verifies both the file and its preprocessed cues before a client
// is started. The same snapshot is used for translation and final cleanup.
func (log *SessionLog) LoadInput() ([]srt.Segment, error) {
	segments, inputHash, err := srt.LoadSnapshot(log.InputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load subtitle file: %w", err)
	}
	if inputHash != log.InputHash {
		return nil, fmt.Errorf("input file content mismatch: expected %s, got %s", log.InputHash, inputHash)
	}
	if err := srt.Validate(segments); err != nil {
		return nil, fmt.Errorf("invalid subtitle file: %w", err)
	}
	if !log.NoPreprocess {
		segments = srt.PreprocessForPathWithOptions(segments, log.SourceLang, log.InputPath, !log.NoLangPreprocess)
	}
	if sum := srt.SegmentsChecksumHex(segments); sum != log.SegmentsChecksum {
		return nil, fmt.Errorf("segment checksum mismatch: expected %s, got %s", log.SegmentsChecksum, sum)
	}
	return segments, nil
}

// Repair resumes from the verified snapshot. Never reopen the input after
// model startup, which may take long enough for an editor to replace it.
func Repair(ctx context.Context, tr *translator.Translator, log *SessionLog, segments []srt.Segment, resolvedOutputPath string, forceRepair bool, onProgress func(translator.TranslationProgress)) ([]srt.Segment, []int, error) {
	if forceRepair || len(log.FailedChunks) == log.TotalChunks {
		return tr.TranslateSRT(ctx, segments, onProgress)
	}

	results, sum, err := srt.LoadSnapshot(resolvedOutputPath)
	if err != nil {
		return nil, nil, fmt.Errorf("existing output could not be reused (%w). Use --force-repair to ignore existing output and re-translate", err)
	}
	if len(results) != len(segments) {
		return nil, nil, fmt.Errorf("existing output could not be reused (segment count mismatch: expected %d, got %d). Use --force-repair to ignore existing output and re-translate", len(segments), len(results))
	}
	if log.OutputHash != "" && sum != log.OutputHash {
		return nil, nil, fmt.Errorf("partial output changed while loading")
	}
	targetChunks := log.FailedChunks
	translated, newFailedChunks, err := tr.TranslateChunks(ctx, segments, targetChunks, onProgress)
	if err != nil && len(translated) == 0 {
		return nil, nil, err
	}

	// Keep earlier successes and merge only newly completed chunks.
	failedMap := make(map[int]bool)
	for _, idx := range newFailedChunks {
		failedMap[idx] = true
	}
	for _, chunkIdx := range targetChunks {
		if failedMap[chunkIdx] {
			continue
		}
		startIdx, endIdx, err := chunkBounds(log, chunkIdx, len(segments))
		if err != nil {
			return nil, nil, err
		}
		for i := startIdx; i < endIdx; i++ {
			results[i] = translated[i]
		}
	}

	return results, newFailedChunks, err
}

func chunkBounds(log *SessionLog, chunkIdx, segmentCount int) (int, int, error) {
	if log.ChunkPlan != nil {
		if chunkIdx < 0 || chunkIdx >= len(log.ChunkPlan.Chunks) {
			return 0, 0, fmt.Errorf("chunk index out of saved plan range: %d", chunkIdx)
		}
		chunk := log.ChunkPlan.Chunks[chunkIdx]
		if chunk.StartIndex < 0 || chunk.EndIndex < chunk.StartIndex || chunk.EndIndex > segmentCount {
			return 0, 0, fmt.Errorf("invalid saved chunk range for chunk %d: %d..%d", chunkIdx, chunk.StartIndex, chunk.EndIndex)
		}
		return chunk.StartIndex, chunk.EndIndex, nil
	}
	startIdx := chunkIdx * log.ChunkSize
	endIdx := startIdx + log.ChunkSize
	if startIdx < 0 || startIdx > segmentCount {
		return 0, 0, fmt.Errorf("chunk index out of range: %d", chunkIdx)
	}
	if endIdx > segmentCount {
		endIdx = segmentCount
	}
	return startIdx, endIdx, nil
}
