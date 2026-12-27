package srt

import (
	"reflect"
	"strings"
	"testing"
)

func TestReviewTimingBounds(t *testing.T) {
	for _, tc := range []struct {
		name, start, end, next, want string
		chars                        int
	}{
		{"minimum", "00:00:00,000", "00:00:00,400", "", "00:00:00,800", 1},
		{"short extension cap", "00:00:00,000", "00:00:00,200", "", "00:00:00,700", 1},
		{"last cue ceiling", "00:45:06,330", "00:45:08,000", "", "00:45:08,164", 22},
		{"no floating drift", "00:45:06,330", "00:45:08,000", "00:45:09,000", "00:45:08,000", 12},
		{"no forced gap", "00:00:00,000", "00:00:00,500", "00:00:00,500", "00:00:00,500", 100},
		{"tiny gap", "00:00:00,000", "00:00:00,500", "00:00:00,503", "00:00:00,500", 100},
		{"leave 5ms", "00:00:00,000", "00:00:00,500", "00:00:00,900", "00:00:00,895", 100},
		{"no zero duration", "00:00:00,000", "00:00:00,500", "00:00:00,005", "00:00:00,500", 100},
		{"long extension cap", "00:00:00,000", "00:00:00,500", "00:00:30,000", "00:00:01,000", 100},
		{"seven second cap", "00:00:01,000", "00:00:07,800", "", "00:00:08,000", 100},
		{"original long cue", "00:00:01,000", "00:00:09,000", "", "00:00:09,000", 100},
		{"unknown next start", "00:00:00,000", "00:00:00,500", "bad", "00:00:00,500", 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []Segment{{ID: 1, StartTime: tc.start, EndTime: tc.end, Lines: []string{strings.Repeat("가", tc.chars)}}}
			if tc.next != "" {
				rows = append(rows, Segment{ID: 2, StartTime: tc.next, EndTime: "00:46:00,000", Lines: []string{"A"}})
			}
			report := ReviewTiming(rows, 16, 12, true)
			if rows[0].StartTime != tc.start || rows[0].EndTime != tc.want || (report.Extended == 1) != (tc.end != tc.want) {
				t.Fatal(rows, report)
			}
		})
	}
}

func TestTimingConflicts(t *testing.T) {
	for _, times := range [][][2]string{
		{{"00:00:00,000", "00:00:00,600"}, {"00:00:00,500", "00:00:00,700"}},
		{{"00:00:00,000", "00:00:05,000"}, {"00:00:01,000", "00:00:01,100"}, {"00:00:02,000", "00:00:02,100"}},
		{{"00:00:02,000", "00:00:02,200"}, {"00:00:00,000", "00:00:00,100"}},
		{{"00:00:01,000", "00:00:01,300"}, {"00:00:01,000", "00:00:01,300"}},
	} {
		var rows []Segment
		for i, p := range times {
			rows = append(rows, Segment{ID: i + 1, StartTime: p[0], EndTime: p[1], Lines: []string{"a"}})
		}
		before := append([]Segment(nil), rows...)
		r := ReviewTiming(rows, 16, 12, true)
		if r.Conflicts != len(rows) || !reflect.DeepEqual(rows, before) {
			t.Fatal(rows, r)
		}
	}
	invalid := []Segment{{StartTime: "bad", EndTime: "bad"}, {StartTime: "00:00:01,000", EndTime: "00:00:00,000"}, {StartTime: "00:00:01,000", EndTime: "00:00:01,000"}}
	if r := ReviewTiming(invalid, 16, 12, true); r.Invalid != 3 || r.Extended != 0 {
		t.Fatal(r)
	}
}

func TestTimingGraphemesAndDiagnostics(t *testing.T) {
	rows := []Segment{{ID: 1, StartTime: "00:00:00,000", EndTime: "00:00:00,700", Lines: []string{"👨‍👩‍👧‍👦e\u0301a b", "한中あ", "ก้కా"}}}
	// Ten graphemes, including the space but no line breaks.
	r := ReviewTiming(rows, 4, 12, false)
	if !strings.Contains(r.Summary(), "Fast cues · 1") {
		t.Fatal(r.Summary())
	}
	if r.Extended != 0 || r.LongLines != 1 || r.ExtraLines != 1 || r.TooShort != 1 || r.TooFast != 1 || rows[0].EndTime != "00:00:00,700" {
		t.Fatal(r, rows)
	}
	r = ReviewTiming(rows, 4, 12, true)
	if r.Extended != 1 || r.TooShort+r.TooFast != 0 || rows[0].EndTime != "00:00:00,834" {
		t.Fatal(r, rows)
	}
}
