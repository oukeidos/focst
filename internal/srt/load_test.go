package srt

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadSnapshotPreservesLongSRTAndFollowingCues(t *testing.T) {
	long := strings.Repeat("い", 22000)
	exact := strings.Repeat("a", bufio.MaxScanTokenSize)
	raw := "\ufeff1\r\n00:00:01,000 --> 00:00:02,000\r\nbefore\r\n\r\n" +
		"2\r\n00:00:03,000 --> 00:00:04,000\r\n<i>" + long + "</i> &amp; more\r\n" + exact + "\r\n\r\n" +
		"3\r\n00:00:05,000 --> 00:00:06,000\r\nafter"
	path := filepath.Join(t.TempDir(), "input.SRT")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	got, hash, err := LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(raw))); hash != want {
		t.Fatalf("snapshot hash %q, want %q", hash, want)
	}
	want := []Segment{
		{ID: 1, StartTime: "00:00:01,000", EndTime: "00:00:02,000", Lines: []string{"before"}},
		{ID: 2, StartTime: "00:00:03,000", EndTime: "00:00:04,000", Lines: []string{long + " & more", exact}},
		{ID: 3, StartTime: "00:00:05,000", EndTime: "00:00:06,000", Lines: []string{"after"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot lost or altered cues, got %d", len(got))
	}
	parsed, err := Parse(strings.NewReader(raw))
	if err != nil || !reflect.DeepEqual(parsed, want) {
		t.Fatalf("reader lost or altered cues, got %d, err %v", len(parsed), err)
	}
	out := filepath.Join(t.TempDir(), "out.srt")
	if err := Save(out, got); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(out)
	if err != nil || !reflect.DeepEqual(loaded, want) {
		t.Fatalf("round trip lost or altered cues, got %d, err %v", len(loaded), err)
	}
}

func TestMalformedSubtitleNeverReturnsPrefix(t *testing.T) {
	start := "1\n00:00:01,000 --> 00:00:02,000\nfirst\n\n2\n"
	for _, tc := range []struct{ ext, raw, cause string }{
		{".srt", start + "00:00:03,000 -->  \r\n", "line 6: missing end timestamp"},
		{".srt", start + "00:00:03,000 --> --> 00:00:04,000", "line 6: missing end timestamp"},
		{".srt", start + "00:00:03,000 --> 00:00:04,000\n" + strings.Repeat("a", 65536) + "\xff", "invalid UTF-8"},
		{".vtt", "WEBVTT\n\n00:00.000 -->", "line 3: missing end timestamp"},
		{".vtt", "WEBVTT\n\n00:00.000 --> 00:02.000\n" + strings.Repeat("a", 65536), "line 4"},
		{".ass", "[Events]\nDialogue: " + strings.Repeat("a", 65536), "line 2"},
	} {
		path := filepath.Join(t.TempDir(), "input"+tc.ext)
		if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		if rows, hash, err := LoadSnapshot(path); err == nil || !strings.Contains(err.Error(), tc.cause) || rows != nil || hash != "" {
			t.Errorf("%s: got rows=%d hash=%q err=%v, want %q", tc.ext, len(rows), hash, err, tc.cause)
		}
	}
}

func TestSTLRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.stl")
	segments := []Segment{
		{ID: 1, StartTime: "00:00:01,040", EndTime: "00:00:02,080", Lines: []string{"Hello", "Café!"}},
		{ID: 2, StartTime: "00:00:03,000", EndTime: "00:00:04,000", Lines: []string{strings.Repeat("a", 112)}},
	}
	if err := SaveNew(path, segments); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < 1024 || string(data[3:11]) != "STL25.01" {
		t.Fatalf("missing 25 fps header: %v", err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, segments) {
		t.Fatalf("round trip got %+v, err %v", got, err)
	}
	copy(data[3:11], "STL30.01")
	if rows, err := decode(".stl", data); err != nil || rows[0].StartTime != "00:00:01,033" {
		t.Fatalf("30 fps read got %+v, err %v", rows, err)
	}
	copy(data[3:11], "        ")
	for _, damaged := range [][]byte{data, data[:10]} {
		if rows, err := decode(".stl", damaged); err == nil || rows != nil {
			t.Fatalf("malformed STL accepted: %+v", rows)
		}
	}
}

func TestSTLRejectsLossyEncodingBeforePublishing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.stl")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"안녕하세요", "漢字", "\u0301abc", strings.Repeat("é", 57)} {
		segments := []Segment{{ID: 1, StartTime: "00:00:00,000", EndTime: "00:00:01,000", Lines: []string{line}}}
		if err := Save(path, segments); err == nil || !strings.Contains(err.Error(), "SRT") {
			t.Errorf("expected a clear fallback message, got %v", err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
			t.Fatal("existing subtitle was replaced on failed export")
		}
	}
}
