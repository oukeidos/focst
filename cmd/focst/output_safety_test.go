package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oukeidos/focst/internal/apperrors"
)

const safetySRT = "1\n00:00:01,000 --> 00:00:02,000\nこんにちは\n\n2\n00:00:03,000 --> 00:00:04,000\nいいね\n\n3\n00:00:05,000 --> 00:00:06,000\nさようなら\n"

func TestJobPathCollisionsBeforeAnyWrite(t *testing.T) {
	dir := isolateCLI(t)
	t.Chdir(dir)
	for _, name := range []string{"src.srt", "ko.srt"} {
		if err := os.WriteFile(name, []byte(safetySRT), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(args ...string) {
		t.Helper()
		if _, err := executeCommand(t, args...); err == nil || !strings.Contains(err.Error(), "distinct paths") {
			t.Fatalf("%v: expected collision error, got %v", args, err)
		}
		for _, path := range []string{"src.srt", "ko.srt"} {
			if data, err := os.ReadFile(path); err != nil || string(data) != safetySRT {
				t.Fatalf("%s changed (%v)", path, err)
			}
		}
		if _, err := os.Stat("extra.json"); !os.IsNotExist(err) {
			t.Fatalf("created a side file before validation: %v", args)
		}
	}
	check("residue", "detect", "src.srt", "ko.srt", "--residue-scripts", "Hiragana", "--residue-report", "./src.srt", "--save-residue-candidates", "extra.json")
	check("residue", "detect", "src.srt", "ko.srt", "--residue-scripts", "Hiragana", "--save-residue-candidates", filepath.Join(dir, "ko.srt"), "--yes")
	check("residue", "detect", "src.srt", "ko.srt", "--residue-scripts", "Hiragana", "--residue-report", "extra.json", "--save-residue-candidates", "extra.json")
	check("residue", "repair", "src.srt", "ko.srt", "src.srt", "--residue-scripts", "Hiragana", "--yes")
	check("residue", "repair", "src.srt", "ko.srt", "fixed.srt", "--residue-scripts", "Hiragana", "--residue-report", "fixed.srt", "--yes")
	check("residue", "repair", "src.srt", "ko.srt", "fixed.srt", "--residue-scripts", "Hiragana", "--log-file", "ko.srt", "--yes")
	check("translate", "src.srt", "out.srt", "--log-file", "src.srt", "--yes")
	check("translate", "src.srt", "out.srt", "--residue-report", "src.srt", "--yes")
	check("translate", "src.srt", "out.srt", "--log-file", "extra.json", "--save-residue-candidates", "extra.json", "--yes")
	check("glossary", "extract", "src.srt", "extra.json", "--log-file", "src.srt", "--yes")
	if err := os.Link("src.srt", "alias.srt"); err == nil {
		check("translate", "src.srt", "out.srt", "--log-file", "alias.srt", "--yes")
		check("residue", "detect", "src.srt", "ko.srt", "--residue-scripts", "Hiragana", "--residue-report", "alias.srt", "--yes")
	}
}

func TestResidueExplicitOverwrite(t *testing.T) {
	dir := isolateCLI(t)
	t.Chdir(dir)
	if err := os.WriteFile("src.srt", []byte(safetySRT), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("report.md", []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"residue", "detect", "src.srt", "src.srt", "--residue-scripts", "Hiragana", "--residue-report", "report.md"}
	if _, err := executeCommand(t, args...); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatal(err)
	}
	if data, err := os.ReadFile("report.md"); err != nil || string(data) != "previous" {
		t.Fatal(err, string(data))
	}
	mustCLI(t, append(args, "--yes")...)
	if data, err := os.ReadFile("report.md"); err != nil || !strings.Contains(string(data), "# Source Residue Report") {
		t.Fatal(err, string(data))
	}
}

func TestResidueCommandRequestFailures(t *testing.T) {
	for _, tc := range []struct {
		name         string
		code         int
		firstSuccess bool
		wantCalls    int32
		wantKind     apperrors.Kind
	}{
		{"unauthorized", 401, false, 1, apperrors.KindAuth},
		{"forbidden", 403, false, 1, apperrors.KindAuth},
		{"rate limit", 429, false, 3, apperrors.KindRateLimit},
		{"network failure", 503, false, 3, apperrors.KindTransient},
		{"expired after one fix", 401, true, 2, apperrors.KindAuth},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := isolateCLI(t)
			t.Chdir(dir)
			if err := os.WriteFile("src.srt", []byte(safetySRT), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile("out.srt", []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					fmt.Fprint(w, `{"data":[{"id":"test"}]}`)
					return
				}
				if calls.Add(1) == 1 && tc.firstSuccess {
					fmt.Fprintf(w, `{"choices":[{"finish_reason":"stop","message":{"content":%q}}]}`, `{"id":1,"source_text":"こんにちは","text":"안녕하세요"}`)
					return
				}
				http.Error(w, "mock-private-body", tc.code)
			}))
			defer srv.Close()
			_, err := executeCommand(t, "residue", "repair", "src.srt", "src.srt", "out.srt", "--mode", "local", "--model", "test", "--llama-base-url", srv.URL+"/v1", "--residue-scripts", "Hiragana", "--residue-report", "report.md", "--yes")
			if kind, _ := apperrors.KindOf(err); kind != tc.wantKind || calls.Load() != tc.wantCalls || strings.Contains(err.Error(), "mock-private-body") {
				t.Fatalf("wrong error or request count: %v (%d calls)", err, calls.Load())
			}
			data, err := os.ReadFile("out.srt")
			if err != nil || (!tc.firstSuccess && string(data) != "previous") || (tc.firstSuccess && (!strings.Contains(string(data), "안녕하세요") || !strings.Contains(string(data), "いいね"))) {
				t.Fatalf("lost previous output or accepted corrections: %s %v", data, err)
			}
			if report, err := os.ReadFile("report.md"); err != nil || !strings.Contains(string(report), "error") || strings.Contains(string(report), "mock-private-body") {
				t.Fatal(err, string(report))
			}
		})
	}
}
