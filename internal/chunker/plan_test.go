package chunker

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/oukeidos/focst/internal/srt"
)

func makeSegments(n int) []srt.Segment {
	segments := make([]srt.Segment, n)
	for i := range segments {
		segments[i] = srt.Segment{
			ID:        i + 1,
			StartTime: "00:00",
			EndTime:   "00:01",
			Lines:     []string{"segment"},
		}
	}
	return segments
}

func TestClassifyPunctuation(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "strong period", text: "This is done.", want: PunctuationStrongTerminal},
		{name: "strong with closing quote", text: `This is done."`, want: PunctuationStrongTerminal},
		{name: "cjk strong", text: "끝났다。", want: PunctuationStrongTerminal},
		{name: "ellipsis weak", text: "Wait...", want: PunctuationWeakTerminal},
		{name: "unicode ellipsis weak", text: "Wait…", want: PunctuationWeakTerminal},
		{name: "dash continuation", text: "Wait-", want: PunctuationNonterminal},
		{name: "comma nonterminal", text: "Wait,", want: PunctuationNonterminal},
		{name: "plain nonterminal", text: "Wait", want: PunctuationNonterminal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := textSignal(tt.text, "Next").punctuation
			if got != tt.want {
				t.Fatalf("ClassifyPunctuation(%q) = %s, want %s", tt.text, got, tt.want)
			}
		})
	}
}

func TestPlanChunks_PrefersEarlierEquivalentBoundary(t *testing.T) {
	segments := makeSegments(12)
	segments[3].Lines = []string{"Earlier sentence."}
	segments[5].Lines = []string{"Later sentence."}
	segments[4].Lines = []string{"Next"}
	segments[6].Lines = []string{"Next"}

	chunks, plan, err := PlanChunks(segments, PlanOptions{
		NominalSize:         5,
		MinSize:             4,
		MaxSize:             6,
		ContextSize:         1,
		EnableSentenceAware: true,
	})
	if err != nil {
		t.Fatalf("PlanChunks failed: %v", err)
	}
	if got := chunks[0].EndIndex; got != 4 {
		t.Fatalf("first chunk end index = %d, want 4", got)
	}
	if got := plan.Chunks[0].EndID; got != 4 {
		t.Fatalf("first planned end id = %d, want 4", got)
	}
	if got := plan.Chunks[0].Planner; got != PlannerDeterministic {
		t.Fatalf("planner = %s, want %s", got, PlannerDeterministic)
	}
	if got := plan.Chunks[0].PunctuationClass; got != PunctuationStrongTerminal {
		t.Fatalf("punctuation class = %s, want %s", got, PunctuationStrongTerminal)
	}
	if len(chunks[0].Context.After) != 1 || chunks[0].Context.After[0].ID != 5 {
		t.Fatalf("unexpected after context: %+v", chunks[0].Context.After)
	}
}

func TestChunksFromPlan_ReconstructsVariableRangesAndContext(t *testing.T) {
	segments := makeSegments(7)
	plan := ChunkPlan{Chunks: []PlannedChunk{
		{Index: 0, StartIndex: 0, EndIndex: 3, StartID: 1, EndID: 3},
		{Index: 1, StartIndex: 3, EndIndex: 7, StartID: 4, EndID: 7},
	}}

	chunks, err := ChunksFromPlan(segments, 1, plan)
	if err != nil {
		t.Fatalf("ChunksFromPlan failed: %v", err)
	}
	if len(chunks) != 2 {
		t.Fatalf("len(chunks) = %d, want 2", len(chunks))
	}
	if got := chunks[1].StartIndex; got != 3 {
		t.Fatalf("chunk 1 start index = %d, want 3", got)
	}
	if len(chunks[1].Context.Before) != 1 || chunks[1].Context.Before[0].ID != 3 {
		t.Fatalf("unexpected before context: %+v", chunks[1].Context.Before)
	}
}

func TestBoundarySignals(t *testing.T) {
	for _, pair := range [][2]string{{"終わり｡", "次"}, {"「終わり！」", "次"}, {"لماذا؟", "نعم"}, {"समाप्त।", "आगे"}, {"끝.", "다음"}} {
		if textSignal(pair[0], pair[1]).punctuation != PunctuationStrongTerminal {
			t.Errorf("missed %q", pair)
		}
	}
	for _, pair := range [][2]string{{"3.", "14"}, {"J.", "Smith"}, {"left➡️", "right"}, {"", "next"}, {"」", ""}} {
		if textSignal(pair[0], pair[1]).punctuation == PunctuationStrongTerminal {
			t.Errorf("false terminal %q", pair)
		}
	}
}

func TestWebVTTVoiceChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voices.vtt")
	const data = "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\n<v A>One\n\n00:00:01.000 --> 00:00:02.000\n<v A>Two\n\n00:00:02.000 --> 00:00:03.000\n<v B>Three\n\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := srt.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	v = srt.PreprocessForPathWithOptions(v, "en", path, true)
	signals := boundarySignals(v)
	if len(v) != 3 || v[0].Lines[0] != "One" || signals[1].score != 0 || signals[2].score <= 0 {
		t.Fatalf("voices: %+v signals: %+v", v, signals)
	}
}

func TestBoundaryTimingAndFallback(t *testing.T) {
	rows := makeSegments(12)
	opts := PlanOptions{NominalSize: 5, MinSize: 4, MaxSize: 6, EnableSentenceAware: true}
	check := func(want int, low bool) {
		t.Helper()
		chunks, plan, err := PlanChunks(rows, opts)
		if err != nil {
			t.Fatal(err)
		}
		first := plan.Chunks[0]
		if first.EndIndex != want || (first.Confidence == "low") != low {
			t.Fatalf("unexpected first chunk %+v", first)
		}
		next := 1
		for _, chunk := range chunks {
			for _, q := range chunk.Target {
				if q.ID != next {
					t.Fatalf("got %d, want %d", q.ID, next)
				}
				next++
			}
		}
		if next != len(rows)+1 {
			t.Fatal("incomplete plan")
		}
	}
	check(5, true)
	for i := range rows {
		rows[i].StartTime = fmt.Sprintf("00:00:%02d,000", i*3)
		rows[i].EndTime = fmt.Sprintf("00:00:%02d,000", i*3+2)
	}
	check(5, true) // every cue has the same pause
	rows[5].EndTime = "00:00:15,100"
	check(6, false)
	rows[5].Lines = []string{"continuation➡"}
	check(5, false)
	opts.EnableSentenceAware = false
	rows[3].Lines = []string{"Done!"}
	check(5, false)
}
