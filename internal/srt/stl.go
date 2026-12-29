package srt

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/asticode/go-astisub"
	"golang.org/x/text/unicode/norm"
)

func readSTL(data []byte) (*astisub.Subtitles, error) {
	// Unknown disk format codes leave the astisub frame rate at zero, and
	// parsing the first timecode would then divide by zero.
	if len(data) < 1024 {
		return nil, fmt.Errorf("incomplete EBU STL header")
	}
	switch string(data[3:11]) {
	case "STL25.01", "STL30.01":
		return astisub.ReadFromSTL(bytes.NewReader(data), astisub.STLOptions{})
	default:
		return nil, fmt.Errorf("unsupported EBU STL frame rate code %q (expected STL25.01 or STL30.01)", data[3:11])
	}
}

func writeSTL(buf *bytes.Buffer, subs *astisub.Subtitles, segments []Segment) error {
	// The segment model has millisecond times and no source frame rate.
	// Use the writer's default of 25 fps with open subtitles.
	subs.Metadata = &astisub.Metadata{Framerate: 25, STLDisplayStandardCode: "0"}
	for _, seg := range segments {
		// The writer stores one 112-byte text field per cue, one byte per
		// decomposed character, including accents and line separators.
		text := norm.NFD.String(strings.Join(seg.Lines, "\n"))
		if utf8.RuneCountInString(text) > 112 {
			return fmt.Errorf("cue %d exceeds the 112-byte EBU STL text field. Try SRT instead", seg.ID)
		}
		if first, _ := utf8.DecodeRuneInString(text); unicode.IsMark(first) {
			return fmt.Errorf("cue %d starts with an unsupported EBU STL combining mark. Try SRT instead", seg.ID)
		}
	}
	if err := subs.WriteToSTL(buf); err != nil {
		return err
	}
	// The library silently casts unmapped Unicode runes to bytes. Verify
	// that the exported text can be recovered before publishing the file.
	decoded, err := readSTL(buf.Bytes())
	if err != nil {
		return fmt.Errorf("EBU STL cannot represent this subtitle text. Try SRT instead: %w", err)
	}
	if len(decoded.Items) != len(segments) {
		return fmt.Errorf("EBU STL could not preserve all cues. Try SRT instead")
	}
	for i, item := range decoded.Items {
		seg := segments[i]
		if len(item.Lines) != len(seg.Lines) {
			return fmt.Errorf("EBU STL could not preserve all lines in cue %d. Try SRT instead", seg.ID)
		}
		for j, line := range item.Lines {
			if norm.NFC.String(line.String()) != norm.NFC.String(seg.Lines[j]) {
				return fmt.Errorf("cue %d contains text unsupported by EBU STL. Try SRT instead", seg.ID)
			}
		}
	}
	return nil
}
