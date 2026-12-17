package translator

import (
	"context"
	"fmt"
	"strings"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/gemini"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/translation"
	"github.com/rivo/uniseg"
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

// GetSystemPrompt generates a language-specific system prompt.
func GetSystemPrompt(sourceName, targetName string, cpl int, enforceCPL bool) string {
	lineGuidance := "" +
		"- The output MUST be a JSON object with a 'translations' field, containing an array of objects.\n" +
		"- Each object in the array must have:\n" +
		"  - 'id': The ID from the input segment.\n" +
		"  - 'line1': The main subtitle line.\n" +
		"  - 'line2': Optional; use only when a second line improves readability or a natural line break is needed. Do not repeat line1.\n" +
		"- Respond ONLY with the JSON object.\n"
	if enforceCPL {
		lineGuidance = fmt.Sprintf(""+
			"- The output MUST be a JSON object with a 'translations' field, containing an array of objects.\n"+
			"- Each object in the array must have:\n"+
			"  - 'id': The ID from the input segment.\n"+
			"  - 'line1': Ensure the translated text is **strictly %d characters or less (including spaces)**.\n"+
			"  - 'line2': Use this if the text exceeds the character limit for a single line or if a natural line break is appropriate. If provided, this line must also be **strictly %d characters or less (including spaces)**.\n"+
			"- Respond ONLY with the JSON object.\n", cpl, cpl)
	}

	return fmt.Sprintf(`You are a professional %s to %s translator specializing in subtitles.
Translate the provided %s subtitle segments into %s.

1. Input Structure:
- The input is provided in JSON format with 'context_before', 'target', and 'context_after'.
- 'target': Contains the segments you must translate.
- 'context_before' and 'context_after': Provided for context only. Do NOT translate them or include them in the output.

2. Output Structure:
%s
3. Rules:
- Maintain the original tone and context.
- Follow **Standard Cinematic Subtitle Punctuation** for %s.
- Write ONLY the %s translation; do not include the %s source text.
- Do NOT use "/" as a line-break substitute in subtitle text.`,
		sourceName, targetName, sourceName, targetName, lineGuidance, targetName, targetName, sourceName)
}

// geminiAdapter preserves the original multi-line wire format.
type geminiAdapter struct {
	gemini.Translator
	validateCPL bool
	target      language.Language
}

func NewTranslator(client gemini.Translator, chunkSize, contextSize, concurrency int, validateCPL bool, srcLang, tgtLang language.Language) (*Translator, error) {
	adapter := &geminiAdapter{Translator: client, validateCPL: validateCPL, target: tgtLang}
	tr, err := NewTextTranslator(adapter, chunkSize, contextSize, concurrency, srcLang, tgtLang)
	if err != nil {
		return nil, err
	}
	tr.geminiMode = true
	tr.promptCPL = true

	return tr, nil
}

func (t *Translator) SetPromptCPL(enabled bool) { t.promptCPL = enabled }

func geminiSegments(rows []translation.SegmentData) []gemini.SegmentData {
	out := make([]gemini.SegmentData, len(rows))
	for i, row := range rows {
		out[i] = gemini.SegmentData{ID: row.ID, Lines: row.Lines}
	}
	return out
}

func (a *geminiAdapter) Translate(ctx context.Context, req translation.RequestData) (*translation.ResponseData, error) {
	resp, err := a.Translator.Translate(ctx, gemini.RequestData{ContextBefore: geminiSegments(req.ContextBefore), Target: geminiSegments(req.Target), ContextAfter: geminiSegments(req.ContextAfter)})
	if err != nil {
		return nil, err
	}
	if a.validateCPL {
		if err := validateResponse(resp, a.target); err != nil {
			return &translation.ResponseData{Usage: resp.Usage}, apperrors.Validation(err)
		}
	}
	return geminiResult(resp), nil
}

func geminiResult(resp *gemini.ResponseData) *translation.ResponseData {
	out := &translation.ResponseData{Usage: resp.Usage}
	for _, row := range resp.Translations {
		out.Translations = append(out.Translations, translation.TranslatedSegment{ID: row.ID, Lines: normalizeLines(row.Line1, row.Line2)})
	}
	return out
}

func validateResponse(resp *gemini.ResponseData, tgt language.Language) error {
	limit := float64(tgt.DefaultCPL) * 1.5
	for _, tr := range resp.Translations {
		c1 := uniseg.GraphemeClusterCount(tr.Line1)
		if float64(c1) > limit {
			return fmt.Errorf("line 1 too long: %d chars (max %.0f) for ID %d", c1, limit, tr.ID)
		}
		if tr.Line2 != "" {
			c2 := uniseg.GraphemeClusterCount(tr.Line2)
			if float64(c2) > limit {
				return fmt.Errorf("line 2 too long: %d chars (max %.0f) for ID %d", c2, limit, tr.ID)
			}
		}
	}
	return nil
}
