package language

import (
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestRegistry(t *testing.T) {
	if len(byCode) != 147 || len(catalog) != 147 || len(GetSupportedLanguages()) != 126 {
		t.Fatal("unexpected registry sizes")
	}
	for _, l := range catalog {
		if l.DefaultCPL <= 0 || l.DefaultCPS <= 0 || l.Basis == "" || l.PromptName() == "" {
			t.Errorf("incomplete profile %+v", l)
		}
		for _, input := range []string{l.Code, " " + strings.ToUpper(strings.ReplaceAll(l.Code, "-", "_")) + " ", norm.NFD.String(strings.ToLower(l.Name))} {
			got, err := ResolveInput(input)
			if l.planned {
				if err == nil || !strings.Contains(err.Error(), "planned") {
					t.Errorf("expected planned: %s: %v", input, err)
				}
			} else if err != nil || got != l {
				t.Errorf("%q: %v %v", input, got, err)
			}
		}
	}
	for k, v := range map[string]string{" IW ": "he", "zh": "zh-Hans", "pt_BR": "pt-BR", "Ar_001": "ar-001", "ES_419": "es-419", "tl": "tl", "fil": "fil"} {
		if !SameCode(k, v) {
			t.Errorf("%s != %s", k, v)
		}
	}
	for _, bad := range []string{"", "en--GB", "pt/BR", "ar-EG", "en GB", "zh-HK", "cmn-Hant", "de-DE", "zh-TW", "pt-XX", "en-US-x", "Ko"} {
		if _, err := ResolveInput(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, ok := GetLanguage("English"); ok {
		t.Fatal("files must use codes")
	}
	if ByCode("zh").DefaultCPS != 11 || ByCode("zh-Hant").DefaultCPS != 11 || ByCode("te").DefaultCPS != 17 {
		t.Fatal("legacy timing changed")
	}
}

func TestAllDirections(t *testing.T) {
	for _, tc := range []struct {
		rows                         []Language
		translation, adapt, reselect int
	}{
		{GetSupportedLanguages(), 15698, 39, 13}, {catalog, 21344, 87, 31},
	} {
		var translation, adapt, reselect int
		for _, a := range tc.rows {
			for _, b := range tc.rows {
				op, err := a.OperationTo(b)
				switch {
				case a.Code == b.Code:
					if err == nil {
						t.Errorf("accepted identical %s", a.Code)
					}
				case err != nil:
					reselect++
				case op == Translate:
					translation++
					x, _, _ := strings.Cut(a.Code, "-")
					y, _, _ := strings.Cut(b.Code, "-")
					if x == y {
						t.Errorf("undeclared relationship %s -> %s", a.Code, b.Code)
					}
				default:
					adapt++
				}
			}
		}
		if translation != tc.translation || adapt != tc.adapt || reselect != tc.reselect {
			t.Errorf("%d languages: %d/%d/%d", len(tc.rows), translation, adapt, reselect)
		}
	}
	for _, tc := range []struct {
		src, dst string
		want     Operation
	}{
		{"en", "en-GB", Region}, {"pt-BR", "pt-PT", Region}, {"sr-Latn", "sr-Cyrl", Script}, {"zh-Hans", "zh-Hant-TW", ScriptRegion},
		{"zh-Hant-HK", "zh-Hans", Script}, {"zh-Hant-HK", "yue-Hant", Translate}, {"ar", "arz", Variety}, {"nb", "nn", Variety}, {"tl", "fil", Translate},
	} {
		op, err := byCode[codeKey(tc.src)].OperationTo(byCode[codeKey(tc.dst)])
		if op != tc.want || err != nil {
			t.Errorf("%+v: %v %v", tc, op, err)
		}
	}
	for _, tc := range [][2]string{{"iw", "he"}, {"zh", "zh_Hans"}, {"pt-BR", "pt"}, {"ar-001", "ar"}, {"en-GB", "en"}} {
		if _, _, err := Pair(tc[0], tc[1]); err == nil {
			t.Errorf("accepted %v", tc)
		}
	}
}
