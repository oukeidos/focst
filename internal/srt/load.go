package srt

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/asticode/go-astisub"
	"github.com/google/uuid"
	"golang.org/x/net/html"
)

// Load selects the subtitle format by extension.
func Load(path string) ([]Segment, error) {
	rows, _, err := LoadSnapshot(path)
	return rows, err
}

// LoadSnapshot hashes exactly the bytes that were parsed, even if the file
// changes during translation. The digest uses the recovery log's sha256: format.
func LoadSnapshot(path string) ([]Segment, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	rows, err := decode(strings.ToLower(filepath.Ext(path)), data)
	if err != nil {
		return nil, "", fmt.Errorf("reading %s: %w", path, err)
	}
	return rows, fmt.Sprintf("sha256:%x", sha256.Sum256(data)), nil
}

func decode(ext string, data []byte) ([]Segment, error) {
	r := bytes.NewReader(data)
	var subs *astisub.Subtitles
	var err error
	switch ext {
	case ".srt", ".ssa", ".ass", ".vtt":
		subs, err = readTextSubtitles(ext, data)
	case ".stl":
		subs, err = readSTL(data)
	case ".ts":
		subs, err = astisub.ReadFromTeletext(r, astisub.TeletextOptions{})
	case ".ttml":
		subs, err = astisub.ReadFromTTML(r)
	default:
		return nil, astisub.ErrInvalidExtension
	}
	if err != nil {
		return nil, err
	}
	return fromAstisub(subs), nil
}

// astisub drops scanner errors, including an overlong dialogue line and the
// entire rest of the file. Give it a short placeholder for just those lines
// so it still handles cue boundaries, timestamps, indexing and ordinary text.
func readTextSubtitles(ext string, data []byte) (*astisub.Subtitles, error) {
	if bytes.IndexByte(data, '\r') >= 0 {
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	}
	var compact bytes.Buffer
	var saved map[string]string
	offset, copied, number := 0, 0, 0
	for raw := range bytes.Lines(data) {
		number++
		line := bytes.TrimSuffix(raw, []byte("\n"))
		start := offset
		offset += len(raw)
		if _, times, ok := bytes.Cut(line, []byte("-->")); ok && (ext == ".srt" || ext == ".vtt") {
			// astisub indexes the first field after the arrow unconditionally.
			end, _, _ := bytes.Cut(times, []byte("-->"))
			if len(bytes.TrimSpace(end)) == 0 {
				return nil, fmt.Errorf("%s line %d: missing end timestamp", ext, number)
			}
			if len(line) >= bufio.MaxScanTokenSize {
				return nil, fmt.Errorf("%s line %d: timestamp line is too long", ext, number)
			}
		}
		if len(line) < bufio.MaxScanTokenSize {
			continue
		}
		if ext != ".srt" {
			return nil, fmt.Errorf("%s line %d is too long to read safely", ext, number)
		}
		if !utf8.Valid(line) {
			return nil, fmt.Errorf("SRT line %d: invalid UTF-8", number)
		}
		text, err := longSRTText(bytes.TrimSpace(line))
		if err != nil {
			return nil, fmt.Errorf("SRT line %d: %w", number, err)
		}
		compact.Write(data[copied:start])
		if text != "" {
			if saved == nil {
				saved = make(map[string]string)
			}
			key := uuid.NewString()
			saved[key] = text
			compact.WriteString(key)
		}
		compact.WriteByte('\n')
		copied = offset
	}
	switch ext {
	case ".vtt":
		return astisub.ReadFromWebVTT(bytes.NewReader(data))
	case ".ass", ".ssa":
		return astisub.ReadFromSSA(bytes.NewReader(data))
	}
	if copied == 0 {
		return astisub.ReadFromSRT(bytes.NewReader(data))
	}
	compact.Write(data[copied:])
	subs, err := astisub.ReadFromSRT(&compact)
	if err != nil {
		return nil, err
	}
	for _, item := range subs.Items {
		for i, line := range item.Lines {
			key := line.String()
			if text, ok := saved[key]; ok {
				delete(saved, key)
				item.Lines[i].Items = []astisub.LineItem{{Text: text}}
			}
		}
	}
	if len(saved) != 0 {
		return nil, fmt.Errorf("SRT contains a long line outside a valid subtitle cue")
	}
	return subs, nil
}

// Match astisub's plain-text extraction. Full HTML entity decoding, if
// requested, still belongs to preprocessing.
func longSRTText(raw []byte) (string, error) {
	tokens := html.NewTokenizer(bytes.NewReader(raw))
	var out strings.Builder
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			if tokens.Err() != io.EOF {
				return "", tokens.Err()
			}
			return out.String(), nil
		case html.TextToken:
			if text := tokens.Raw(); len(bytes.TrimSpace(text)) > 0 {
				out.WriteString(htmlTextReplacer.Replace(string(text)))
			}
		}
	}
}

var htmlTextReplacer = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&nbsp;", "\u00a0")
