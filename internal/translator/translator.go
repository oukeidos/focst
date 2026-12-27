package translator

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

func normalizeLines(lines ...string) []string {
	var result []string
	for _, line := range lines {
		if line == "" {
			continue
		}
		// Replace literal \n with actual newline
		normalized := strings.ReplaceAll(line, "\\n", "\n")
		// Split by actual newlines
		parts := strings.Split(normalized, "\n")
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				result = append(result, trimmed)
			}
		}
	}
	return result
}

const lineGuidance = "\n- Use one line for short subtitles. Use at most two lines per segment, breaking naturally or at a speaker change with a newline in 'text'."

func outputRule(sourceName, targetName string, op language.Operation) string {
	if op != "" {
		return fmt.Sprintf("In 'text', apply only the changes needed for %s to %s. Keep already correct text unchanged and preserve names, tone, punctuation and line breaks where possible.", op, targetName)
	}
	return fmt.Sprintf("Write ONLY the %s translation; do not include the %s source text.", targetName, sourceName)
}

// TextSystemPrompt generates a language-specific system prompt.
func TextSystemPrompt(sourceName, targetName string) string {
	return localPrompt(sourceName, targetName, "")
}

func localPrompt(sourceName, targetName string, op language.Operation) string {
	return fmt.Sprintf(`You are a professional %s to %s translator specializing in subtitles.
Translate the provided %s subtitle segments into %s.

1. Input Structure:
- The input is provided in JSON format with 'context_before', 'target', and 'context_after'.
- 'target': Contains the segments you must translate.
- Each segment has:
  - 'id': The segment ID.
  - 'source_text': The source text for that segment.
- 'context_before' and 'context_after': Provided for context only. Do NOT translate them or include them in the output.

2. Output Structure:
- The output MUST be a JSON object with a 'translations' field, containing an array of objects.
- Each object in the array must have:
  - 'id': The ID from the same input target segment.
  - 'source_text': The exact source_text from the same input target segment.
  - 'text': The translated subtitle segment.
- Return exactly one output object for each target segment.
- Do not add any other fields.
- Respond ONLY with the JSON object.

3. Rules:
- Maintain the original tone and context.
- For each object, first copy the exact target source text into 'source_text', then translate only that same 'source_text' value into 'text'.
- The output 'source_text' field must exactly match the input target segment's 'source_text', with no added or removed text.
- The 'text' field must translate the full meaning of only the 'source_text' field in the same object.
- Do not omit meaningful source_text content.
- Do not move words, clauses, speaker turns, sentence endings, or meaning between IDs.
- Use context only to resolve meaning and pronouns.
- Adjacent target segments may form one sentence; keep them readable while preserving one output object per target id.
- Do not translate, summarize, continue, or copy any content that appears only in 'context_before' or 'context_after'.
- Never let context-only names, numbers, places, events, or clauses enter the output text for target ids.
- Follow **Standard Cinematic Subtitle Punctuation** for %s.
- %s
- Do NOT use "/" as a line-break substitute in subtitle text.`,
		sourceName, targetName, sourceName, targetName, targetName, outputRule(sourceName, targetName, op)) + lineGuidance
}

// GetSystemPromptWithoutSourceEcho generates a translation prompt whose response
// contract omits the source_text echo field.
func GetSystemPromptWithoutSourceEcho(sourceName, targetName string) string {
	return cloudPrompt(sourceName, targetName, "")
}

func cloudPrompt(sourceName, targetName string, op language.Operation) string {
	return fmt.Sprintf(`You are a professional %s to %s translator specializing in subtitles.
Translate the provided %s subtitle segments into %s.

1. Input Structure:
- The input is provided in JSON format with 'context_before', 'target', and 'context_after'.
- 'target': Contains the segments you must translate.
- Each segment has:
  - 'id': The segment ID.
  - 'source_text': The source text for that segment.
- 'context_before' and 'context_after': Provided for context only. Do NOT translate them or include them in the output.

2. Output Structure:
- The output MUST be a JSON object with a 'translations' field, containing an array of objects.
- Each object in the array must have:
  - 'id': The ID from the same input target segment.
  - 'text': The translated subtitle segment.
- Return exactly one output object for each target segment.
- Do not add 'source_text' or any other fields.
- Respond ONLY with the JSON object.

3. Rules:
- Maintain the original tone and context.
- Translate the full meaning of each target segment's 'source_text' into that same object's 'text'.
- Do not move words, clauses, speaker turns, sentence endings, or meaning between IDs.
- Use context only to resolve meaning and pronouns.
- Adjacent target segments may form one sentence; keep them readable while preserving one output object per target id.
- Do not translate, summarize, continue, or copy any content that appears only in 'context_before' or 'context_after'.
- Never let context-only names, numbers, places, events, or clauses enter the output text for target ids.
- Follow **Standard Cinematic Subtitle Punctuation** for %s.
- %s
- Do NOT use "/" as a line-break substitute in subtitle text.`,
		sourceName, targetName, sourceName, targetName, targetName, outputRule(sourceName, targetName, op)) + lineGuidance
}

// Translator orchestrates the translation process.
type Translator struct {
	client            translation.Translator
	chunkSize         int
	contextSize       int
	concurrency       int
	planOptions       chunker.PlanOptions
	savedPlan         *chunker.ChunkPlan
	lastPlan          chunker.ChunkPlan
	usage             translation.UsageMetadata
	usageMu           sync.Mutex
	retryPolicy       RetryPolicy
	requestTimeout    time.Duration
	cloudGlossary     []glossary.Entry
	namesMapping      map[string]string
	srcLang           language.Language
	tgtLang           language.Language
	requireSourceEcho bool
	promptCPL         bool
	instructions      string
}

type RetryPolicy struct {
	MaxAttempts int
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
	Jitter      time.Duration
}

func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: 3,
		BaseBackoff: 2 * time.Second,
		MaxBackoff:  60 * time.Second,
		Jitter:      1 * time.Second,
	}
}

func (p RetryPolicy) Normalize() RetryPolicy {
	defaults := DefaultRetryPolicy()
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = defaults.MaxAttempts
	}
	if p.BaseBackoff <= 0 {
		p.BaseBackoff = defaults.BaseBackoff
	}
	if p.MaxBackoff <= 0 {
		p.MaxBackoff = defaults.MaxBackoff
	}
	if p.Jitter < 0 {
		p.Jitter = 0
	}
	if p.MaxBackoff < p.BaseBackoff {
		p.MaxBackoff = p.BaseBackoff
	}
	return p
}

// NewTextTranslator creates a new Translator instance.
func NewTextTranslator(client translation.Translator, chunkSize, contextSize, concurrency int, srcLang, tgtLang language.Language) (*Translator, error) {
	if chunkSize <= 0 {
		return nil, fmt.Errorf("chunkSize must be greater than 0, got %d", chunkSize)
	}
	if concurrency <= 0 {
		return nil, fmt.Errorf("concurrency must be greater than 0, got %d", concurrency)
	}
	return &Translator{
		client:      client,
		chunkSize:   chunkSize,
		contextSize: contextSize,
		concurrency: concurrency,
		planOptions: chunker.PlanOptions{
			NominalSize:         chunkSize,
			MinSize:             chunkSize,
			MaxSize:             chunkSize,
			ContextSize:         contextSize,
			EnableSentenceAware: false,
		},
		srcLang:     srcLang,
		tgtLang:     tgtLang,
		retryPolicy: DefaultRetryPolicy(),
	}, nil
}

func (t *Translator) SetInstructions(text string) { t.instructions = strings.TrimSpace(text) }

func (t *Translator) SetPromptCPL(enabled bool) { t.promptCPL = enabled }

// SetRequestTimeout limits each attempt, not queueing, backoff or the entire job.
func (t *Translator) SetRequestTimeout(timeout time.Duration) {
	t.requestTimeout = timeout
}

func (t *Translator) translateAttempt(ctx context.Context, req translation.RequestData) (*translation.ResponseData, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if t.requestTimeout <= 0 {
		return t.client.Translate(ctx, req)
	}
	attempt, cancel := context.WithTimeout(ctx, t.requestTimeout)
	defer cancel()
	resp, err := t.client.Translate(attempt, req)
	if err != nil && ctx.Err() == nil && attempt.Err() == context.DeadlineExceeded {
		// SDKs can wrap an expired attempt as cancellation or a generic transport error.
		return resp, apperrors.New(apperrors.KindTransient, "Translation request timed out.", context.DeadlineExceeded)
	}
	return resp, err
}

func (t *Translator) SetRetryPolicy(policy RetryPolicy) {
	t.retryPolicy = policy.Normalize()
}

func (t *Translator) SetSourceEchoRequired(required bool) {
	t.requireSourceEcho = required
}

// SetChunkPlanning configures sentence-aware chunk planning.
func (t *Translator) SetChunkPlanning(options chunker.PlanOptions) {
	if options.NominalSize <= 0 {
		options.NominalSize = t.chunkSize
	}
	if options.ContextSize < 0 {
		options.ContextSize = t.contextSize
	}
	t.planOptions = options
}

// SetChunkPlan reuses a previously saved chunk plan, typically during repair.
func (t *Translator) SetChunkPlan(plan chunker.ChunkPlan) {
	copied := chunker.ChunkPlan{Chunks: append([]chunker.PlannedChunk(nil), plan.Chunks...)}
	t.savedPlan = &copied
}

// ChunkPlan returns the chunk plan used by the most recent translation run.
func (t *Translator) ChunkPlan() chunker.ChunkPlan {
	return chunker.ChunkPlan{Chunks: append([]chunker.PlannedChunk(nil), t.lastPlan.Chunks...)}
}

func (t *Translator) SetCloudGlossary(entries []glossary.Entry) { t.cloudGlossary = entries }

// SetNamesMapping sets the character name dictionary.
func (t *Translator) SetNamesMapping(mapping map[string]string) {
	t.namesMapping = mapping
}

// TranslationState represents the current state of a chunk translation.
type TranslationState int

const (
	StateStarted TranslationState = iota
	StateInProgress
	StateCompleted
	StateCanceled
	StateFailed
)

var defaultQPS = 3
var defaultRampUp = 2 * time.Second

// TranslationProgress represents the current state of the translation process.
type TranslationProgress struct {
	ChunkIndex  int
	TotalChunks int
	Attempt     int
	State       TranslationState
	Error       error
	Duration    time.Duration
	Usage       translation.UsageMetadata
}

func (t *Translator) baseSystemPrompt() string {
	var prompt string
	op := t.srcLang.Adaptation(t.tgtLang)
	if t.requireSourceEcho {
		prompt = localPrompt(t.srcLang.PromptName(), t.tgtLang.PromptName(), op)
	} else {
		prompt = cloudPrompt(t.srcLang.PromptName(), t.tgtLang.PromptName(), op)
		if t.promptCPL {
			prompt += fmt.Sprintf("\n- Keep each line to %d characters or fewer, including spaces.", t.tgtLang.DefaultCPL)
		}
	}
	if t.instructions != "" {
		prompt += `

4. Additional translation instructions:
- Apply the following instructions to the translated text only.
- Preserve all existing input and output format requirements.

<instructions>
` + t.instructions + "\n</instructions>"
	}
	// Inject Names Mapping if present
	if len(t.namesMapping) > 0 {
		mappingStr := "\n\nCRITICAL: The following character names MUST be translated as specified:\n"
		keys := make([]string, 0, len(t.namesMapping))
		for src := range t.namesMapping {
			keys = append(keys, src)
		}
		sort.Strings(keys)
		for _, src := range keys {
			tgt := t.namesMapping[src]
			mappingStr += fmt.Sprintf("- %s -> %s\n", src, tgt)
		}
		prompt += mappingStr
	}
	return prompt
}

func (t *Translator) translateEngine(ctx context.Context, segments []srt.Segment, chunkIndices []int, onProgress func(TranslationProgress)) ([]chunker.Chunk, [][]srt.Segment, []bool, error) {
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	t.client.SetSystemInstruction(t.baseSystemPrompt())

	chunks, plan, err := t.planChunks(segments)
	if err != nil {
		return nil, nil, nil, err
	}
	t.lastPlan = plan
	translatedChunks := make([][]srt.Segment, len(chunks))
	failedMarks := make([]bool, len(chunks))
	processed := make([]bool, len(chunks))

	toTranslate := make(map[int]bool, len(chunks))
	if chunkIndices == nil {
		for i := range chunks {
			toTranslate[i] = true
		}
	} else {
		for _, idx := range chunkIndices {
			if idx >= 0 && idx < len(chunks) {
				toTranslate[idx] = true
			}
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var fatalMu sync.Mutex
	var fatalErr error
	setFatalErr := func(err error) {
		if !shouldAbortTranslation(err) {
			return
		}
		fatalMu.Lock()
		if fatalErr == nil {
			fatalErr = err
			cancelRun()
		}
		fatalMu.Unlock()
	}
	getFatalErr := func() error {
		fatalMu.Lock()
		defer fatalMu.Unlock()
		return fatalErr
	}

	rateCh, stopRate := newRateLimiter(defaultQPS)
	defer stopRate()

	jobs := make(chan int, len(chunks))
	for i := range chunks {
		if toTranslate[i] {
			jobs <- i
		}
	}
	close(jobs)

	for w := 0; w < t.concurrency; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			if delay := rampDelay(worker, t.concurrency, defaultRampUp); delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-runCtx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
			for i := range jobs {
				select {
				case <-runCtx.Done():
					return
				default:
				}
				if rateCh != nil {
					select {
					case <-runCtx.Done():
						return
					case <-rateCh:
					}
				}
				chunk := chunks[i]

				var resp *translation.ResponseData
				var err error
				retryPolicy := t.retryPolicy.Normalize()
				maxAttempts := retryPolicy.MaxAttempts
				attemptsUsed := 0

				for attempt := 1; attempt <= maxAttempts; attempt++ {
					attemptsUsed = attempt
					if onProgress != nil {
						state := StateStarted
						if attempt > 1 {
							state = StateInProgress
						}
						onProgress(TranslationProgress{
							ChunkIndex:  i,
							TotalChunks: len(chunks),
							Attempt:     attempt,
							State:       state,
							Error:       err,
						})
					}

					req := t.prepareRequest(chunk)
					attemptStarted := time.Now()
					resp, err = t.translateAttempt(runCtx, req)
					if resp == nil && err == nil {
						err = apperrors.Validation(fmt.Errorf("empty translation response"))
					}
					if resp != nil {
						t.usageMu.Lock()
						t.usage = translation.AddUsage(t.usage, resp.Usage)
						t.usageMu.Unlock()
						if err == nil {
							var translated []srt.Segment
							translated, err = t.mergeResults(chunk.Target, resp)
							if err != nil {
								err = apperrors.Validation(err)
							}
							if err == nil {
								mu.Lock()
								translatedChunks[i] = translated
								processed[i] = true
								mu.Unlock()
							}
						}
					}

					duration := time.Since(attemptStarted)
					if err == nil {
						seconds := duration.Seconds()
						outputTokS := 0.0
						totalTokS := 0.0
						if seconds > 0 {
							outputTokS = float64(resp.Usage.CandidatesTokenCount) / seconds
							totalTokS = float64(resp.Usage.TotalTokenCount) / seconds
						}
						attrs := []any{
							"event", "translation_chunk_completed",
							"index", i,
							"total", len(chunks),
							"attempt", attempt,
							"duration_ms", duration.Milliseconds(),
						}
						attrs = append(attrs, resp.Usage.LogAttrs()...)
						attrs = append(attrs,
							"output_tok_s", outputTokS,
							"total_tok_s", totalTokS,
						)
						logger.Info("Chunk completed", attrs...)
						if onProgress != nil {
							onProgress(TranslationProgress{
								ChunkIndex:  i,
								TotalChunks: len(chunks),
								Attempt:     attempt,
								State:       StateCompleted,
								Duration:    duration,
								Usage:       resp.Usage,
							})
						}
						break
					}
					if resp != nil {
						seconds := duration.Seconds()
						outputTokS := 0.0
						totalTokS := 0.0
						if seconds > 0 {
							outputTokS = float64(resp.Usage.CandidatesTokenCount) / seconds
							totalTokS = float64(resp.Usage.TotalTokenCount) / seconds
						}
						kind, _ := apperrors.KindOf(err)
						attrs := []any{
							"event", "translation_chunk_attempt_failed",
							"index", i,
							"total", len(chunks),
							"attempt", attempt,
							"duration_ms", duration.Milliseconds(),
							"error_kind", string(kind),
							"error", err,
						}

						attrs = append(attrs, resp.Usage.LogAttrs()...)
						attrs = append(attrs,
							"output_tok_s", outputTokS,
							"total_tok_s", totalTokS,
						)
						logger.Warn("Chunk attempt failed after response", attrs...)
					}

					retry, backoff := retryDecision(runCtx, err, attempt, retryPolicy)
					if !retry {
						break
					}
					kind, _ := apperrors.KindOf(err)
					retryAttrs := []any{
						"event", "translation_chunk_retry",
						"index", i,
						"attempt", attempt,
						"next_attempt", attempt + 1,
						"max_attempts", maxAttempts,
						"backoff_ms", backoff.Milliseconds(),
						"error_kind", string(kind),
						"error", err,
					}

					logger.Warn("Chunk retry scheduled", retryAttrs...)
					select {
					case <-runCtx.Done():
						return
					case <-time.After(backoff):
					}
				}

				if err != nil {
					mu.Lock()
					failedMarks[i] = true
					mu.Unlock()
					errorAttrs := []any{"index", i, "attempts", attemptsUsed, "error", err}

					if attemptsUsed >= maxAttempts && apperrors.IsRetryable(err) {
						logger.Error("Chunk failed after maximum retries", errorAttrs...)
					} else {
						logger.Error("Chunk failed without retry", errorAttrs...)
					}
					if onProgress != nil && runCtx.Err() == nil {
						onProgress(TranslationProgress{State: StateFailed, ChunkIndex: i, TotalChunks: len(chunks), Attempt: attemptsUsed, Error: err})
					}
					setFatalErr(err)
				}
			}
		}(w)
	}

	wg.Wait()
	if runCtx.Err() != nil && onProgress != nil {
		onProgress(TranslationProgress{
			ChunkIndex:  -1,
			TotalChunks: len(chunks),
			State:       StateCanceled,
			Error:       runCtx.Err(),
		})
	}
	for idx := range toTranslate {
		if idx >= 0 && idx < len(processed) && !processed[idx] {
			failedMarks[idx] = true
		}
	}

	if err := getFatalErr(); err != nil {
		return chunks, translatedChunks, failedMarks, err
	}
	return chunks, translatedChunks, failedMarks, nil
}

// TranslateSRT translates a slice of SRT segments with retries and concurrency.
func (t *Translator) TranslateSRT(ctx context.Context, segments []srt.Segment, onProgress func(TranslationProgress)) ([]srt.Segment, []int, error) {
	chunks, translatedChunks, failedMarks, err := t.translateEngine(ctx, segments, nil, onProgress)
	if err != nil && len(chunks) == 0 {
		return nil, nil, err
	}
	for i, tc := range translatedChunks {
		if tc == nil {
			failedMarks[i] = true
			translatedChunks[i] = chunks[i].Target
		}
	}
	var failedChunkIndices []int
	for i, failed := range failedMarks {
		if failed {
			failedChunkIndices = append(failedChunkIndices, i)
		}
	}

	var allTranslated []srt.Segment
	for _, tc := range translatedChunks {
		allTranslated = append(allTranslated, tc...)
	}

	return allTranslated, failedChunkIndices, err
}

// TranslateChunks translates a list of specific chunks concurrently.
func (t *Translator) TranslateChunks(ctx context.Context, segments []srt.Segment, chunkIndices []int, onProgress func(TranslationProgress)) ([]srt.Segment, []int, error) {
	chunks, translatedChunks, failedMarks, err := t.translateEngine(ctx, segments, chunkIndices, onProgress)
	if err != nil && len(chunks) == 0 {
		return nil, nil, err
	}

	translatedSegments := make([]srt.Segment, len(segments))
	copy(translatedSegments, segments)
	for i, translated := range translatedChunks {
		if translated == nil {
			continue
		}
		startIdx := chunks[i].StartIndex
		for j, seg := range translated {
			if startIdx+j < len(translatedSegments) {
				translatedSegments[startIdx+j] = seg
			}
		}
	}
	var failedChunkIndices []int
	for i, failed := range failedMarks {
		if failed {
			failedChunkIndices = append(failedChunkIndices, i)
		}
	}
	return translatedSegments, failedChunkIndices, err
}

func (t *Translator) planChunks(segments []srt.Segment) ([]chunker.Chunk, chunker.ChunkPlan, error) {
	if t.savedPlan != nil {
		chunks, err := chunker.ChunksFromPlan(segments, t.contextSize, *t.savedPlan)
		if err != nil {
			return nil, chunker.ChunkPlan{}, err
		}
		return chunks, *t.savedPlan, nil
	}
	options := t.planOptions
	if options.NominalSize <= 0 {
		options.NominalSize = t.chunkSize
	}
	options.ContextSize = t.contextSize
	return chunker.PlanChunks(segments, options)
}

func (t *Translator) prepareRequest(chunk chunker.Chunk) translation.RequestData {
	target := toSegmentData(chunk.Target)
	return translation.RequestData{
		Glossary:      glossary.CloudReference(t.cloudGlossary, target),
		ContextBefore: toSegmentData(chunk.Context.Before),
		Target:        target,
		ContextAfter:  toSegmentData(chunk.Context.After),
	}
}

// Use exactly the same bytes for the request, llama.cpp schema and Echo check.
func sourceText(s srt.Segment) string { return strings.Join(s.Lines, "\n") }

func toSegmentData(segments []srt.Segment) []translation.SegmentData {
	data := make([]translation.SegmentData, len(segments))
	for i, s := range segments {
		data[i] = translation.SegmentData{
			ID: s.ID,

			SourceText: sourceText(s),
		}
	}
	return data
}

func (t *Translator) mergeResults(original []srt.Segment, resp *translation.ResponseData) ([]srt.Segment, error) {
	expectedIDs := make(map[int]bool)
	for _, s := range original {
		expectedIDs[s.ID] = true
	}

	transMap := make(map[int]translation.TranslatedSegment)
	for _, tr := range resp.Translations {
		// Check for duplicate IDs in model output
		if _, exists := transMap[tr.ID]; exists {
			return nil, fmt.Errorf("duplicate translation ID detected in model output: %d", tr.ID)
		}

		// Check for unexpected (hallucinated) IDs
		if !expectedIDs[tr.ID] {
			return nil, fmt.Errorf("unexpected translation ID (hallucination) from model: %d", tr.ID)
		}

		transMap[tr.ID] = tr
	}

	// Check if all requested IDs were returned
	if len(transMap) != len(original) {
		return nil, fmt.Errorf("translation count mismatch: expected %d, got %d", len(original), len(transMap))
	}

	results := make([]srt.Segment, len(original))
	for i, orig := range original {
		tr, ok := transMap[orig.ID]
		if !ok {
			return nil, fmt.Errorf("missing translation for segment ID %d", orig.ID)
		}
		if t.requireSourceEcho && tr.SourceText != sourceText(orig) {
			return nil, fmt.Errorf("source echo mismatch for segment ID %d", orig.ID)
		}

		// Validation: Ensure translation is not empty if original was not empty
		newLines := normalizeLines(tr.Text)
		if len(newLines) == 0 && len(orig.Lines) > 0 {
			return nil, fmt.Errorf("hallucination detected: empty translation for segment ID %d", orig.ID)
		}

		results[i] = srt.Segment{
			ID:        orig.ID,
			StartTime: orig.StartTime,
			EndTime:   orig.EndTime,
			Lines:     newLines,
		}
	}

	return results, nil
}

func shouldAbortTranslation(err error) bool {
	kind, ok := apperrors.KindOf(err)
	if !ok {
		return false
	}
	return kind == apperrors.KindAuth || kind == apperrors.KindBadRequest
}

func retryDecision(ctx context.Context, err error, attempt int, policy RetryPolicy) (bool, time.Duration) {
	if err == nil {
		return false, 0
	}
	policy = policy.Normalize()
	if attempt >= policy.MaxAttempts {
		return false, 0
	}
	// A job deadline is final. A single attempt can time out while the job is still live.
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return false, 0
	}
	if !apperrors.IsRetryable(err) && !errors.Is(err, context.DeadlineExceeded) {
		return false, 0
	}

	// Saturate before doubling, even for large user-supplied attempt counts.
	delay := policy.BaseBackoff
	for n := 1; n < attempt && delay < policy.MaxBackoff; n++ {
		delay += min(delay, policy.MaxBackoff-delay)
	}
	if after, ok := apperrors.RetryAfter(err); ok {
		delay = min(policy.MaxBackoff, max(delay, after))
	}
	if policy.Jitter > 0 {
		delay += min(time.Duration(rand.Int63n(int64(policy.Jitter))), policy.MaxBackoff-delay)
	}
	return true, delay
}

func newRateLimiter(qps int) (<-chan time.Time, func()) {
	if qps <= 0 {
		return nil, func() {}
	}
	interval := time.Second / time.Duration(qps)
	ticker := time.NewTicker(interval)
	return ticker.C, ticker.Stop
}

func rampDelay(worker, concurrency int, ramp time.Duration) time.Duration {
	if ramp <= 0 || concurrency <= 1 {
		return 0
	}
	return time.Duration(int64(ramp) * int64(worker) / int64(concurrency-1))
}

// GetUsage returns the total token usage.
func (t *Translator) GetUsage() translation.UsageMetadata {
	t.usageMu.Lock()
	defer t.usageMu.Unlock()
	return t.usage
}
