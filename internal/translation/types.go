package translation

import (
	"context"
	"strings"
)

// SegmentData is one subtitle segment in the JSON request.
type SegmentData struct {
	ID         int    `json:"id"`
	SourceText string `json:"source_text"`
}

// RequestData is the full JSON structure used by text translation clients.
type RequestData struct {
	Glossary      string        `json:"-"` // Per-chunk system instruction, never part of the cue payload.
	ContextBefore []SegmentData `json:"context_before"`
	Target        []SegmentData `json:"target"`
	ContextAfter  []SegmentData `json:"context_after"`
}

// TranslatedSegment is one translated segment in the JSON response.
type TranslatedSegment struct {
	ID         int    `json:"id"`
	SourceText string `json:"source_text,omitempty"`
	Text       string `json:"text"`
}

// ResponseData is the full structured response expected from the model.
type ResponseData struct {
	Translations []TranslatedSegment `json:"translations"`
	Usage        UsageMetadata       `json:"-"`
}

// UsageMetadata holds token usage information.
type UsageMetadata struct {
	EstimatedUSD              float64
	CostReported              bool
	CostUnavailable           bool
	PromptTokenCount          int
	CandidatesTokenCount      int
	TotalTokenCount           int
	WebSearchCount            int
	ReasoningTokenCount       int
	CachedTokenCount          int
	CacheWriteTokenCount      int
	PromptAudioTokenCount     int
	CompletionAudioTokenCount int
	Cost                      float64
	UpstreamInferenceCost     float64
}

// AddUsage returns the sum of two usage records.
func AddUsage(a, b UsageMetadata) UsageMetadata {
	return UsageMetadata{
		EstimatedUSD: a.EstimatedUSD + b.EstimatedUSD,
		CostReported: a.CostReported || b.CostReported, CostUnavailable: a.CostUnavailable || b.CostUnavailable,
		PromptTokenCount:          a.PromptTokenCount + b.PromptTokenCount,
		CandidatesTokenCount:      a.CandidatesTokenCount + b.CandidatesTokenCount,
		TotalTokenCount:           a.TotalTokenCount + b.TotalTokenCount,
		WebSearchCount:            a.WebSearchCount + b.WebSearchCount,
		ReasoningTokenCount:       a.ReasoningTokenCount + b.ReasoningTokenCount,
		CachedTokenCount:          a.CachedTokenCount + b.CachedTokenCount,
		CacheWriteTokenCount:      a.CacheWriteTokenCount + b.CacheWriteTokenCount,
		PromptAudioTokenCount:     a.PromptAudioTokenCount + b.PromptAudioTokenCount,
		CompletionAudioTokenCount: a.CompletionAudioTokenCount + b.CompletionAudioTokenCount,
		Cost:                      a.Cost + b.Cost,
		UpstreamInferenceCost:     a.UpstreamInferenceCost + b.UpstreamInferenceCost,
	}
}

// LogAttrs returns usage fields with the JSONL keys used by experiment tooling.
func (u UsageMetadata) LogAttrs() []any {
	attrs := []any{
		"prompt_tokens", u.PromptTokenCount,
		"completion_tokens", u.CandidatesTokenCount,
		"total_tokens", u.TotalTokenCount,
	}
	if u.WebSearchCount != 0 {
		attrs = append(attrs, "web_search_count", u.WebSearchCount)
	}
	if u.ReasoningTokenCount != 0 {
		attrs = append(attrs, "reasoning_tokens", u.ReasoningTokenCount)
	}
	if u.CachedTokenCount != 0 {
		attrs = append(attrs, "cached_tokens", u.CachedTokenCount)
	}
	if u.CacheWriteTokenCount != 0 {
		attrs = append(attrs, "cache_write_tokens", u.CacheWriteTokenCount)
	}
	if u.PromptAudioTokenCount != 0 {
		attrs = append(attrs, "prompt_audio_tokens", u.PromptAudioTokenCount)
	}
	if u.CompletionAudioTokenCount != 0 {
		attrs = append(attrs, "completion_audio_tokens", u.CompletionAudioTokenCount)
	}
	if u.Cost != 0 {
		attrs = append(attrs, "cost", u.Cost)
	}
	if u.UpstreamInferenceCost != 0 {
		attrs = append(attrs, "upstream_inference_cost", u.UpstreamInferenceCost)
	}
	return attrs
}

// TextCompletion is a raw text chat-completion result used by non-translation
// helper passes such as local glossary extraction.
type TextCompletion struct {
	Content string
	Usage   UsageMetadata
}

// TextCompletionOptions controls plain text helper requests.
type TextCompletionOptions struct {
	MaxTokens   int
	Temperature *float64
}

// TextCompleter is implemented by chat-completion backends that can
// return plain text without structured JSON schema forcing.
type TextCompleter interface {
	CompleteText(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (*TextCompletion, error)
}

// TextCompleterWithOptions is implemented by backends that support explicit
// sampler settings for plain text helper requests.
type TextCompleterWithOptions interface {
	CompleteTextWithOptions(ctx context.Context, systemPrompt, userPrompt string, opts TextCompletionOptions) (*TextCompletion, error)
}

// SourceTextFromLines normalizes one subtitle segment into the single text
// block sent to text models.
func SourceTextFromLines(lines []string) string {
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
}

// Translator is implemented by translation backends.
type Translator interface {
	Translate(ctx context.Context, request RequestData) (*ResponseData, error)
	SetSystemInstruction(prompt string)
}
