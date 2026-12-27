package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/pipeline"
)

func (a *focstApp) namesTab(p *settingsPanel) fyne.CanvasObject {
	var tabs *switcher
	dictionary, review := a.dictionaryEditor(p)
	extract := a.extractionEditor(p, func(m map[string]string) {
		review(m)
		tabs.selectValue("Dictionary")
	})
	body := container.NewStack(dictionary, extract)
	initial := "Extract"
	if len(a.config.NamesMapping) > 0 {
		initial = "Dictionary"
	}
	show := func(v string) {
		if v == "Extract" {
			dictionary.Hide()
			extract.Show()
		} else {
			extract.Hide()
			dictionary.Show()
		}
	}
	tabs = segments([]string{"Dictionary", "Extract"}, initial, show)
	show(initial)
	return page("Names", tabs.box, body, nil)
}

func (a *focstApp) extractionEditor(p *settingsPanel, review func(map[string]string)) fyne.CanvasObject {
	w := p.window
	c := &a.config
	provider := options([]string{"OpenRouter", "OpenAI"}, providerName(c.NamesProvider))
	model := field(c.NamesModel)
	limit := field(strconv.Itoa(c.ExtractionMaxTokens))
	title, year := field(""), field("")
	kind := options([]string{"movie", "drama", "animation"}, "movie")
	help := caption("")
	routerModel := c.NamesModel
	refreshHelp := func() {
		help.SetText(fmt.Sprintf("%s → %s · Web search via %s may incur charges. Only title details and the language pair are sent.", language.ByCode(c.SourceLang).Name, language.ByCode(c.TargetLang).Name, provider.Selected))
	}
	refreshDictionary := p.updateNames
	p.updateNames = func() { refreshDictionary(); refreshHelp() }
	showProvider := func(name string) {
		if name == "OpenAI" {
			model.SetText(metadata.DefaultOpenAINamesModel)
			model.Disable()
		} else {
			model.Enable()
			model.SetText(routerModel)
		}
		refreshHelp()
	}
	showProvider(provider.Selected)
	save := func() (extractionRequest, error) {
		r := extractionRequest{source: c.SourceLang, target: c.TargetLang, workType: kind.Selected, title: strings.TrimSpace(title.Text), year: strings.TrimSpace(year.Text), provider: pipeline.ProviderOpenAI, model: strings.TrimSpace(model.Text)}
		if provider.Selected == "OpenRouter" {
			r.provider = pipeline.ProviderOpenRouter
		}
		if r.model == "" {
			return r, fmt.Errorf("enter a model ID")
		}
		n, err := number("Max output tokens", limit.Text, 1, maxExtractionTokens, false)
		if err != nil {
			return r, err
		}
		r.limit = n
		c.NamesProvider, c.ExtractionMaxTokens = r.provider, n
		if r.provider == pipeline.ProviderOpenRouter {
			c.NamesModel = r.model
		}
		a.saveConfig()
		return r, nil
	}
	status := caption("")
	group := p.auto(func() error { _, err := save(); return err }, model, limit)
	group.scope = "names"
	provider.OnChanged = func(name string) {
		if name == "OpenAI" && strings.TrimSpace(model.Text) != "" {
			routerModel = model.Text
		}
		showProvider(name)
		group.changed()
	}
	run := widget.NewButtonWithIcon("Extract names", theme.SearchIcon(), nil)
	run.Importance = widget.HighImportance
	running := false
	run.OnTapped = func() {
		if running {
			a.cancelActive("cancel extraction")
			return
		}
		if strings.TrimSpace(title.Text) == "" {
			dialog.ShowError(fmt.Errorf("enter a title"), w)
			return
		}
		if p.languageIncomplete {
			p.selectPage("Languages")
			return
		}
		if _, _, err := language.Pair(c.SourceLang, c.TargetLang); err != nil {
			dialog.ShowError(err, p.window)
			return
		}
		r, err := save()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		running = true
		run.SetText("Cancel")
		status.SetText("Searching via " + provider.Selected + "…")

		a.startNameExtraction(r, w, func(mapping map[string]string, err error) {
			running = false

			run.SetText("Extract names")
			status.SetText("")
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				if isModelNotFound(err) {
					err = fmt.Errorf("check access to %s on %s: %w", r.model, providerName(r.provider), err)
				}
				dialog.ShowError(err, w)
				return
			}
			if len(mapping) == 0 {
				status.SetText("No names found")
				return
			}
			review(mapping)
		})
	}
	form := stack(10, columns(labeled("Provider", provider), labeled("Model ID", model)),
		columns(labeled("Max output tokens", limit), labeled("Reasoning", widget.NewLabel("Medium"))),
		widget.NewSeparator(), bold("Title details"), labeled("Title", title), columns(labeled("Type", kind), labeled("Year", year)), help, group.message)
	footer := container.NewBorder(nil, nil, nil, run, status)
	return container.NewBorder(nil, stack(10, widget.NewSeparator(), footer), nil, nil, container.NewVScroll(form))
}

type nameRow struct{ source, target *settingEntry }

func readNames(rows []*nameRow) (map[string]string, error) {
	m := make(map[string]string, len(rows))
	for i, row := range rows {
		s, t := strings.TrimSpace(row.source.Text), strings.TrimSpace(row.target.Text)
		if s == "" || t == "" {
			return nil, fmt.Errorf("complete both names in row %d", i+1)
		}
		if _, ok := m[s]; ok {
			return nil, fmt.Errorf("duplicate source name in row %d", i+1)
		}
		m[s] = t
	}
	return m, nil
}

func (a *focstApp) dictionaryEditor(p *settingsPanel) (fyne.CanvasObject, func(map[string]string)) {
	w := p.window
	c := &a.config
	rows := container.NewVBox()
	scroll := container.NewVScroll(rows)
	status := caption("")
	var entries []*nameRow

	edited := func(string) { p.namesDirty = true; status.SetText("Unsaved changes") }
	add := func(source, target string) {
		r := &nameRow{field(source), field(target)}
		entries = append(entries, r)
		r.source.OnChanged, r.target.OnChanged = edited, edited
		var row fyne.CanvasObject
		remove := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			entries = slices.DeleteFunc(entries, func(e *nameRow) bool { return e == r })
			rows.Remove(row)
			edited("")
		})
		row = container.NewBorder(nil, nil, nil, remove, columns(r.source, r.target))
		rows.Add(row)
	}
	rebuild := func(mapping map[string]string) {
		rows.RemoveAll()
		entries = nil
		for _, m := range toCharacterMappings(mapping) {
			add(m.Source, m.Target)
		}
		scroll.ScrollToTop()
		p.namesDirty = false
		status.SetText(fmt.Sprintf("%d entries", len(entries)))
	}
	rebuild(c.NamesMapping)
	chosen := c.LastDict
	if chosen == "" {
		chosen = emptyDictionaryName
	}
	picker := options(nil, "")
	showAll := check("Show all dictionaries", nil)
	del := widget.NewButtonWithIcon("", theme.DeleteIcon(), nil)
	overwrite := widget.NewButton("Overwrite", nil)
	labels := map[string]string{}
	refresh := func() {
		var opts []string
		labels = map[string]string{}
		selected := ""
		for _, d := range a.filterDictionaryEntries(a.listDictionaryEntries(w), showAll.Checked) {
			label := d.label()
			opts = append(opts, label)
			labels[label] = d.Name
			if d.Name == chosen {
				selected = label
			}
		}
		if chosen == emptyDictionaryName && len(entries) > 0 {
			selected = "Session dictionary"
			if p.namesDirty {
				selected = "Unsaved names"
			}
			opts = append(opts, selected)
		}
		changed := picker.OnChanged
		picker.OnChanged = nil
		picker.SetOptions(opts)
		picker.SetSelected(selected)
		picker.OnChanged = changed
		if chosen == emptyDictionaryName || selected == "" {
			del.Disable()
			overwrite.Disable()
		} else {
			del.Enable()
			overwrite.Enable()
		}
	}
	activate := func(name string, m map[string]string) {
		chosen = name
		c.LastDict, c.NamesMapping = name, m
		a.saveConfig()
		rebuild(m)
		refresh()
	}
	picker.OnChanged = func(label string) {
		name := labels[label]
		if name == "" || name == chosen && name != emptyDictionaryName {
			return
		}
		load := func() {
			m, err := a.loadDictionary(name)
			if err != nil {
				refresh()
				dialog.ShowError(err, w)
				return
			}
			activate(name, m)
		}
		if p.namesDirty {
			refresh()
			dialog.ShowConfirm("Switch dictionary", "Discard unsaved changes?", func(ok bool) {
				if ok {
					load()
				}
			}, w)
		} else {
			load()
		}
	}
	showAll.OnChanged = func(bool) { refresh() }
	refresh()
	del.OnTapped = func() {
		name := chosen
		dialog.ShowConfirm("Delete dictionary", "Delete "+name+" and its unsaved changes?", func(ok bool) {
			if !ok {
				return
			}
			if err := a.deleteDictionary(name); err != nil {
				dialog.ShowError(err, w)
				return
			}
			a.clearDictionaryMeta(name)
			activate(emptyDictionaryName, map[string]string{})
		}, w)
	}
	save := func(name string, replace bool) {
		name = strings.TrimSpace(name)
		if name == "" || name == emptyDictionaryName || !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
			dialog.ShowError(fmt.Errorf("enter a dictionary name without a path"), w)
			return
		}
		m, err := readNames(entries)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		home, err := os.UserHomeDir()
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		path := filepath.Join(home, ".focst", "names", name+".json")
		if !replace {
			if _, err = os.Lstat(path); !os.IsNotExist(err) {
				dialog.ShowError(fmt.Errorf("choose an unused dictionary name"), w)
				return
			}
		}
		if err = a.saveDictionary(path, m); err != nil {
			dialog.ShowError(err, w)
			return
		}
		a.setDictionaryMeta(name, c.SourceLang, c.TargetLang)
		activate(name, m)
		status.SetText("Saved")
	}
	overwrite.OnTapped = func() {
		dialog.ShowConfirm("Overwrite dictionary", "Replace all entries in "+chosen+"?", func(ok bool) {
			if ok {
				save(chosen, true)
			}
		}, w)
	}
	saveAs := widget.NewButton("Save as new", func() {
		name := field("")
		dialog.ShowForm("New dictionary", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Name", name)}, func(ok bool) {
			if ok {
				save(name.Text, false)
			}
		}, w)
	})
	use := widget.NewButton("Use for session", func() {
		m, err := readNames(entries)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		activate(emptyDictionaryName, m)
		status.SetText("In use for this session")
	})
	use.Importance = widget.HighImportance
	discard := smallButton("Revert", func() {
		if !p.namesDirty {
			return
		}
		dialog.ShowConfirm("Revert names", "Discard your changes and restore the active dictionary?", func(ok bool) {
			if !ok {
				return
			}
			chosen = c.LastDict
			if chosen == "" {
				chosen = emptyDictionaryName
			}
			rebuild(c.NamesMapping)
			refresh()
		}, w)
	})
	plus := widget.NewButtonWithIcon("Add name", theme.ContentAddIcon(), func() {
		add("", "")
		edited("")
		scroll.ScrollToBottom()
		w.Canvas().Focus(entries[len(entries)-1].source)
	})
	sourceLabel, targetLabel := bold(language.ByCode(c.SourceLang).Name), bold(language.ByCode(c.TargetLang).Name)
	p.updateNames = func() {
		sourceLabel.SetText(language.ByCode(c.SourceLang).Name)
		targetLabel.SetText(language.ByCode(c.TargetLang).Name)
		chosen = emptyDictionaryName
		rebuild(c.NamesMapping)
		refresh()
	}
	top := stack(6, labeled("Active dictionary", container.NewBorder(nil, nil, nil, del, picker)), showAll, widget.NewSeparator(),
		container.NewBorder(nil, nil, bold("Entries"), container.NewHBox(discard, plus)), columns(sourceLabel, targetLabel))
	footer := stack(8, widget.NewSeparator(), container.NewBorder(nil, nil, nil, container.NewHBox(overwrite, saveAs, use), status))
	return container.NewBorder(top, footer, nil, nil, scroll), func(m map[string]string) {
		accept := func() {
			chosen = emptyDictionaryName
			rebuild(m)
			p.namesDirty = true
			refresh()
			status.SetText("Review before use")
		}
		if p.namesDirty {
			dialog.ShowConfirm("Review results", "Replace unsaved edits with extracted names?", func(ok bool) {
				if ok {
					accept()
				}
			}, w)
		} else {
			accept()
		}
	}
}
