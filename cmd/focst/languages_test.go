package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/residue"
)

func TestLanguageFlagsBeforeSideEffects(t *testing.T) {
	dir := isolateCLI(t)
	out := mustCLI(t, "list")
	if strings.Count(out, "[") != 126 || strings.Contains(out, "[iw]") || strings.Contains(out, "[zh]") || !strings.Contains(out, "[he] (alias: iw)") || !strings.Contains(out, "[zh-Hans] (alias: zh)") {
		t.Fatal(out)
	}
	path := filepath.Join(dir, "existing.json")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"translate", "in.srt", "out.srt", "--names", "missing.json"},
		{"in.srt", "out.srt", "--mode", "local"},
		{"names", path, "--title", "Test"},
		{"glossary", "extract", "in.srt", path},
		{"residue", "repair", "in.srt", "out.srt", "fixed.srt"},
	} {
		_, err := executeCommand(t, append(args, "--source", "Portuguese (Brazil)", "--target", "pt")...)
		if err == nil || !strings.Contains(err.Error(), "pt-PT") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatal(err, string(data))
	}
}

func TestResidueLanguagesAndArtifactIntegrity(t *testing.T) {
	dir := isolateCLI(t)
	src, dst := filepath.Join(dir, "a.srt"), filepath.Join(dir, "b.srt")
	path := filepath.Join(dir, "candidates.json")
	for _, p := range []string{src, dst} {
		if err := os.WriteFile(p, []byte("1\n00:00:01,000 --> 00:00:02,000\nTest\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	mustCLI(t, "residue", "detect", src, dst, "--source", "Hebrew", "--target", "IW", "--residue-scripts", "Katakana")
	mustCLI(t, "residue", "detect", src, dst, "--source", "Hebrew", "--target", "pt_br", "--residue-scripts", "Katakana", "--save-residue-candidates", path)
	a, err := residue.LoadArtifact(path)
	if err != nil || a.SourceLanguage != "he" || a.TargetLanguage != "pt-BR" {
		t.Fatal(a, err)
	}
	opts := residueOptions{sourceLangCode: "he", targetLangCode: "pt-BR", residueCandidatesPath: path}
	for _, tc := range []struct {
		source, target string
		valid          bool
	}{{"iw", "pt_BR", true}, {"iw", "pt", false}, {"pt-BR", "he", false}, {"he", "pt-BR", false}} {
		a.SourceLanguage, a.TargetLanguage = tc.source, tc.target
		if tc.source == "he" {
			a.Input.TranslatedSegmentsChecksum = "wrong"
		}
		if err := residue.SaveArtifact(path, a, true); err != nil {
			t.Fatal(err)
		}
		_, _, _, err := loadOrDetectResidue(src, dst, &opts)
		if (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
