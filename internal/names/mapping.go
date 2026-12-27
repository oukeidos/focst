package names

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/oukeidos/focst/internal/language"
)

func schemaKeys(sourceCode, targetCode string) (string, string, error) {
	src, dst, err := language.Pair(sourceCode, targetCode)
	return src.Code, dst.Code, err
}

func EncodeMappings(mappings []CharacterMapping, sourceCode, targetCode string) ([]byte, error) {
	sourceKey, targetKey, err := schemaKeys(sourceCode, targetCode)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]string, 0, len(mappings))
	for _, m := range mappings {
		out = append(out, map[string]string{
			sourceKey: m.Source,
			targetKey: m.Target,
		})
	}
	return json.MarshalIndent(out, "", "  ")
}

func DecodeMappings(data []byte, sourceCode, targetCode string) ([]CharacterMapping, error) {
	sourceKey, targetKey, err := schemaKeys(sourceCode, targetCode)
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	mappings := make([]CharacterMapping, 0, len(raw))
	for i, row := range raw {
		entry, err := decodeRow(row, sourceKey, targetKey)
		if err != nil {
			return nil, fmt.Errorf("row %d: %w", i+1, err)
		}
		srcVal, ok := entry[sourceKey]
		if !ok {
			return nil, fmt.Errorf("row %d: missing source field %q", i+1, sourceKey)
		}
		tgtVal, ok := entry[targetKey]
		if !ok {
			return nil, fmt.Errorf("row %d: missing target field %q", i+1, targetKey)
		}
		mappings = append(mappings, CharacterMapping{
			Source: srcVal,
			Target: tgtVal,
		})
	}
	return mappings, nil
}

// Read keys in input order. Decoding directly into a map would lose duplicate
// keys before we could compare both their spellings and their values.
func decodeRow(row []byte, src, dst string) (map[string]string, error) {
	d := json.NewDecoder(bytes.NewReader(row))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("expected a mapping object")
	}
	values := map[string]string{}
	keys := map[string]string{}
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		key := tok.(string)
		lang, ok := language.GetLanguage(key)
		if !ok || lang.Code != src && lang.Code != dst {
			var ignored json.RawMessage
			if err := d.Decode(&ignored); err != nil {
				return nil, err
			}
			continue
		}
		var value string
		if err := d.Decode(&value); err != nil {
			return nil, fmt.Errorf("field %q: %w", key, err)
		}
		if old, exists := values[lang.Code]; exists && old != value {
			return nil, fmt.Errorf("conflicting fields %q and %q", keys[lang.Code], key)
		}
		values[lang.Code], keys[lang.Code] = value, key
	}
	return values, nil
}
