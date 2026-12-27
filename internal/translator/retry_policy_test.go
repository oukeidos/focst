package translator

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

type sequenceClient struct {
	mu        sync.Mutex
	calls     int
	responses []sequenceResponse
}

type sequenceResponse struct {
	resp *translation.ResponseData
	err  error
}

func (c *sequenceClient) Translate(ctx context.Context, request translation.RequestData) (*translation.ResponseData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	idx := c.calls - 1
	if idx >= len(c.responses) {
		idx = len(c.responses) - 1
	}
	return c.responses[idx].resp, c.responses[idx].err
}

func (c *sequenceClient) SetSystemInstruction(prompt string) {}

func TestRetryPolicy_ValidationRetries(t *testing.T) {
	// Validation errors (hallucination, ID mismatch) should now be retried
	// because LLM outputs are non-deterministic
	client := &sequenceClient{
		responses: []sequenceResponse{
			{
				resp: &translation.ResponseData{
					Translations: []translation.TranslatedSegment{
						{ID: 2, Text: "bad"}, // Wrong ID - hallucination
					},
				},
			},
			{
				resp: &translation.ResponseData{
					Translations: []translation.TranslatedSegment{
						{ID: 2, Text: "bad"}, // Still wrong
					},
				},
			},
			{
				resp: &translation.ResponseData{
					Translations: []translation.TranslatedSegment{
						{ID: 2, Text: "bad"}, // Still wrong
					},
				},
			},
		},
	}
	src, _ := language.GetLanguage("en")
	tgt, _ := language.GetLanguage("ko")
	tr, err := NewTextTranslator(client, 1, 0, 1, src, tgt)
	if err != nil {
		t.Fatalf("NewTranslator failed: %v", err)
	}
	segments := []srt.Segment{{ID: 1, Lines: []string{"hello"}}}

	_, failed, err := tr.TranslateSRT(context.Background(), segments, nil)
	if err != nil {
		t.Fatalf("TranslateSRT failed: %v", err)
	}
	if len(failed) != 1 {
		t.Fatalf("expected 1 failed chunk, got %d", len(failed))
	}
	// Now validation errors are retried, so we expect 3 attempts
	if client.calls != 3 {
		t.Fatalf("expected 3 attempts for validation error (now retryable), got %d", client.calls)
	}
}

func TestRetryPolicy_TransientRetries(t *testing.T) {
	client := &sequenceClient{
		responses: []sequenceResponse{
			{err: apperrors.Transient(errors.New("temporary"))},
			{err: apperrors.Transient(errors.New("temporary"))},
			{
				resp: &translation.ResponseData{
					Translations: []translation.TranslatedSegment{
						{ID: 1, Text: "ok"},
					},
				},
			},
		},
	}
	src, _ := language.GetLanguage("en")
	tgt, _ := language.GetLanguage("ko")
	tr, err := NewTextTranslator(client, 1, 0, 1, src, tgt)
	if err != nil {
		t.Fatalf("NewTranslator failed: %v", err)
	}
	segments := []srt.Segment{{ID: 1, Lines: []string{"hello"}}}

	_, failed, err := tr.TranslateSRT(context.Background(), segments, nil)
	if err != nil {
		t.Fatalf("TranslateSRT failed: %v", err)
	}
	if len(failed) != 0 {
		t.Fatalf("expected 0 failed chunks, got %d", len(failed))
	}
	if client.calls != 3 {
		t.Fatalf("expected 3 attempts for transient errors, got %d", client.calls)
	}
}

func TestRetryDeadlineAndCancellation(t *testing.T) {
	policy := DefaultRetryPolicy()
	policy.Jitter = 0
	ctx := context.Background()
	deadline := apperrors.Transient(context.DeadlineExceeded)
	if ok, delay := retryDecision(ctx, deadline, 1, policy); !ok || delay != 2*time.Second {
		t.Fatal(ok, delay)
	}
	if ok, delay := retryDecision(ctx, deadline, 2, policy); !ok || delay != 4*time.Second {
		t.Fatal(ok, delay)
	}
	if ok, _ := retryDecision(ctx, deadline, 3, policy); ok {
		t.Fatal("exceeded attempt limit")
	}
	if ok, _ := retryDecision(ctx, apperrors.Transient(context.Canceled), 1, policy); ok {
		t.Fatal("retry after cancellation")
	}
	for _, expired := range []bool{false, true} {
		var job context.Context
		var cancel context.CancelFunc
		if expired {
			job, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
		} else {
			job, cancel = context.WithCancel(ctx)
		}
		cancel()
		if ok, _ := retryDecision(job, deadline, 1, policy); ok {
			t.Fatal("retried a stopped job")
		}
	}
	policy.MaxAttempts = 200
	policy.Jitter = 2 * time.Second
	if ok, delay := retryDecision(ctx, deadline, 120, policy); !ok || delay != time.Minute {
		t.Fatal("uncapped backoff", delay)
	}
}

func TestRequestTimeoutDoesNotOutliveParent(t *testing.T) {
	client := &sequenceClient{responses: []sequenceResponse{{err: errors.New("unexpected call")}}}
	tr := &Translator{client: client}
	tr.SetRequestTimeout(time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := tr.translateAttempt(ctx, translation.RequestData{})
	if !errors.Is(err, context.Canceled) || client.calls != 0 {
		t.Fatal("issued a request after cancellation")
	}
}
