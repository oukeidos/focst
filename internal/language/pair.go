package language

import (
	"fmt"
	"slices"
	"strings"
)

type Operation string

const (
	Translate    Operation = "translation"
	Region       Operation = "regional adaptation"
	Script       Operation = "script conversion"
	ScriptRegion Operation = "script and region conversion"
	Variety      Operation = "language variety adaptation"
)

type family struct {
	kind     Operation
	generic  string
	variants []string
}

var families = []family{
	{Region, "en", []string{"en-US", "en-GB", "en-AU", "en-CA"}},
	{Region, "fr", []string{"fr-FR", "fr-CA"}},
	{Region, "pt", []string{"pt-PT", "pt-BR"}},
	{Region, "es", []string{"es-ES", "es-419", "es-MX"}},
	{Region, "zh-Hant", []string{"zh-Hant-TW", "zh-Hant-HK"}},
	{Script, "sr", []string{"sr-Latn", "sr-Cyrl"}},
	{Script, "pa", []string{"pa-Guru", "pa-Arab"}},
	{Script, "az", []string{"az-Latn", "az-Cyrl", "az-Arab"}},
	{Script, "uz", []string{"uz-Latn", "uz-Cyrl", "uz-Arab"}},
	{Script, "mn", []string{"mn-Cyrl", "mn-Mong"}},
	{Variety, "ar", []string{"ar-001", "arz"}},
	{Variety, "ku", []string{"kmr", "ckb"}},
	{Variety, "no", []string{"nb", "nn"}},
}

// OperationTo uses explicit relationships between canonical IDs, never UI groups.
func (src Language) OperationTo(dst Language) (Operation, error) {
	a, b := src.Code, dst.Code
	if a == "" || b == "" {
		return "", fmt.Errorf("missing language code")
	}
	if a == b {
		return "", fmt.Errorf("source and target languages must be different (%s)", a)
	}
	for _, f := range families {
		if a != f.generic && !slices.Contains(f.variants, a) {
			continue
		}
		if b == f.generic {
			var alternatives []string
			for _, id := range f.variants {
				if id != a {
					alternatives = append(alternatives, id)
				}
			}
			return "", fmt.Errorf("ambiguous target %s for %s, choose a specific target such as %s", b, a, strings.Join(alternatives, ", "))
		}
		if slices.Contains(f.variants, b) {
			return f.kind, nil
		}
	}
	switch a {
	case "zh-Hans":
		switch b {
		case "zh-Hant":
			return Script, nil
		case "zh-Hant-TW", "zh-Hant-HK":
			return ScriptRegion, nil
		}
	case "zh-Hant", "zh-Hant-TW", "zh-Hant-HK":
		if b == "zh-Hans" {
			return Script, nil
		}
	case "yue-Hans", "yue-Hant":
		if b == "yue-Hans" || b == "yue-Hant" {
			return Script, nil
		}
	}
	return Translate, nil
}

// Adaptation excludes the original Simplified/Traditional workflow so its
// prompts and postprocessing stay identical, including when resuming a job.
func (src Language) Adaptation(dst Language) Operation {
	if src.Code == "zh-Hans" && dst.Code == "zh-Hant" || src.Code == "zh-Hant" && dst.Code == "zh-Hans" {
		return ""
	}
	op, err := src.OperationTo(dst)
	if err != nil || op == Translate {
		return ""
	}
	return op
}

func Pair(source, target string) (Language, Language, error) {
	src, ok := GetLanguage(source)
	if !ok {
		return Language{}, Language{}, fmt.Errorf("unsupported source language: %s", source)
	}
	dst, ok := GetLanguage(target)
	if !ok {
		return Language{}, Language{}, fmt.Errorf("unsupported target language: %s", target)
	}
	_, err := src.OperationTo(dst)
	return src, dst, err
}
