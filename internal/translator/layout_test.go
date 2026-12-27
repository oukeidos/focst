package translator

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

func TestLayoutAndContext(t *testing.T) {
	rows := []srt.Segment{
		{ID: 1, Lines: []string{"前", "文"}},
		{ID: 2, Lines: []string{"君は？", "私？"}},
		{ID: 3, Lines: []string{"後", "文"}},
	}
	for _, tt := range []struct {
		name       string
		local, cpl bool
	}{{"C", false, false}, {"D", false, true}, {"L3", true, false}} {
		t.Run(tt.name, func(t *testing.T) {
			out := translation.TranslatedSegment{ID: 2, Text: "  넌?\n내가?\\n아주 긴 문장이라 세 번째 줄이더라도 자르지 않아요   "}
			if tt.local {
				out.SourceText = "君は？\n私？"
			}
			c := &stubClient{Response: &translation.ResponseData{Translations: []translation.TranslatedSegment{out}}}
			tr, err := NewTextTranslator(c, 1, 1, 1, language.ByCode("ja"), language.ByCode("ko"))
			if err != nil {
				t.Fatal(err)
			}
			tr.SetSourceEchoRequired(tt.local)
			tr.SetPromptCPL(tt.cpl)
			tr.SetNamesMapping(map[string]string{"山田": "야마다"})
			result, failed, err := tr.TranslateChunks(context.Background(), rows, []int{1}, nil)
			if err != nil || len(failed) > 0 {
				t.Fatal(err, failed)
			}
			if !reflect.DeepEqual(result[1].Lines, []string{"넌?", "내가?", "아주 긴 문장이라 세 번째 줄이더라도 자르지 않아요"}) {
				t.Fatalf("output changed: %+v", result)
			}
			r := c.Request
			if r.ContextBefore[0].SourceText != "前\n文" || r.Target[0].SourceText != "君は？\n私？" || r.ContextAfter[0].SourceText != "後\n文" {
				t.Fatalf("wrong input %+v", r)
			}
			if strings.Contains(c.Prompt, "one-line") || strings.Contains(c.Prompt, "line1") || strings.Count(c.Prompt, "Use at most two lines") != 1 || !strings.Contains(c.Prompt, "山田 -> 야마다") || !strings.Contains(c.Prompt, `Do NOT use "/" as a line-break substitute`) || strings.Contains(c.Prompt, "Keep each line to 16 characters or fewer, including spaces.") != tt.cpl || strings.Contains(c.Prompt, "first copy the exact target") != tt.local {
				t.Fatal(c.Prompt)
			}
			if tt.local {
				for _, echo := range []string{"君は？ 私？", "君は？\n私？ ", ""} {
					c.Response.Translations[0].SourceText = echo
					if _, err := tr.mergeResults(rows[1:2], c.Response); err == nil {
						t.Errorf("accepted %q", echo)
					}
				}
			}
		})
	}
}

func TestAdaptationInstruction(t *testing.T) {
	for _, local := range []bool{false, true} {
		for _, pair := range [][2]string{{"ja", "ko"}, {"zh", "zh-Hant"}, {"zh-Hant", "zh-Hans"}, {"en-US", "en-GB"}} {
			a, b, err := language.Pair(pair[0], pair[1])
			if err != nil {
				t.Fatal(err)
			}
			tr, err := NewTextTranslator(&stubClient{}, 1, 0, 1, a, b)
			if err != nil {
				t.Fatal(err)
			}
			tr.SetSourceEchoRequired(local)
			prompt := tr.baseSystemPrompt()
			if pair[0] != "en-US" {
				expected := GetSystemPromptWithoutSourceEcho(a.Name, b.Name)
				if local {
					expected = TextSystemPrompt(a.Name, b.Name)
				}
				if prompt != expected {
					t.Errorf("changed prompt for %v", pair)
				}
				continue
			}
			if strings.Contains(prompt, "do not include the") || !strings.Contains(prompt, "Keep already correct text unchanged") || strings.Contains(prompt, "first copy the exact target") != local {
				t.Fatal(prompt)
			}
			src := []srt.Segment{{ID: 1, Lines: []string{"Hello!"}}}
			r := &translation.ResponseData{Translations: []translation.TranslatedSegment{{ID: 1, Text: "Hello!"}}}
			if local {
				if _, err := tr.mergeResults(src, r); err == nil {
					t.Error("missing echo accepted")
				}
				r.Translations[0].SourceText = "Hello!"
			}
			if _, err := tr.mergeResults(src, r); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestOptionalTranslationInstructions(t *testing.T) {
	for _, local := range []bool{false, true} {
		tr, err := NewTextTranslator(&stubClient{}, 10, 2, 1, language.ByCode("ja"), language.ByCode("ko"))
		if err != nil {
			t.Fatal(err)
		}
		tr.SetSourceEchoRequired(local)
		tr.SetPromptCPL(!local)
		tr.SetNamesMapping(map[string]string{"山田": "야마다"})
		baseline := tr.baseSystemPrompt()
		tr.SetInstructions(" \t\n ")
		if tr.baseSystemPrompt() != baseline {
			t.Fatal("blank instructions changed prompt")
		}
		tr.SetInstructions(" 해요체로.\nKeep 100% of names. ")
		got := tr.baseSystemPrompt()
		block := "\n\n4. Additional translation instructions:\n- Apply the following instructions to the translated text only.\n- Preserve all existing input and output format requirements.\n\n<instructions>\n해요체로.\nKeep 100% of names.\n</instructions>"
		if got != strings.Replace(baseline, "\n\nCRITICAL:", block+"\n\nCRITICAL:", 1) {
			t.Fatal("translation prompt changed outside the tested block", got)
		}
	}
}
