package names

import (
	"strings"
	"testing"
)

func TestEncodeDecodeMappings_NormalizesZh(t *testing.T) {
	in := []CharacterMapping{{Source: "Alice", Target: "爱丽丝"}}
	data, err := EncodeMappings(in, "zh", "en")
	if err != nil {
		t.Fatalf("EncodeMappings failed: %v", err)
	}
	if !strings.Contains(string(data), `"zh-Hans"`) {
		t.Fatalf("expected zh-Hans key in output, got: %s", string(data))
	}
	out, err := DecodeMappings(data, "zh", "en")
	if err != nil {
		t.Fatalf("DecodeMappings failed: %v", err)
	}
	if len(out) != 1 || out[0].Source != "Alice" || out[0].Target != "爱丽丝" {
		t.Fatalf("unexpected decoded mappings: %+v", out)
	}
}

func TestDecodeMappings_MissingKey(t *testing.T) {
	data := []byte(`[{"en":"Bob"}]`)
	_, err := DecodeMappings(data, "en", "ko")
	if err == nil {
		t.Fatalf("expected error for missing target key")
	}
}

func TestAliasFieldsAndDuplicateKeys(t *testing.T) {
	rows, err := DecodeMappings([]byte(`[{"IW":"A","he":"A","zh":"B","zh_Hans":"B"}]`), "he", "zh-Hans")
	if err != nil || len(rows) != 1 || rows[0].Source != "A" || rows[0].Target != "B" {
		t.Fatal(rows, err)
	}
	data, err := EncodeMappings(rows, "iw", "zh")
	if err != nil || !strings.Contains(string(data), `"he"`) || !strings.Contains(string(data), `"zh-Hans"`) {
		t.Fatal(string(data), err)
	}
	for _, bad := range []string{`"iw":"A","he":"B"`, `"iw":"A","iw":"B"`} {
		_, err = DecodeMappings([]byte(`[{"he":"A","ko":"B"},{`+bad+`,"ko":"C"}]`), "he", "ko")
		if err == nil || !strings.Contains(err.Error(), "row 2") || !strings.Contains(err.Error(), "iw") {
			t.Fatal(err)
		}
	}
	if _, err = DecodeMappings([]byte(`[{"pt":"A","ko":"B"}]`), "pt-BR", "ko"); err == nil {
		t.Fatal("accepted generic Portuguese")
	}
	if _, err = EncodeMappings(rows, "he", "iw"); err == nil {
		t.Fatal("aliased key collision")
	}
}
