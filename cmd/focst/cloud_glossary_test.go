package main

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/pipeline"
)

func TestGlossaryOptions(t *testing.T) {
	for _, tc := range []struct {
		mode, flags            string
		auto, review, windowed bool
	}{
		{"openrouter", "", true, false, false}, {"gemini", "", true, false, false}, {"openai", "--review-glossary", true, true, false},
		{"local", "", false, false, false}, {"local", "--auto-glossary", true, false, false}, {"openrouter", "--glossary-file=terms.json", false, false, false},
		{"gemini", "--auto-glossary=false", false, false, false}, {"openrouter", "--glossary-runs=2", true, false, true},
	} {
		cmd := newRootCmd()
		var opts translateOptions
		cmd.ResetFlags()
		addTranslateFlags(cmd, &opts)
		if err := cmd.ParseFlags(strings.Fields(tc.flags)); err != nil {
			t.Fatal(err)
		}
		cfg := pipeline.Config{Provider: tc.mode}
		if err := applyTranslationOptions(cmd, &opts, &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.AutoGlossary != tc.auto || (cfg.ReviewGlossary != nil) != tc.review || cfg.WindowedGlossary != tc.windowed {
			t.Error(tc)
		}
	}
}

func TestReviewTerms(t *testing.T) {
	rows, err := reviewTerms(context.Background(), []glossary.Entry{{Source: "Ann", Rendering: "앤"}, {Source: "Tom", Rendering: "톰"}}, strings.NewReader("1 안 나\n2\n\n"), io.Discard)
	if err != nil || len(rows) != 1 || rows[0].Rendering != "안 나" {
		t.Fatal(rows, err)
	}
}
