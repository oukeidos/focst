package chunker

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/oukeidos/focst/internal/srt"
	"github.com/rivo/uniseg"
)

// Scores are relative preferences from the offline boundary experiment, not probabilities.
type boundarySignal struct {
	punctuation string
	gap, score  int
}

func (b boundarySignal) confidence() string {
	switch {
	case b.score >= 40:
		return "high"
	case b.score >= 13:
		return "medium"
	default:
		return "low"
	}
}

// End indices are exclusive. Prefer smaller moves, then the earlier cut on ties.
func chooseBoundary(signals []boundarySignal, lo, hi, target int) int {
	best := target
	cost := func(i int) int { return abs(i-target) - signals[i].score }
	for i := lo; i <= hi; i++ {
		if cost(i) < cost(best) || cost(i) == cost(best) && abs(i-target) < abs(best-target) {
			best = i
		}
	}
	return best
}

// Normalize pauses against the file's typical positive gap. Uniform gaps carry no information.
func cueGaps(rows []srt.Segment) ([]int, float64) {
	gaps := make([]int, len(rows))
	var positive []int
	for i := 1; i < len(rows); i++ {
		end, e := srt.ParseTimestamp(rows[i-1].EndTime)
		start, f := srt.ParseTimestamp(rows[i].StartTime)
		if e != nil || f != nil {
			continue
		}
		gaps[i] = int((start - end).Milliseconds())
		if gaps[i] > 0 {
			positive = append(positive, gaps[i])
		}
	}
	n := len(positive)
	if n == 0 || slices.Min(gaps[1:]) == slices.Max(gaps[1:]) {
		return gaps, 0
	}
	slices.Sort(positive)
	median := float64(positive[(n-1)/2]+positive[n/2]) / 2
	return gaps, max(400, min(2600, median))
}

func boundarySignals(rows []srt.Segment) []boundarySignal {
	out := make([]boundarySignal, len(rows))
	if len(rows) < 2 {
		return out
	}
	gaps, scale := cueGaps(rows)
	line := func(i int) string { return strings.TrimSpace(strings.Join(rows[i].Lines, " ")) }
	left := line(0)
	var opens []int
	for i := 1; i < len(rows); i++ {
		right := line(i)
		for _, r := range left {
			switch {
			case unicode.Is(unicode.Ps, r) || unicode.Is(unicode.Pi, r):
				opens = append(opens, i)
			case len(opens) > 0 && (unicode.Is(unicode.Pe, r) || unicode.Is(unicode.Pf, r)):
				opens = opens[:len(opens)-1]
			}
		}
		// Don't let a single unmatched quote affect the rest of the file.
		for len(opens) > 0 && i-opens[0] >= 6 {
			opens = opens[1:]
		}
		signal := textSignal(left, right)
		a, b := rows[i-1].VoiceName, rows[i].VoiceName
		if a != "" && b != "" && a != b || strings.HasPrefix(right, "- ") || strings.HasPrefix(right, "– ") || strings.HasPrefix(right, "— ") {
			signal.score += 6
		}
		if len(opens) > 0 {
			signal.score -= 17
		} else if endsInCloser(left) {
			signal.score += 5
		}
		signal.gap = gaps[i]
		if signal.gap < 0 {
			signal.score -= 15
		} else if scale > 0 && signal.gap > 200 {
			signal.score += min(32, int(math.RoundToEven(17*math.Log2(1+float64(signal.gap-200)/scale))))
		}
		out[i] = signal
		left = right
	}
	return out
}

func endsInCloser(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.Is(unicode.Pe, r) || unicode.Is(unicode.Pf, r) || r == '"' || r == '\''
}

// Check the boundary with the following cue so end-of-input isn't counted as a sentence break.
func unicodeBreak(left, right string) bool {
	rest, state := left+" "+right, -1
	for len(rest) > len(right) {
		_, rest, state = uniseg.FirstSentenceInString(rest, state)
	}
	return len(right) > 0 && len(rest) == len(right)
}

func ellipsis(s string) bool {
	return strings.HasSuffix(s, "...") || strings.HasSuffix(s, "…") || strings.HasSuffix(s, "‥") || strings.HasSuffix(s, "⋯")
}

func textSignal(left, right string) boundarySignal {
	b := boundarySignal{punctuation: PunctuationNonterminal}
	t := strings.TrimRightFunc(left, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.Is(unicode.Pe, r) || unicode.Is(unicode.Pf, r) || r == '"' || r == '\''
	})
	last, size := utf8.DecodeLastRuneInString(t)
	prev := t[:len(t)-size]
	before, n := utf8.DecodeLastRuneInString(prev)
	prior, _ := utf8.DecodeLastRuneInString(prev[:len(prev)-n])
	next, _ := utf8.DecodeRuneInString(right)
	stop := unicode.Is(unicode.Sentence_Terminal, last)
	dot := strings.ContainsRune(".．﹒", last)
	initial := unicode.IsUpper(before) && (len(prev) == n || unicode.IsSpace(prior) || prior == '.')
	switch {
	case ellipsis(t) || stop && ellipsis(prev):
		b.punctuation = PunctuationWeakTerminal
		b.score = 9
	case dot && (initial || unicode.IsDigit(before) && unicode.IsDigit(next)):
		b.score = -50
	case stop:
		split := unicodeBreak(left, right)
		if dot && !split {
			b.punctuation = PunctuationWeakTerminal
			b.score = 9
		} else {
			b.punctuation = PunctuationStrongTerminal
			b.score = 40
			if split {
				b.score += 3
			}
		}
	case unicode.Is(unicode.Pd, last) || strings.ContainsRune(",،、;:؛，；：､﹐﹑﹔﹕", last):
		b.score = -29
	}
	visible, _ := utf8.DecodeLastRuneInString(strings.TrimRight(t, "\ufe0e\ufe0f"))
	if strings.ContainsRune("➡→➜⇒↪⟶", visible) {
		b.score -= 120
	}
	return b
}
