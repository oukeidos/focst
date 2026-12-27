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

// Fyne uses the same process-wide system font index for fallback. Keep only
// the resulting strings so scrolling never loads fonts or rescans Unicode.
var writingSystemSamples = sync.OnceValue(func() map[string]string {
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
	return samples
})
