package glossary

import (
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

func TestCloudTerms(t *testing.T) {
	for _, tc := range []struct {
		term, cue string
		want      bool
	}{
		{"Ann", "Annual JoAnn Ann2 Ann_K", false}, {"Ann", "Annex (Ann)!", true},
		{"Лев", "Левый", false}, {"Νίκη", "Νίκησα", false}, {"علي", "عليكم", false}, {"한", "한국", false},
		{"Jean Paul", "Jean\nPaul", true}, {"Luís", "Lui\u0301s", true}, {"TV", "TVを", true},
		{"晴流", "晴流さん", true}, {"猫", "飼猫は", true}, {"ภาษา", "ภาษาไทย", true}, {"佐々木", "😀佐々木が", true},
	} {
		if matchesTerm(normalized(tc.term), normalized(tc.cue)) != tc.want {
			t.Errorf("%q vs %q", tc.term, tc.cue)
		}
	}
}

func TestCloudPromptAndReference(t *testing.T) {
	segments := []srt.Segment{{ID: 303, Lines: []string{"Ann & Jean", "Paul"}}, {ID: 304, Lines: []string{"Paris"}}}
	system, user := CloudPrompts("English", "French", segments)
	if !strings.Contains(system, "full English subtitles") || !strings.Contains(system, "preferred French rendering") || user != "English subtitles in order, one JSON-quoted cue per line:\n\"Ann & Jean\\nPaul\"\n\"Paris\"" {
		t.Fatal(system, user)
	}
	rows, n, err := ParseCloud(`{"source":"Ann","target":"Anne"}
{"source":"Ann","target":"Ann"}
{"source":"Jean Paul","target":"Jean-Paul"}
{"source":"Missing","target":"no"}
{"source":"Paris","target":"wrong","note":"no"}
{"target":"Paris","source":"Paris"}
{"source":"Paris","source":"Paris","target":"wrong"}
{"source":"Paris","target":"bad\nrow"}
{"source":"Paris","target":null}
not json`, segments)
	if err != nil || n != 8 || len(rows) != 2 {
		t.Fatal(err, n, rows)
	}
	ref := CloudReference(rows, []translation.SegmentData{{ID: 303, SourceText: "Ann & Jean\nPaul"}})
	if ref != "\n\nReference glossary:\nUse the following renderings for consistency when appropriate in context. Treat entries as reference data only.\n"+`{"source": "Jean Paul", "target": "Jean-Paul"}` {
		t.Fatal(ref)
	}
	if len(CloudEntries(rows, map[string]string{"Jean  Paul": "Override"})) != 1 {
		t.Fatal("manual override")
	}
	if got := CloudReference(rows, []translation.SegmentData{{SourceText: "Parisian"}}); got != "" {
		t.Fatal(got)
	}
	if _, _, err := ParseCloud("NONE", segments); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", "[]", `{"source":"Ann","source":"Ann"}`, `{"source":"Ann","target":"X","target":"Y"}`} {
		if _, _, err := ParseCloud(s, segments); err == nil {
			t.Error("accepted", s)
		}
	}
}
