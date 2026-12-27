package srt

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rivo/uniseg"
)

// TimingVersion covers the counting unit, limits, rounding and order of passes.
const TimingVersion = "grapheme-ms-v1"

const (
	minDisplayMS   = 800
	maxExtensionMS = 500
	maxDisplayMS   = 7000
	extensionGapMS = 5
)

// TimingReport counts cues, not lines. A cue may have more than one issue.
type TimingReport struct {
	CPL, CPS                              int
	Extended, TooFast, TooShort, Overlong int
	LongLines, ExtraLines                 int
	Invalid, Conflicts                    int
	FastCueIDs                            []int
}

func (r TimingReport) Summary() string {
	s := fmt.Sprintf("Subtitle timing · %d extended · %d above %d chars/s", r.Extended, r.TooFast, r.CPS)
	if len(r.FastCueIDs) > 0 {
		var ids []string
		for _, id := range r.FastCueIDs {
			ids = append(ids, strconv.Itoa(id))
		}
		if r.TooFast > len(ids) {
			ids = append(ids, "…")
		}
		s += "\nFast cues · " + strings.Join(ids, ", ")
	}
	if r.TooShort+r.Overlong > 0 {
		s += fmt.Sprintf("\n%d under 0.8 s · %d over 7 s", r.TooShort, r.Overlong)
	}
	if r.Invalid+r.Conflicts > 0 {
		s += fmt.Sprintf("\nKept original times · %d invalid · %d overlapping or out of order", r.Invalid, r.Conflicts)
	}
	if r.LongLines+r.ExtraLines > 0 {
		s += fmt.Sprintf("\n%d cues over %d chars/line · %d over two lines", r.LongLines, r.CPL, r.ExtraLines)
	}
	return s
}

// ReviewTiming measures the final text once. It can extend an end into free
// space, but never creates a gap by shortening a cue or moves a start.
func ReviewTiming(segments []Segment, cpl, cps int, extend bool) TimingReport {
	if cps <= 0 {
		cps = 12
	}
	report := TimingReport{CPL: cpl, CPS: cps}

	// A suffix minimum and prefix maximum protect both sides of an overlap,
	// including nested cues and cues that arrive out of chronological order.
	type span struct {
		start, end, next int64
		valid            bool
	}
	times := make([]span, len(segments))
	next := int64(math.MaxInt64)
	for i := len(segments) - 1; i >= 0; i-- {
		a, ea := ParseTimestamp(segments[i].StartTime)
		b, eb := ParseTimestamp(segments[i].EndTime)
		times[i] = span{a.Milliseconds(), b.Milliseconds(), next, ea == nil && eb == nil && a >= 0 && b > a}
		if ea == nil && a >= 0 {
			next = min(next, a.Milliseconds())
		}
	}
	var previousEnd int64
	for i, t := range times {
		seg := &segments[i]
		var chars, widest int64
		for _, line := range seg.Lines {
			n := int64(uniseg.GraphemeClusterCount(line))
			chars += n
			widest = max(widest, n)
		}
		if cpl > 0 && widest > int64(cpl) {
			report.LongLines++
		}
		if len(seg.Lines) > 2 {
			report.ExtraLines++
		}
		if !t.valid {
			report.Invalid++
			continue
		}
		conflict := previousEnd > t.start || t.next < t.end
		previousEnd = max(previousEnd, t.end)
		if conflict {
			report.Conflicts++
		}

		// Round up to a whole millisecond. Count spaces but not line breaks.
		reading := chars * 1000 / int64(cps)
		if chars*1000%int64(cps) != 0 {
			reading++
		}
		if extend && !conflict && (i+1 == len(times) || times[i+1].valid) {
			goal := t.start + max(minDisplayMS, reading)
			limit := min(t.next-extensionGapMS, t.end+maxExtensionMS, t.start+maxDisplayMS)
			if end := min(goal, limit); end > t.end && end <= math.MaxInt64/int64(time.Millisecond) {
				t.end = end
				seg.EndTime = FormatTimestamp(time.Duration(end) * time.Millisecond)
				report.Extended++
			}
		}
		duration := t.end - t.start
		if duration < reading {
			report.TooFast++
			if len(report.FastCueIDs) < 10 {
				report.FastCueIDs = append(report.FastCueIDs, seg.ID)
			}
		}
		if duration < minDisplayMS {
			report.TooShort++
		}
		if duration > maxDisplayMS {
			report.Overlong++
		}
	}
	return report
}
