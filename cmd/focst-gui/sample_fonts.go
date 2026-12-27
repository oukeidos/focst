package main

import (
	"bytes"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/language"

	"github.com/oukeidos/focst/internal/residue"
)

type supportedLabels struct {
	scripts, nativeNames map[string]string
}

// Both pickers use Fyne's system fallback index. Cache the strings, not the
// font faces, and keep search independent of the available glyphs.
var pickerLabels = sync.OnceValue(func() supportedLabels {
	system, err := fontscan.SystemFonts(nil, "")
	if err != nil {
		fyne.LogError("Cannot check system fonts for writing system examples", err)
	}
	byScript := make(map[language.Script][]fontscan.RuneSet)
	for _, face := range system {
		for _, script := range face.Scripts {
			byScript[script] = append(byScript[script], face.Runes)
		}
	}

	// A regular Fyne label also has access to theme and bundled fonts.
	var faces []*font.Face
	resources := []fyne.Resource{theme.TextFont(), theme.DefaultEmojiFont()}
	if resources[0] != theme.DefaultTextFont() {
		resources = append(resources, theme.DefaultTextFont())
	}
	for _, resource := range resources {
		if resource == nil {
			continue
		}
		if face, err := font.ParseTTF(bytes.NewReader(resource.Content())); err == nil {
			faces = append(faces, face)
		}
	}
	hasGlyph := func(r rune) bool {
		for _, face := range faces {
			if id, ok := face.NominalGlyph(r); ok && id != 0 {
				return true
			}
		}
		for _, coverage := range byScript[language.LookupScript(r)] {
			if coverage.Contains(r) {
				return true
			}
		}
		return false
	}
	samples := make(map[string]string)
	for _, name := range residue.SupportedScripts() {
		samples[name] = scriptSample(name, hasGlyph)
	}
	native := make(map[string]string)
	for _, l := range languageOptions() {
		native[l.Code] = visibleNativeName(l, hasGlyph)
	}
	return supportedLabels{samples, native}
})
