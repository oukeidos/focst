package residue

import (
	"slices"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/srt"
)

func TestDetectSeparateResidueRuns(t *testing.T) {
	for _, tc := range []struct {
		name, source, target string
		want                 []string
	}{
		{"two readings", "「いけさざえ」と「いきさざえ」", "'이케사ざえ'와 '이키사ざえ' 중", []string{"ざえ", "ざえ"}},
		{"repeated tail", "いきさざえ いけさざえ…", "이키사ざえ, 이케사ざえ…", []string{"ざえ", "ざえ"}},
		{"one reading", "「いきさざえ」でしたよ", "'이키사ざえ'였어요", []string{"ざえ"}},
		{"different runs", "あれからずっとここ", "그때から 계속\n여기ここ", []string{"から", "ここ"}},
		{"normalized", "カタとカナ", "앞ｶﾀ 뒤ｶﾅ", []string{"カタ", "カナ"}},
		{"no reuse", "いきさざえ", "이키사ざえ 이케사ざえ", nil},
		{"wrong order", "いけさざえ", "앞ざえ 뒤いけ", nil},
		{"one unrelated", "いきさざえ", "이키사ざえ 다른말かな", nil},
		{"no gaps inside run", "いきさざえ", "남은いきざえ", nil},
		{"clean", "いきさざえ いけさざえ", "이키사자에, 이케사자에", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := []srt.Segment{{ID: 1, Lines: []string{tc.source}}}
			target := []srt.Segment{{ID: 1, Lines: strings.Split(tc.target, "\n")}}
			a, err := Detect(source, target, DetectOptions{ScriptSpec: "Hiragana,Katakana"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == nil {
				if len(a.Candidates) != 0 {
					t.Fatalf("unexpected candidates: %+v", a.Candidates)
				}
				return
			}
			if len(a.Candidates) != 1 {
				t.Fatalf("want one candidate, got %d", len(a.Candidates))
			}
			got := a.Candidates[0]
			if !slices.Equal(got.Residues, tc.want) || got.FilteredTargetText != strings.Join(tc.want, "") {
				t.Fatalf("got %+v, want runs %q", got, tc.want)
			}
		})
	}
}

func TestAutoDetectRepeatedResidueOncePerCue(t *testing.T) {
	source := []srt.Segment{
		{ID: 1, Lines: []string{"いけさざえといきさざえ"}},
		{ID: 2, Lines: []string{"ほかのことば"}},
	}
	target := []srt.Segment{
		{ID: 1, Lines: []string{"이케사ざえ와 이키사ざえ"}},
		// Keep Hiragana below the automatic selection threshold.
		{ID: 2, Lines: []string{strings.Repeat("한국어 문장 ", 50)}},
	}
	a, err := Detect(source, target, DetectOptions{ScriptSpec: AutoScripts})
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Candidates) != 1 || a.Candidates[0].ID != 1 ||
		!slices.Equal(a.Candidates[0].Residues, []string{"ざえ", "ざえ"}) {
		t.Fatalf("expected both fragments in one candidate, got %+v", a.Candidates)
	}
}

func TestDetectSelectedScriptResidue(t *testing.T) {
	source := []srt.Segment{
		{ID: 1, StartTime: "00:00:01,000", EndTime: "00:00:02,000", Lines: []string{"今日は になって 話した"}},
		{ID: 2, StartTime: "00:00:03,000", EndTime: "00:00:04,000", Lines: []string{"ノー と 言った"}},
		{ID: 3, StartTime: "00:00:05,000", EndTime: "00:00:06,000", Lines: []string{"2026 年 の 話"}},
	}
	target := []srt.Segment{
		{ID: 1, StartTime: "00:00:01,000", EndTime: "00:00:02,000", Lines: []string{"오늘 になって 말했다"}},
		{ID: 2, StartTime: "00:00:03,000", EndTime: "00:00:04,000", Lines: []string{"노라고 말했다"}},
		{ID: 3, StartTime: "00:00:05,000", EndTime: "00:00:06,000", Lines: []string{"2026년에 말했다"}},
	}
	artifact, err := Detect(source, target, DetectOptions{
		SourceLanguage: language.ByCode("ja"),
		TargetLanguage: language.ByCode("ko"),
		ScriptSpec:     "hiragana,katakana",
	})
	if err != nil {
		t.Fatalf("Detect failed: %v", err)
	}
	if len(artifact.Candidates) != 1 {
		t.Fatalf("expected one candidate, got %d: %#v", len(artifact.Candidates), artifact.Candidates)
	}
	got := artifact.Candidates[0]
	if got.ID != 1 {
		t.Fatalf("expected ID 1, got %d", got.ID)
	}
	if got.FilteredTargetText != "になって" {
		t.Fatalf("unexpected filtered target: %q", got.FilteredTargetText)
	}
}

func TestDetectAutoSelectsSourceDominantResidueScript(t *testing.T) {
	source := []srt.Segment{
		{ID: 1, StartTime: "00:00:01,000", EndTime: "00:00:02,000", Lines: []string{"あいうえお かきくけこ さしすせそ ABC"}},
		{ID: 2, StartTime: "00:00:03,000", EndTime: "00:00:04,000", Lines: []string{"たちつてと なにぬねの"}},
	}
	target := []srt.Segment{
		{ID: 1, StartTime: "00:00:01,000", EndTime: "00:00:02,000", Lines: []string{strings.Repeat("한국어문장", 20) + " あい"}},
		{ID: 2, StartTime: "00:00:03,000", EndTime: "00:00:04,000", Lines: []string{"한국어 문장"}},
	}
	artifact, err := Detect(source, target, DetectOptions{
		SourceLanguage: language.ByCode("ja"),
		TargetLanguage: language.ByCode("ko"),
		ScriptSpec:     AutoScripts,
	})
	if err != nil {
		t.Fatalf("Detect failed: %v", err)
	}
	if len(artifact.Config.SelectedScripts) != 1 || artifact.Config.SelectedScripts[0] != "Hiragana" {
		t.Fatalf("expected auto Hiragana, got %#v", artifact.Config.SelectedScripts)
	}
	if len(artifact.Candidates) != 1 || artifact.Candidates[0].ID != 1 {
		t.Fatalf("expected one residue candidate for ID 1, got %#v", artifact.Candidates)
	}
}

func TestParseScriptListNormalizesNames(t *testing.T) {
	scripts, auto, err := ParseScriptList("old-hungarian, katakana")
	if err != nil {
		t.Fatalf("ParseScriptList failed: %v", err)
	}
	if auto {
		t.Fatalf("expected explicit scripts, got auto")
	}
	got := scriptNames(scripts)
	want := []string{"Katakana", "Old_Hungarian"}
	if len(got) != len(want) {
		t.Fatalf("got %#v want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %#v want %#v", got, want)
		}
	}
}
