package translation

import (
	"encoding/json"
	"fmt"

	"github.com/oukeidos/focst/internal/apperrors"
)

// CloudSchema describes the fixed id/text envelope. Layout belongs in the prompt.
func CloudSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"translations"},
		"properties": map[string]any{
			"translations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"id", "text"},
					"properties": map[string]any{
						"id": map[string]any{
							"type": "integer",
						},
						"text": map[string]any{
							"type":      "string",
							"minLength": 1,
						},
					},
				},
			},
		},
	}
}

// DecodeResponse accepts the requested object and the bare arrays returned by
// some models. Keep usage on malformed output so failed attempts are counted.
func DecodeResponse(content string, usage UsageMetadata) (*ResponseData, error) {
	out := &ResponseData{Usage: usage}
	if err := json.Unmarshal([]byte(content), out); err != nil {
		var rows []TranslatedSegment
		if json.Unmarshal([]byte(content), &rows) != nil {
			return &ResponseData{Usage: usage}, apperrors.Validation(fmt.Errorf("invalid subtitle response: %w", err))
		}
		out.Translations = rows
	}
	if len(out.Translations) == 0 {
		return out, apperrors.Validation(fmt.Errorf("empty subtitle response"))
	}
	return out, nil
}
