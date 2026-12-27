package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2/theme"
)

type pageIcon string

var outlines = map[pageIcon]string{
	"Translation":  `<rect x="2.5" y="4.5" width="19" height="15" rx="3"/><path d="M6 12h3m3 0h6M6 15.5h7m3 0h2"/>`,
	"Languages":    `<path d="M2 5h12M8 2v3m3.5 0c-.9 4-3.3 7.6-8.5 11m2-8c1.6 3.4 3.2 5 6 6.8M12 21l5-12 5 12m-8.3-4h6.6"/>`,
	"Instructions": `<path d="M12 4H5a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h13a2 2 0 0 0 2-2v-7M10 11l9-9 3 3-9 9-4 1zM17 4l3 3"/>`,
	"Names":        `<rect x="5" y="2.5" width="16" height="19" rx="2.5"/><path d="M3 7h4m-4 5h4m-4 5h4m3 0c0-4.7 7-4.7 7 0"/><circle cx="13.5" cy="9.1" r="2.25"/>`,
	"Advanced":     `<path d="M3 5h3m4 0h11M3 12h11m4 0h3M3 19h5m4 0h9"/><circle cx="8" cy="5" r="2"/><circle cx="16" cy="12" r="2"/><circle cx="10" cy="19" r="2"/>`,
	"API keys":     `<path d="M10 11a6 6 0 1 1 4 4l-2 2H9v3H6v2H2v-3z"/><circle cx="17" cy="7" r="1"/>`,
	"Appearance":   `<circle cx="12" cy="12" r="6.3"/><path fill="currentColor" stroke="none" d="M12 5.7a6.3 6.3 0 0 1 0 12.6Z"/><path d="M12 1v1.5M12 21.5V23M1 12h1.5M21.5 12H23M4.2 4.2l1 1m13.6 13.6 1 1M4.2 19.8l1-1M18.8 5.2l1-1"/>`,
	"About":        `<circle cx="12" cy="12" r="9.4"/><path d="M11 11h1v5h1m-1-9v.5"/>`,
	"Swap":         `<path d="M3 7h18l-4-4m4 14H3l4 4"/>`,
}

func (i pageIcon) ink() string {
	r, g, b, _ := theme.Color(theme.ColorNameForeground).RGBA()
	return fmt.Sprintf("%02x%02x%02x", r>>8, g>>8, b>>8)
}
func (i pageIcon) Name() string { return "focst-" + string(i) + "-" + i.ink() + ".svg" }
func (i pageIcon) Content() []byte {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.7">` + outlines[i] + `</svg>`
	return []byte(strings.ReplaceAll(svg, "currentColor", "#"+i.ink()))
}
