package chunker

import (
	"fmt"

	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/srt"
)

const (
	PlannerFixed         = "fixed"
	PlannerDeterministic = "deterministic"

	PunctuationStrongTerminal = "strong_terminal"
	PunctuationWeakTerminal   = "weak_terminal"
	PunctuationNonterminal    = "nonterminal"
	PunctuationFinal          = "final"
)

// PlanOptions controls sentence-aware chunk boundary selection.
type PlanOptions struct {
	NominalSize         int
	MinSize             int
	MaxSize             int
	ContextSize         int
	EnableSentenceAware bool
}

// ChunkPlan stores the exact chunk boundaries used for a translation session.
type ChunkPlan struct {
	Chunks []PlannedChunk `json:"chunks"`
}

// PlannedChunk is one target chunk in a reproducible chunk plan.
type PlannedChunk struct {
	Index               int    `json:"index"`
	StartIndex          int    `json:"start_index"`
	EndIndex            int    `json:"end_index"`
	StartID             int    `json:"start_id"`
	EndID               int    `json:"end_id"`
	NominalEndID        int    `json:"nominal_end_id"`
	Planner             string `json:"planner"`
	PunctuationClass    string `json:"punctuation_class,omitempty"`
	SplitReason         string `json:"split_reason,omitempty"`
	Confidence          string `json:"confidence,omitempty"`
	AllowedMinEndID     int    `json:"allowed_min_end_id,omitempty"`
	AllowedMaxEndID     int    `json:"allowed_max_end_id,omitempty"`
	DistanceFromNominal int    `json:"distance_from_nominal"`
}

// PlanChunks builds chunks using fixed chunking or sentence-aware chunking.
func PlanChunks(segments []srt.Segment, opts PlanOptions) ([]Chunk, ChunkPlan, error) {
	if opts.NominalSize <= 0 {
		return nil, ChunkPlan{}, fmt.Errorf("nominal chunk size must be greater than 0")
	}
	if opts.ContextSize < 0 {
		return nil, ChunkPlan{}, fmt.Errorf("context size must be 0 or greater")
	}
	if !opts.EnableSentenceAware {
		chunks := SplitIntoChunks(segments, opts.NominalSize, opts.ContextSize)
		return chunks, PlanFromChunks(chunks, PlannerFixed, opts.NominalSize), nil
	}
	normalized, err := normalizeOptions(opts)
	if err != nil {
		return nil, ChunkPlan{}, err
	}
	plan := buildSentenceAwarePlan(segments, normalized)
	chunks, err := ChunksFromPlan(segments, normalized.ContextSize, plan)
	if err != nil {
		return nil, ChunkPlan{}, err
	}
	return chunks, plan, nil
}

// PlanFromChunks records a fixed chunk plan.
func PlanFromChunks(chunks []Chunk, planner string, nominalSize int) ChunkPlan {
	plan := ChunkPlan{Chunks: make([]PlannedChunk, 0, len(chunks))}
	for _, chunk := range chunks {
		pc := plannedChunkFromRange(chunk.Index, chunk.StartIndex, chunk.EndIndex, chunk.EndIndex, chunksSegments(chunk), planner, "")
		plan.Chunks = append(plan.Chunks, pc)
	}
	return plan
}

func chunksSegments(chunk Chunk) []srt.Segment {
	return chunk.Target
}

// ChunksFromPlan reconstructs translation chunks and context from a saved plan.
func ChunksFromPlan(segments []srt.Segment, contextSize int, plan ChunkPlan) ([]Chunk, error) {
	if contextSize < 0 {
		return nil, fmt.Errorf("context size must be 0 or greater")
	}
	chunks := make([]Chunk, 0, len(plan.Chunks))
	for i, pc := range plan.Chunks {
		if pc.Index != i {
			return nil, fmt.Errorf("chunk plan index mismatch at %d: got %d", i, pc.Index)
		}
		if pc.StartIndex < 0 || pc.EndIndex < pc.StartIndex || pc.EndIndex > len(segments) {
			return nil, fmt.Errorf("invalid chunk plan range at %d: %d..%d", i, pc.StartIndex, pc.EndIndex)
		}
		if pc.StartIndex == pc.EndIndex {
			return nil, fmt.Errorf("empty chunk plan range at %d", i)
		}
		beforeStart := pc.StartIndex - contextSize
		if beforeStart < 0 {
			beforeStart = 0
		}
		afterEnd := pc.EndIndex + contextSize
		if afterEnd > len(segments) {
			afterEnd = len(segments)
		}
		chunks = append(chunks, Chunk{
			Index:      i,
			StartIndex: pc.StartIndex,
			EndIndex:   pc.EndIndex,
			Target:     segments[pc.StartIndex:pc.EndIndex],
			Context: BeforeAfterContext{
				Before: segments[beforeStart:pc.StartIndex],
				After:  segments[pc.EndIndex:afterEnd],
			},
		})
	}
	return chunks, nil
}

func normalizeOptions(opts PlanOptions) (PlanOptions, error) {
	if opts.MinSize <= 0 {
		opts.MinSize = opts.NominalSize
	}
	if opts.MaxSize <= 0 {
		opts.MaxSize = opts.NominalSize
	}
	if opts.MinSize > opts.MaxSize {
		return opts, fmt.Errorf("min chunk size %d is greater than max chunk size %d", opts.MinSize, opts.MaxSize)
	}
	if opts.NominalSize < opts.MinSize || opts.NominalSize > opts.MaxSize {
		return opts, fmt.Errorf("nominal chunk size %d must be inside range %d..%d", opts.NominalSize, opts.MinSize, opts.MaxSize)
	}
	return opts, nil
}

func buildSentenceAwarePlan(segments []srt.Segment, opts PlanOptions) ChunkPlan {
	plan := ChunkPlan{}
	signals := boundarySignals(segments)
	for start := 0; start < len(segments); {
		remaining := len(segments) - start
		if remaining <= opts.MaxSize {
			end := len(segments)
			pc := plannedChunkFromAbsoluteRange(len(plan.Chunks), start, end, min(start+opts.NominalSize, end), segments, PlannerFixed, PunctuationFinal)
			pc.SplitReason = "final chunk"
			plan.Chunks = append(plan.Chunks, pc)
			break
		}

		minEnd := start + opts.MinSize
		maxEnd := start + opts.MaxSize
		nominalEnd := start + opts.NominalSize

		chosenEnd := chooseBoundary(signals, minEnd, maxEnd, nominalEnd)
		signal := signals[chosenEnd]
		pc := plannedChunkFromAbsoluteRange(len(plan.Chunks), start, chosenEnd, nominalEnd, segments, PlannerDeterministic, signal.punctuation)
		pc.AllowedMinEndID = segments[minEnd-1].ID
		pc.AllowedMaxEndID = segments[maxEnd-1].ID
		pc.Confidence = signal.confidence()
		pc.SplitReason = fmt.Sprintf("punctuation=%s gap_ms=%d score=%d", signal.punctuation, signal.gap, signal.score)
		plan.Chunks = append(plan.Chunks, pc)
		logBoundary(pc)
		start = chosenEnd
	}
	return plan
}

func plannedChunkFromRange(index, startIndex, endIndex, nominalEndIndex int, target []srt.Segment, planner, punctuationClass string) PlannedChunk {
	pc := PlannedChunk{
		Index:            index,
		StartIndex:       startIndex,
		EndIndex:         endIndex,
		Planner:          planner,
		PunctuationClass: punctuationClass,
	}
	if len(target) > 0 {
		pc.StartID = target[0].ID
		pc.EndID = target[len(target)-1].ID
		pc.NominalEndID = pc.EndID
	}
	return pc
}

func plannedChunkFromAbsoluteRange(index, startIndex, endIndex, nominalEndIndex int, segments []srt.Segment, planner, punctuationClass string) PlannedChunk {
	target := segments[startIndex:endIndex]
	pc := plannedChunkFromRange(index, startIndex, endIndex, nominalEndIndex, target, planner, punctuationClass)
	if nominalEndIndex > startIndex && nominalEndIndex <= len(segments) {
		pc.NominalEndID = segments[nominalEndIndex-1].ID
		pc.DistanceFromNominal = endIndex - nominalEndIndex
	}
	return pc
}

func logBoundary(pc PlannedChunk) {
	logger.Info("Chunk boundary planned",
		"event", "chunk_boundary_planned",
		"index", pc.Index,
		"start_id", pc.StartID,
		"end_id", pc.EndID,
		"nominal_end_id", pc.NominalEndID,
		"planner", pc.Planner,
		"confidence", pc.Confidence,
		"reason", pc.SplitReason,
		"punctuation_class", pc.PunctuationClass,
		"distance_from_nominal", pc.DistanceFromNominal,
		"allowed_min_end_id", pc.AllowedMinEndID,
		"allowed_max_end_id", pc.AllowedMaxEndID,
	)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
