package translator

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

func TestTranslator_TranslateSRT(t *testing.T) {
	// Setup mock
	mockClient := &stubClient{
		Response: &translation.ResponseData{
			Translations: []translation.TranslatedSegment{
				{ID: 1, Text: "안녕"},
				{ID: 2, Text: "세상아\n반가워"},
			},
		},
	}

	segments := []srt.Segment{
		{ID: 1, StartTime: "00:00", EndTime: "00:01", Lines: []string{"こんにちは"}},
		{ID: 2, StartTime: "00:01", EndTime: "00:02", Lines: []string{"世界よ", "またな"}},
	}

	src, _ := language.GetLanguage("ja")
	tgt, _ := language.GetLanguage("ko")
	tr, err := NewTextTranslator(mockClient, 100, 5, 1, src, tgt)
	if err != nil {
		t.Fatalf("NewTranslator fail: %v", err)
	}
	results, failed, err := tr.TranslateSRT(context.Background(), segments, nil)
	if err != nil {
		t.Fatalf("TranslateSRT fail: %v", err)
	}
	if len(failed) > 0 {
		t.Errorf("TranslateSRT() failed chunks: %v", failed)
	}

	expected := []srt.Segment{
		{ID: 1, StartTime: "00:00", EndTime: "00:01", Lines: []string{"안녕"}},
		{ID: 2, StartTime: "00:01", EndTime: "00:02", Lines: []string{"세상아", "반가워"}},
	}

	if !reflect.DeepEqual(results, expected) {
		t.Errorf("TranslateSRT() = %+v, want %+v", results, expected)
	}
}

func TestTranslator_EmptyTranslation(t *testing.T) {
	mockClient := &stubClient{
		Response: &translation.ResponseData{
			Translations: []translation.TranslatedSegment{
				{ID: 1, Text: ""}, // Empty translation
			},
		},
	}

	segments := []srt.Segment{
		{ID: 1, StartTime: "00:00", EndTime: "00:01", Lines: []string{"こんにちは"}},
	}

	tr, err := NewTextTranslator(mockClient, 1, 0, 1, language.Language{Name: "Japanese", Code: "ja"}, language.Language{Name: "Korean", Code: "ko"})
	if err != nil {
		t.Fatalf("NewTranslator fail: %v", err)
	}
	_, failed, _ := tr.TranslateSRT(context.Background(), segments, nil)

	// Currently, this will succeed (failed list empty). We WANT it to fail.
	if len(failed) == 0 {
		t.Errorf("Expected translation to fail for empty text, but it succeeded")
	}
}
func TestTranslator_MergeResultsStrictValidation(t *testing.T) {
	tr := &Translator{}
	original := []srt.Segment{
		{ID: 1},
		{ID: 2},
	}

	tests := []struct {
		name    string
		resp    *translation.ResponseData
		wantErr string
	}{
		{
			name: "Duplicate ID",
			resp: &translation.ResponseData{
				Translations: []translation.TranslatedSegment{
					{ID: 1, Text: "T1"},
					{ID: 1, Text: "T1-dup"},
				},
			},
			wantErr: "duplicate translation ID",
		},
		{
			name: "Hallucinated ID",
			resp: &translation.ResponseData{
				Translations: []translation.TranslatedSegment{
					{ID: 1, Text: "T1"},
					{ID: 99, Text: "Ghost"},
				},
			},
			wantErr: "unexpected translation ID",
		},
		{
			name: "Missing ID",
			resp: &translation.ResponseData{
				Translations: []translation.TranslatedSegment{
					{ID: 1, Text: "T1"},
				},
			},
			wantErr: "translation count mismatch",
		},
		{
			name: "Too many IDs (even if valid IDs)",
			resp: &translation.ResponseData{
				Translations: []translation.TranslatedSegment{
					{ID: 1, Text: "T1"},
					{ID: 2, Text: "T2"},
					{ID: 1, Text: "T1-again"}, // This also triggers duplicate check first
				},
			},
			wantErr: "duplicate translation ID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tr.mergeResults(original, tt.resp)
			if err == nil {
				t.Errorf("mergeResults() expected error, got nil")
				return
			}
			if tt.wantErr != "" {
				errStr := err.Error()
				if !strings.Contains(errStr, tt.wantErr) {
					t.Errorf("mergeResults() error = %v, want substring %v", errStr, tt.wantErr)
				}
			}
		})
	}
}

type stubClient struct {
	Response *translation.ResponseData
	Request  translation.RequestData
	Prompt   string
}

func (c *stubClient) Translate(_ context.Context, r translation.RequestData) (*translation.ResponseData, error) {
	c.Request = r
	return c.Response, nil
}
func (c *stubClient) SetSystemInstruction(s string) { c.Prompt = s }
