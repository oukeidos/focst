package names

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const MaxOutputTokens = 128000

func decodeNames(status string, searched bool, content, sourceKey, targetKey string) ([]CharacterMapping, error) {
	if status == "incomplete" {
		return nil, fmt.Errorf("incomplete names response. Try increasing the output limit")
	}
	if status != "completed" {
		return nil, fmt.Errorf("names response did not complete: %s", status)
	}
	if !searched {
		return nil, fmt.Errorf("names requires completed web search evidence; refusing an unsearched answer")
	}
	if content == "" {
		return nil, fmt.Errorf("no assistant text message found in output")
	}
	var raw struct {
		Characters []map[string]string `json:"characters"`
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("failed to parse character mapping: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("extra data in character mapping response")
	}
	if len(raw.Characters) == 0 {
		return nil, fmt.Errorf("empty character list")
	}
	result := make([]CharacterMapping, 0, len(raw.Characters))

	for _, entry := range raw.Characters {
		srcVal, ok := entry[sourceKey]
		if !ok {
			return nil, fmt.Errorf("missing source field %q in response", sourceKey)
		}
		tgtVal, ok := entry[targetKey]
		if !ok {
			return nil, fmt.Errorf("missing target field %q in response", targetKey)
		}
		if len(entry) != 2 || cleanName(srcVal) == "" || cleanName(tgtVal) == "" {
			return nil, fmt.Errorf("invalid character mapping fields")
		}
		result = append(result, CharacterMapping{
			Source: cleanName(srcVal),
			Target: cleanName(tgtVal),
		})
	}

	return result, nil
}
