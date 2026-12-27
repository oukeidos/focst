package translation

import "testing"

func TestDecodeResponse(t *testing.T) {
	usage := UsageMetadata{PromptTokenCount: 10, CandidatesTokenCount: 8, TotalTokenCount: 18}
	const rows = `[{"id":3,"text":"하나\n둘"}]`
	for _, raw := range []string{rows, `{"translations":` + rows + `}`} {
		got, err := DecodeResponse(raw, usage)
		if err != nil || got.Usage != usage || len(got.Translations) != 1 || got.Translations[0] != (TranslatedSegment{ID: 3, Text: "하나\n둘"}) {
			t.Fatalf("unexpected decoded rows: %+v %v", got, err)
		}
	}
	for _, raw := range []string{"", "null", "[]", "{}", `{"translations":[]}`, `{"translations":[{"id":"3"}]}`} {
		got, err := DecodeResponse(raw, usage)
		if err == nil || got == nil || got.Usage != usage {
			t.Fatalf("invalid payload %q: %+v %v", raw, got, err)
		}
	}
}
