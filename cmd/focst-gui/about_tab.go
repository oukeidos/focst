package main

import (
	"fmt"
	"net/url"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/licenses"
	"github.com/oukeidos/focst/internal/version"
)

const githubURL = "https://github.com/oukeidos/focst"

func buildAboutTab(w fyne.Window) fyne.CanvasObject {
	row := func(label, value string) fyne.CanvasObject {
		text := widget.NewLabel(value)
		text.Selectable = true
		return container.NewBorder(nil, nil, bold(label), text)
	}
	aboutSection := stack(12, container.NewHBox(logo(54), stack(0, heading("FoCST"), widget.NewLabel("Format Constrained Subtitle Translator"))),
		widget.NewSeparator(), row("Version", version.Version), row("Commit", version.Commit), row("Build date", version.BuildDate), row("Copyright", "© 2026 oukeidos"))
	viewLicenseBtn := widget.NewButton("License", func() {
		text := licenses.LicenseText()
		if strings.TrimSpace(text) == "" {
			dialog.ShowError(fmt.Errorf("embedded LICENSE is empty; run scripts/collect_third_party_licenses.py"), w)
			return
		}
		showTextDialog(w, "LICENSE", text)
	})

	viewNoticesBtn := widget.NewButton("Third-party notices", func() {
		text := licenses.NoticesText()
		if strings.TrimSpace(text) == "" {
			dialog.ShowError(fmt.Errorf("embedded THIRD_PARTY_NOTICES is empty; run scripts/collect_third_party_licenses.py"), w)
			return
		}
		showTextDialog(w, "Third-Party Notices", text)
	})

	fullLicensesBtn := widget.NewButton("Full license bundle", func() {
		text := licenses.FullText()
		if strings.TrimSpace(text) == "" {
			dialog.ShowError(fmt.Errorf("embedded THIRD_PARTY_LICENSES_FULL is empty; run scripts/collect_third_party_licenses.py"), w)
			return
		}
		showTextDialog(w, "Full Third-Party Licenses", text)
	})

	viewDisclaimerBtn := widget.NewButton("Disclaimer", func() {
		text := licenses.DisclaimerText()
		if strings.TrimSpace(text) == "" {
			dialog.ShowError(fmt.Errorf("embedded DISCLAIMER is empty; run scripts/collect_third_party_licenses.py"), w)
			return
		}
		showTextDialog(w, "Disclaimer", text)
	})

	links := stack(8, buildLinksRow(), columns(viewLicenseBtn, viewNoticesBtn), columns(fullLicensesBtn, viewDisclaimerBtn))
	body := stack(16, aboutSection, widget.NewAccordion(widget.NewAccordionItem("Project & licenses", links)))
	return page("About", nil, container.NewVScroll(body), nil)
}

func buildLinksRow() fyne.CanvasObject {
	githubLink := newHyperlink("GitHub", githubURL)
	return container.NewHBox(githubLink)
}

func newHyperlink(label, raw string) *widget.Hyperlink {
	u, _ := url.Parse(raw)
	return widget.NewHyperlink(label, u)
}

func showTextDialog(w fyne.Window, title, text string) {
	entry := widget.NewMultiLineEntry()
	entry.SetText(text)
	entry.Wrapping = fyne.TextWrapWord
	lock := false
	entry.OnChanged = func(s string) {
		if lock || s == text {
			return
		}
		lock = true
		entry.SetText(text)
		lock = false
	}
	scroll := container.NewScroll(entry)
	scroll.SetMinSize(fyne.NewSize(720, 520))
	d := dialog.NewCustom(title, "Close", scroll, w)
	d.Resize(fyne.NewSize(760, 560))
	d.Show()
}
