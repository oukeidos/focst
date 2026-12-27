// Package language owns the registered subtitle languages. It never infers a
// region, script or macrolanguage from an unregistered input.
package language

import (
	"fmt"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Basis describes the reference available for a profile, not model quality.
type Basis string

const (
	Direct   Basis = "direct"
	Related  Basis = "related"
	Borrowed Basis = "borrowed"
	Fallback Basis = "fallback"
)

type Language struct {
	Code       string
	Name       string
	Group      string // empty for standalone entries
	DefaultCPL int
	DefaultCPS int
	Basis      Basis
	planned    bool
}

// PromptName keeps the model wording independent of future UI labels.
func (l Language) PromptName() string { return l.Name }

var aliases = map[string]string{"iw": "he", "zh": "zh-Hans"}

var byCode = func() map[string]Language {
	m := make(map[string]Language, len(catalog))
	for _, l := range catalog {
		m[strings.ToLower(l.Code)] = l
	}
	return m
}()

func codeKey(input string) string {
	s := strings.TrimSpace(input)
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return ""
		}
	}
	key := strings.ToLower(strings.ReplaceAll(s, "_", "-"))
	if canonical, ok := aliases[key]; ok {
		return strings.ToLower(canonical)
	}
	return key
}

// GetLanguage accepts only registered codes and aliases, including for files.
func GetLanguage(code string) (Language, bool) {
	l, ok := byCode[codeKey(code)]
	if !ok || l.planned {
		return Language{}, false
	}
	return l, true
}

// ByCode is for already validated IDs and display. Unknown values have no profile.
func ByCode(code string) Language { l, _ := GetLanguage(code); return l }

func SameCode(a, b string) bool {
	x, ok := GetLanguage(a)
	return ok && x.Code == ByCode(b).Code
}

func CanonicalCode(code string) string {
	if l, ok := GetLanguage(code); ok {
		return l.Code
	}
	return code // retain unknown saved preferences for reselection
}

func (l Language) Aliases() []string {
	var out []string
	for a, id := range aliases {
		if id == l.Code {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

func GetSupportedLanguages() []Language {
	entries := make([]Language, 0, len(catalog))
	for _, l := range catalog {
		if !l.planned {
			entries = append(entries, l)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries
}

// ResolveInput also accepts a complete English selection name for CLI flags.
func ResolveInput(input string) (Language, error) {
	key := codeKey(input)
	l, ok := byCode[key]
	if !ok {
		name := norm.NFC.String(strings.TrimSpace(input))
		for _, entry := range catalog {
			if strings.EqualFold(entry.Name, name) {
				if ok {
					return Language{}, fmt.Errorf("ambiguous language %q, specify a code", input)
				}
				l, ok = entry, true
			}
		}
	}
	if ok && l.planned {
		return Language{}, fmt.Errorf("%s (%s) is planned but not available yet", l.Name, l.Code)
	}
	if !ok {
		hint := "see focst list"
		switch key {
		case "zh-tw":
			hint = "zh-Hant-TW is planned, choose zh-Hant for general Traditional Chinese"
		case "zh-hk":
			hint = "zh-Hant-HK is planned, choose zh-Hant for Traditional Chinese or yue-Hant for Cantonese"
		case "ar-eg":
			hint = "choose ar for Arabic or arz for Egyptian Arabic"
		}
		return Language{}, fmt.Errorf("unsupported language %q, %s", input, hint)
	}
	return l, nil
}
