package main

import (
	"cmp"
	"slices"
	"strings"
	"sync"
	"unicode"

	locale "golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"golang.org/x/text/unicode/norm"

	"github.com/oukeidos/focst/internal/language"
)

// CLDR supplies display text only. In particular, its locale aliases for
// Tagalog and Norwegian must never determine the selected FoCST code.
func nativeLanguageName(code string) string {
	switch code {
	case "tl":
		return "Tagalog"
	case "no":
		return "norsk"
	case "arz":
		return "العربية المصرية"
	case "ceb":
		return "Sinugbuanong Binisaya"
	case "co":
		return "corsu"
	case "dv":
		return "ދިވެހި"
	case "ht":
		return "kreyòl ayisyen"
	case "hmn":
		return "Hmoob"
	case "jv":
		return "basa Jawa"
	case "kri":
		return "Krio"
	case "ku":
		return "Kurdî"
	case "la":
		return "lingua Latina"
	case "mi":
		return "te reo Māori"
	case "mni-Mtei":
		return "ꯃꯩꯇꯩ ꯂꯣꯟ"
	case "ny":
		return "Chichewa"
	case "sm":
		return "gagana Samoa"
	case "st":
		return "Sesotho"
	case "su":
		return "basa Sunda"
	case "xh":
		return "isiXhosa"
	case "id":
		return "Bahasa Indonesia"
	case "ms":
		return "Bahasa Melayu"
	case "pt-BR":
		return "português do Brasil"
	case "fr-FR":
		return "français de France"
	}
	return display.Self.Name(locale.Raw.Make(code))
}

// Fold Latin accents for search without losing marks from other scripts.
func searchKey(text string) string {
	latin := false
	s := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			if latin {
				return -1
			}
		} else {
			latin = unicode.Is(unicode.Latin, r)
		}
		if r == '_' {
			return '-'
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(strings.TrimSpace(text)))
	return norm.NFC.String(s)
}

type languageOption struct {
	language.Language
	native string
	keys   []string
}

var languageOptions = sync.OnceValue(func() []languageOption {
	var options []languageOption
	for _, l := range language.GetSupportedLanguages() {
		native := nativeLanguageName(l.Code)
		keys := []string{l.Code, l.Name, native}
		keys = append(keys, l.Aliases()...)
		for i, key := range keys {
			keys[i] = searchKey(key)
		}
		options = append(options, languageOption{l, native, keys})
	}
	return options
})

func (l languageOption) groupName() string { return cmp.Or(l.Group, l.Name) }

type languageRow struct {
	languageOption
	count int // >1 opens the group instead of selecting a language
	rank  int
}

// Browsing collapses families. Typing always searches the entire registry,
// including every variant, without requiring a group to be opened first.
func languageRows(query, group string) []languageRow {
	q := searchKey(query)
	var rows []languageRow
	seen := map[string]int{}
	for _, l := range languageOptions() {
		if q == "" {
			if group != "" && group != l.groupName() {
				continue
			}
			if group == "" {
				if i, ok := seen[l.groupName()]; ok {
					rows[i].count++
					continue
				}
				seen[l.groupName()] = len(rows)
			}
			rows = append(rows, languageRow{languageOption: l, count: 1})
			continue
		}
		rank := 3
		for _, key := range l.keys {
			switch {
			case key == q:
				rank = 0
			case strings.HasPrefix(key, q):
				rank = min(rank, 1)
			case strings.Contains(key, q):
				rank = min(rank, 2)
			}
		}
		if rank < 3 {
			rows = append(rows, languageRow{l, 1, rank})
		}
	}
	slices.SortStableFunc(rows, func(a, b languageRow) int { return cmp.Compare(a.rank, b.rank) })
	return rows
}
