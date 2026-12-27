package main

import (
	"fmt"
	"image/color"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/language"
)

func stack(gap float32, items ...fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedVBoxLayout(gap), items...)
}

func columns(left, right fyne.CanvasObject) *fyne.Container {
	return container.NewGridWithColumns(2, inset(0, 0, 0, 6, left), inset(0, 0, 6, 0, right))
}

func inset(top, bottom, left, right float32, o fyne.CanvasObject) *fyne.Container {
	return container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), o)
}

func bold(s string) *widget.Label {
	return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

func heading(s string) *widget.RichText {
	return widget.NewRichText(&widget.TextSegment{Text: s, Style: widget.RichTextStyle{SizeName: theme.SizeNameHeadingText, TextStyle: fyne.TextStyle{Bold: true}}})
}

func caption(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.Wrapping = fyne.TextWrapWord
	return l
}

func labeled(s string, o fyne.CanvasObject) *fyne.Container { return stack(0, bold(s), o) }
func logo(size float32) *fyne.Container {
	im := canvas.NewImageFromResource(appIcon())
	im.FillMode = canvas.ImageFillContain
	return container.NewGridWrap(fyne.NewSize(size, size), im)
}

func page(title string, control, content, footer fyne.CanvasObject) fyne.CanvasObject {
	top := inset(0, 14, 0, 0, container.NewBorder(nil, nil, heading(title), control))
	if footer != nil {
		footer = inset(12, 0, 0, 0, stack(10, widget.NewSeparator(), footer))
	}
	return container.NewBorder(top, footer, nil, nil, content)
}

// Give the selected page a tinted background while retaining theme changes.
type activeStyle struct{ fyne.Theme }

func (s activeStyle) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	base := fyne.CurrentApp().Settings().Theme()
	if n == theme.ColorNamePrimary {
		r, _, _, _ := base.Color(theme.ColorNameBackground, v).RGBA()
		if r < 32768 {
			return color.NRGBA{62, 44, 35, 255}
		}
		return color.NRGBA{255, 234, 220, 255}
	}
	if n == theme.ColorNameForegroundOnPrimary {
		n = theme.ColorNamePrimary
	}
	return base.Color(n, v)
}

type switcher struct {
	box     *fyne.Container
	buttons map[string]*widget.Button
	value   string
	changed func(string)
}

func (s *switcher) selectValue(value string) {
	if s.value == value {
		return
	}
	s.value = value
	for id, b := range s.buttons {
		b.Importance = widget.LowImportance
		if id == value {
			b.Importance = widget.HighImportance
		}
		b.Refresh()
	}
	if s.changed != nil {
		s.changed(value)
	}
}

func segments(values []string, initial string, onChange func(string)) *switcher {
	s := &switcher{buttons: map[string]*widget.Button{}, box: container.NewHBox()}
	for _, v := range values {
		b := widget.NewButton(v, func() { s.selectValue(v) })
		s.buttons[v] = b
		s.box.Add(container.NewThemeOverride(b, activeStyle{theme.DefaultTheme()}))
	}
	s.selectValue(initial)
	s.changed = onChange
	return s
}

type settingsPanel struct {
	window                                    fyne.Window
	namesDirty                                bool
	content                                   *fyne.Container
	pages                                     map[string]fyne.CanvasObject
	nav                                       *switcher
	draft                                     AppConfig
	cloudProvider                             func() string
	applyTranslation                          func() error
	applyAdvanced                             func() error
	updateLayout, updateRequests, refreshKeys func()
}

func (p *settingsPanel) selectPage(name string) { p.nav.selectValue(name) }
func (p *settingsPanel) show(name string) {
	if name == "API keys" {
		p.refreshKeys()
	}
	if name == "Advanced" {
		p.updateRequests()
	}
	if name == "Translation" {
		p.updateLayout()
	}
	p.content.RemoveAll()
	p.content.Add(p.pages[name])
	p.content.Refresh()
}

func (a *focstApp) showSettingsWindow() {
	if a.currentSettingsWin != nil {
		a.currentSettingsWin.RequestFocus()
		return
	}
	w := fyne.CurrentApp().NewWindow("Settings")
	w.SetIcon(appIcon())
	a.currentSettingsWin = w
	p := &settingsPanel{window: w, draft: a.config, pages: map[string]fyne.CanvasObject{}, content: container.NewStack()}
	a.panel = p
	w.SetOnClosed(func() {
		if a.serverBusy || a.extracting {
			a.cancelActive("settings closed")
		}
		a.pendingInput = ""
		a.currentSettingsWin = nil
		a.panel = nil
	})
	p.pages["Translation"] = a.translationTab(p)
	p.pages["Languages"] = a.languageTab(p)
	p.pages["Advanced"] = a.advancedTab(p)
	p.pages["Names"] = a.namesTab(p)
	w.SetCloseIntercept(p.cancel)
	p.pages["API keys"], p.refreshKeys = a.keyTab(w)
	p.pages["Appearance"] = a.appearanceTab(w)
	p.pages["About"] = buildAboutTab(w)
	nav := &switcher{buttons: map[string]*widget.Button{}, box: container.NewVBox(), changed: p.show}
	p.nav = nav
	nav.box.Add(inset(0, 20, 8, 0, container.NewHBox(logo(30), bold("FoCST"))))
	for _, name := range []string{"Translation", "Languages", "Names", "Advanced", "API keys", "Appearance", "About"} {
		if name == "API keys" {
			nav.box.Add(inset(10, 10, 8, 8, widget.NewSeparator()))
		}
		b := widget.NewButtonWithIcon(name, pageIcon(name), func() { p.selectPage(name) })
		b.Alignment = widget.ButtonAlignLeading
		nav.buttons[name] = b
		nav.box.Add(container.NewThemeOverride(b, activeStyle{theme.DefaultTheme()}))
	}
	nav.box.Add(layout.NewSpacer())
	back := widget.NewButtonWithIcon("Main window", theme.NavigateBackIcon(), a.window.RequestFocus)
	back.Importance = widget.LowImportance
	nav.box.Add(back)
	rail := container.NewBorder(nil, nil, inset(24, 16, 12, 12, nav.box), widget.NewSeparator())
	w.SetContent(container.NewBorder(nil, nil, rail, nil, inset(22, 18, 26, 26, p.content)))
	p.selectPage("Translation")
	w.Resize(fyne.NewSize(900, 696))
	w.CenterOnScreen()
	w.Show()
}

func (p *settingsPanel) cancel() {
	if !p.namesDirty {
		p.window.Close()
		return
	}
	dialog.ShowConfirm("Discard edits", "Close settings and discard unsaved dictionary edits?", func(ok bool) {
		if ok {
			p.window.Close()
		}
	}, p.window)
}

func (a *focstApp) actions(p *settingsPanel, extra fyne.CanvasObject) fyne.CanvasObject {
	w := p.window
	save := widget.NewButton("Apply", func() {
		if a.serverBusy || a.extracting {
			dialog.ShowInformation("Please wait", "Finish the current server or name operation first.", w)
			return
		}
		if p.namesDirty {
			p.selectPage("Names")
			dialog.ShowInformation("Unsaved names", "Save your edits or use them for this session before applying settings.", w)
			return
		}
		if err := p.applyAdvanced(); err != nil {
			p.selectPage("Advanced")
			dialog.ShowError(err, w)
			return
		}
		if err := p.applyTranslation(); err != nil {
			p.selectPage("Translation")
			dialog.ShowError(err, w)
			return
		}
		c := p.draft
		c.NamesMapping, c.LastDict = a.config.NamesMapping, a.config.LastDict
		c.NamesProvider, c.NamesModel, c.ExtractionMaxTokens = a.config.NamesProvider, a.config.NamesModel, a.config.ExtractionMaxTokens
		if c.SourceLang != a.config.SourceLang || c.TargetLang != a.config.TargetLang {
			c.NamesMapping = map[string]string{}
			c.LastDict = emptyDictionaryName
		}
		a.config = c
		a.saveConfig()
		input := a.pendingInput
		w.Close()
		if input != "" {
			route := a.routeLabel()
			if !c.Selection.Local {
				route = providerName(c.Selection.Cloud.Provider) + " · " + shorten(c.Selection.Cloud.Model, 22)
			}
			dialog.ShowConfirm("Start translation", shorten(filepath.Base(input), 30)+"\n"+route, func(ok bool) {
				if ok {
					a.startTranslation(input)
				}
			}, a.window)
		}
	})
	save.Importance = widget.HighImportance
	return container.NewBorder(nil, nil, extra, container.NewHBox(smallButton("Cancel", p.cancel), save))
}

func (a *focstApp) languageTab(p *settingsPanel) fyne.CanvasObject {
	c := &p.draft
	var choices []string
	ids := map[string]string{}
	for _, l := range language.GetSupportedLanguages() {
		if l.ID != "zh" {
			choices = append(choices, l.Name)
			ids[l.Name] = l.Code
		}
	}
	var src, dst *widget.Button
	profile := widget.NewLabel("")
	refresh := func() {
		s := language.Languages[c.SourceLang]
		t := language.Languages[c.TargetLang]
		src.SetText(s.Name)
		dst.SetText(t.Name)
		profile.SetText(fmt.Sprintf("%s   ·   %d characters per line   ·   %d characters per second", t.Name, t.DefaultCPL, t.DefaultCPS))
		p.updateLayout()
	}
	swap := func() { c.SourceLang, c.TargetLang = c.TargetLang, c.SourceLang; refresh() }
	src = newSearchableSelect(p.window, "Source language", choices, func(s string) {
		if ids[s] == c.TargetLang {
			swap()
			return
		}
		c.SourceLang = ids[s]
		refresh()
	})
	dst = newSearchableSelect(p.window, "Target language", choices, func(s string) {
		if ids[s] == c.SourceLang {
			swap()
			return
		}
		c.TargetLang = ids[s]
		refresh()
	})
	refresh()
	change := widget.NewButtonWithIcon("Swap languages", pageIcon("Swap"), swap)
	body := stack(14, columns(labeled("Source", src), labeled("Target", dst)), container.NewCenter(change), widget.NewSeparator(), labeled("Target defaults", profile), caption("Line length guidance is optional in Translation. Timing correction follows the reading speed when postprocessing is enabled."))
	return page("Languages", nil, container.NewVScroll(body), a.actions(p, nil))
}
