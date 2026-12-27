package main

import (
	"fmt"
	"image/color"
	"path/filepath"
	"strings"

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
	window                                                       fyne.Window
	namesDirty                                                   bool
	content                                                      *fyne.Container
	pages                                                        map[string]fyne.CanvasObject
	nav                                                          *switcher
	groups                                                       []*autoFields
	localDirty                                                   bool
	updateNames                                                  func()
	updateLayout, updateRequests, refreshKeys, refreshAppearance func()
}

func (p *settingsPanel) selectPage(name string) { p.nav.selectValue(name) }
func (p *settingsPanel) show(name string) {
	p.flush()
	if name == "Appearance" {
		p.refreshAppearance()
	}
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
	p := &settingsPanel{window: w, pages: map[string]fyne.CanvasObject{}, content: container.NewStack()}
	a.panel = p
	w.SetOnClosed(func() {
		if a.serverBusy || a.extracting {
			a.cancelActive("settings closed")
		}
		a.pendingInput = ""
		a.currentSettingsWin = nil
		a.panel = nil
		if !a.closing {
			a.window.RequestFocus()
		}
	})
	p.pages["Translation"] = a.translationTab(p)
	p.pages["Languages"] = a.languageTab(p)
	p.pages["Advanced"] = a.advancedTab(p)
	p.pages["Names"] = a.namesTab(p)
	closeSettings := func() { a.closeSettings(p) }
	w.SetCloseIntercept(closeSettings)
	w.Canvas().SetOnTypedKey(func(k *fyne.KeyEvent) {
		if k.Name == fyne.KeyEscape && w.Canvas().Overlays().Top() == nil {
			closeSettings()
		}
	})
	p.pages["API keys"], p.refreshKeys = a.keyTab(w)
	p.pages["Appearance"] = a.appearanceTab(p)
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
	rail := container.NewBorder(nil, nil, inset(24, 16, 12, 12, nav.box), widget.NewSeparator())
	w.SetContent(container.NewBorder(nil, nil, rail, nil, inset(22, 18, 26, 26, p.content)))
	p.selectPage("Translation")
	w.Resize(fyne.NewSize(900, 696))
	w.CenterOnScreen()
	w.Show()
}

func (a *focstApp) closeSettings(p *settingsPanel) {
	if a.panel != p {
		return
	}
	valid := p.flush()
	closeWindow := func() {
		input := a.pendingInput
		p.window.Close()
		if input == "" || !valid || a.busy() {
			return
		}
		if _, err := a.config.Selection.config(); err != nil {
			return
		}
		route := a.routeLabel()
		if !a.config.Selection.Local {
			route = providerName(a.config.Selection.Cloud.Provider) + " · " + shorten(a.config.Selection.Cloud.Model, 22)
		}
		dialog.ShowConfirm("Start translation", shorten(filepath.Base(input), 30)+"\n"+route, func(ok bool) {
			if ok {
				a.startTranslation(input)
			}
		}, a.window)
	}
	var warnings []string
	if !valid {
		warnings = append(warnings, "Discard invalid settings and keep the last valid values?")
	}
	if p.namesDirty {
		warnings = append(warnings, "Discard unsaved dictionary edits?")
	}
	if p.localDirty {
		warnings = append(warnings, "Discard unsaved local profile edits?")
	}
	if a.extracting || a.serverBusy {
		warnings = append(warnings, "Cancel the operation in progress?")
	}
	if len(warnings) == 0 {
		closeWindow()
		return
	}
	dialog.ShowConfirm("Close settings", strings.Join(warnings, "\n"), func(ok bool) {
		if ok {
			closeWindow()
		}
	}, p.window)
}

func (a *focstApp) languageTab(p *settingsPanel) fyne.CanvasObject {
	c := &a.config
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
	changePair := func(source, target string) {
		if c.SourceLang == source && c.TargetLang == target {
			return
		}
		if p.namesDirty || a.extracting {
			dialog.ShowInformation("Names", "Finish extraction and save or revert dictionary edits before changing languages.", p.window)
			return
		}
		c.SourceLang, c.TargetLang = source, target
		c.NamesMapping = map[string]string{}
		c.LastDict = emptyDictionaryName
		a.saveConfig()
		refresh()
		p.updateNames()
	}
	swap := func() { changePair(c.TargetLang, c.SourceLang) }
	src = newSearchableSelect(p.window, "Source language", choices, func(s string) {
		if ids[s] == c.TargetLang {
			swap()
			return
		}
		changePair(ids[s], c.TargetLang)
	})
	dst = newSearchableSelect(p.window, "Target language", choices, func(s string) {
		if ids[s] == c.SourceLang {
			swap()
			return
		}
		changePair(c.SourceLang, ids[s])
	})
	refresh()
	change := widget.NewButtonWithIcon("Swap languages", pageIcon("Swap"), swap)
	body := stack(14, columns(labeled("Source", src), labeled("Target", dst)), container.NewCenter(change), widget.NewSeparator(), labeled("Target defaults", profile), caption("Line length guidance is optional in Translation. Timing correction follows the reading speed when postprocessing is enabled."))
	return page("Languages", nil, container.NewVScroll(body), nil)
}
