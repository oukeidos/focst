package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/pipeline"
)

func integer(e *settingEntry) int { v, _ := strconv.Atoi(strings.TrimSpace(e.Text)); return v }

func (a *focstApp) translationTab(p *settingsPanel) fyne.CanvasObject {
	selection := &a.config.Selection
	space := container.NewStack()
	cloud := container.NewVScroll(a.cloudEditor(p))
	var local fyne.CanvasObject
	initial := "Cloud"
	if selection.Local {
		initial = "Local"
	}
	switchMode := func(choice string) {
		p.flush()
		enabled := choice == "Local"
		space.RemoveAll()
		if enabled {
			if local == nil {
				footer := container.NewHBox()
				editor := a.localEditor(p, footer)
				local = container.NewBorder(nil, stack(10, widget.NewSeparator(), footer), nil, nil, container.NewVScroll(editor))
			}
			space.Add(local)
		} else {
			space.Add(cloud)
		}
		if enabled != selection.Local {
			selection.Local = enabled
			a.saveConfig()
		}
	}
	mode := segments([]string{"Cloud", "Local"}, initial, switchMode)
	switchMode(initial)
	return page("Translation", mode.box, space, nil)
}

const modelDefault = "Model default"

func (a *focstApp) cloudEditor(p *settingsPanel) fyne.CanvasObject {
	selection := &a.config.Selection
	presets := pipeline.CloudPresets()
	saved, loadErr := pipeline.LoadSavedPresets()
	labels := make([]string, 0, len(presets)+1)
	for _, pr := range presets {
		labels = append(labels, pr.DisplayName)
	}
	var newLabel string
	presetOptions := func() []string {
		newLabel = "New preset…"
		values := append(labels, saved.Names()...)
		if loadErr == nil {
			// A preset created by an earlier version may already use this label.
			for slices.Contains(values, newLabel) {
				newLabel = "+ " + newLabel
			}
			values = append(values, newLabel)
		}
		return values
	}
	preset := options(presetOptions(), "")
	preset.PlaceHolder = "No preset"
	var currentLabel string
	selectLabel := func(label string) {
		currentLabel = label
		if label == "" {
			preset.ClearSelected()
		} else {
			preset.SetSelected(label)
		}
	}
	rename := widget.NewButton("Rename", nil)
	remove := widget.NewButton("Delete", nil)
	status := caption("Edits save automatically. Choose Save as… first to keep the original.")
	showActions := func(name string) {
		if name == "" {
			rename.Disable()
			remove.Disable()
			status.Hide()
		} else {
			rename.Enable()
			remove.Enable()
			status.Show()
		}
		if loadErr != nil {
			status.SetText(loadErr.Error())
			status.Importance = widget.DangerImportance
			status.Show()
		}
	}
	route := options(nil, "")
	model := field("")
	level := options(nil, "")
	limit, concurrency := field(""), field("")
	cpl := options([]string{"Off"}, "Off")
	help := caption("")
	editing := false
	p.updateLayout = func() {
		editing = true
		defer func() { editing = false }()
		t := language.Languages[a.config.TargetLang]
		index := cpl.SelectedIndex()
		cpl.SetOptions([]string{"Off", fmt.Sprintf("%d · %s", t.DefaultCPL, t.Name)})
		cpl.SetSelectedIndex(index)
		help.SetText(fmt.Sprintf("%s · %d characters per line when enabled. Prompt guidance only.", t.Name, t.DefaultCPL))
	}
	p.updateLayout()
	setLevels := func(provider, modelID string) {
		values := []string{"none", "minimal", "low", "medium", "high", "xhigh"}
		if provider == pipeline.ProviderGemini {
			values = metadata.GeminiThinkingLevels(strings.TrimPrefix(modelID, "google/"))
		}
		if provider == pipeline.ProviderOpenRouter {
			values = append(values, "max")
		}
		level.SetOptions(append([]string{modelDefault}, values...))
	}
	inheritedLevel := false
	populate := func(label string, choice cloudChoice) {
		editing = true
		defer func() { editing = false }()
		inheritedLevel = choice.PresetLevel
		selectLabel(label)
		route.SetOptions(cloudProviders())
		route.SetSelected(providerName(choice.Provider))
		model.SetText(choice.Model)
		setLevels(choice.Provider, choice.Model)
		level.SetSelected(modelDefault)
		if choice.Level != "" {
			level.SetSelected(choice.Level)
		}
		limit.SetText(strconv.Itoa(choice.MaxTokens))
		concurrency.SetText(strconv.Itoa(choice.Concurrency))
		if choice.PromptCPL {
			cpl.SetSelectedIndex(1)
		} else {
			cpl.SetSelectedIndex(0)
		}
	}
	initial := ""
	if choice, ok := saved[selection.CloudName]; ok {
		initial = selection.CloudName
		selection.Cloud = choice
	} else {
		selection.CloudName = ""
		for _, pr := range presets {
			if pr.Choice() == selection.Cloud {
				initial = pr.DisplayName
			}
		}
	}
	populate(initial, selection.Cloud)
	showActions(selection.CloudName)
	service := func() string { return cloudProviderID(route.Selected) }
	detachBuiltin := func() {
		if !editing && selection.CloudName == "" {
			editing = true
			selectLabel("")
			editing = false
		}
	}
	limit.OnChanged = func(string) { detachBuiltin() }
	concurrency.OnChanged = limit.OnChanged
	group := p.auto(func() error {
		if level.Selected == "" {
			return fmt.Errorf("choose a reasoning level for this provider")
		}
		effort := level.Selected
		if effort == modelDefault {
			effort = ""
		}
		choice := cloudChoice{Provider: service(), Model: strings.TrimSpace(model.Text), Level: effort, Concurrency: integer(concurrency), MaxTokens: integer(limit), PromptCPL: cpl.SelectedIndex() == 1, PresetLevel: inheritedLevel && effort != ""}
		cfg, err := choice.Config()
		if err != nil {
			return err
		}
		choice.Model = cfg.Model
		if name := selection.CloudName; name != "" {
			if saved[name] != choice {
				if err := saved.Change(name, name, choice); err != nil {
					return err
				}
			}
		}
		selection.Cloud = choice
		a.saveConfig()
		return nil
	}, model, limit, concurrency)

	group.scope = "cloud"
	change := func(from, to string, choice cloudChoice) {
		if err := saved.Change(from, to, choice); err != nil {
			dialog.ShowError(err, p.window)
			return
		}
		preset.SetOptions(presetOptions())
		if to == "" {
			to = labels[0]
		}
		preset.SetSelected(to)
	}
	preset.OnChanged = func(s string) {
		if editing {
			return
		}
		if s == newLabel {
			// Creating a preset is an action. Cancel keeps the current selection.
			editing = true
			selectLabel(currentLabel)
			editing = false
			cloudPresetDialog(p.window, saved, "", cloudChoice{}, change)
			return
		}
		choice, named := saved[s]
		selection.CloudName = ""
		if named {
			selection.CloudName = s
		} else if i := slices.Index(labels, s); i >= 0 && i < len(presets) {
			choice = presets[i].Choice()
		} else {
			return
		}
		showActions(selection.CloudName)
		populate(s, choice)
		group.changed()
	}
	route.OnChanged = func(_ string) {
		if editing {
			return
		}
		detachBuiltin()
		oldLevel := level.Selected
		editing = true
		defer func() { editing = false; group.changed() }()
		known := false
		for _, pr := range presets {
			if pr.Model != model.Text && strings.TrimPrefix(pr.Model, "openai/") != model.Text {
				continue
			}
			if q, err := pipeline.ResolvePreset(pr.ID, service()); err == nil {
				model.SetText(q.Model)
				known = true
			}
		}
		if !known {
			model.SetText("")
		}
		setLevels(service(), model.Text)
		if (!inheritedLevel || known) && slices.Contains(level.Options, oldLevel) {
			level.SetSelected(oldLevel)
		} else {
			level.SetSelected(modelDefault)
		}
	}
	model.SetPlaceHolder("Enter any supported model ID")
	modelChanged := model.OnChanged
	model.OnChanged = func(value string) {
		modelChanged(value)
		if editing {
			return
		}
		detachBuiltin()
		editing = true
		defer func() { editing = false }()
		previous := level.Selected
		setLevels(service(), value)
		if inheritedLevel || !slices.Contains(level.Options, previous) {
			level.SetSelected(modelDefault)
		}
	}
	cpl.OnChanged = func(string) {
		if !editing {
			detachBuiltin()
			group.changed()
		}
	}
	level.OnChanged = func(value string) {
		if !editing {
			inheritedLevel = false
		}
		cpl.OnChanged(value)
	}
	saveAs := widget.NewButton("Save as…", func() {
		if group.flush() {
			cloudPresetDialog(p.window, saved, "", selection.Cloud, change)
		}
	})
	rename.OnTapped = func() {
		if group.flush() {
			cloudPresetDialog(p.window, saved, selection.CloudName, selection.Cloud, change)
		}
	}
	remove.OnTapped = func() {
		name := selection.CloudName
		d := dialog.NewConfirm("Delete cloud preset?", fmt.Sprintf("Delete %q from this computer?", name), func(ok bool) {
			if ok {
				change(name, "", cloudChoice{})
			}
		}, p.window)
		d.SetConfirmText("Delete")
		d.SetConfirmImportance(widget.DangerImportance)
		d.Show()
	}
	if loadErr != nil {
		saveAs.Disable()
	}
	bar := container.NewBorder(nil, nil, nil, container.NewHBox(saveAs, rename, remove), preset)
	form := stack(9, labeled("Preset", bar), status, columns(labeled("Provider", route), labeled("Model ID", model)), labeled("Reasoning", level),
		columns(labeled("Concurrent requests", concurrency), labeled("Max output tokens", limit)),
		inset(6, 4, 0, 0, widget.NewSeparator()), bold("Subtitle layout"),
		columns(labeled("Characters per line", cpl), labeled("Line breaks", caption("Up to two lines, with natural breaks."))), help, group.message)
	return form
}

func cloudProviderID(label string) string {
	for _, id := range providers {
		if providerName(id) == label {
			return id
		}
	}
	return ""
}

func cloudProviders() []string {
	labels := make([]string, len(providers))
	for i, id := range providers {
		labels[i] = providerName(id)
	}
	return labels
}

func cloudPresetDialog(w fyne.Window, saved pipeline.SavedPresets, from string, choice cloudChoice, change func(string, string, cloudChoice)) {
	title, action := "Save cloud preset", "Save"
	if from != "" {
		title, action = "Rename cloud preset", "Rename"
	}
	entry := widget.NewEntry()
	entry.SetText(from)
	entry.SetPlaceHolder("Preset name")
	entry.Validator = func(value string) error {
		return saved.CheckName(strings.TrimSpace(value), from)
	}
	items := []*widget.FormItem{widget.NewFormItem("Name", entry)}
	var model *widget.Entry
	var route *widget.Select
	if choice.Model == "" {
		title, action = "New cloud preset", "Create"
		choice = cloudChoice{Concurrency: 7, MaxTokens: pipeline.DefaultCloudMaxTokens}
		route = widget.NewSelect(cloudProviders(), nil)
		route.SetSelected(providerName(pipeline.ProviderOpenRouter))
		model = widget.NewEntry()
		model.SetPlaceHolder("Enter a model ID")
		model.Validator = func(text string) error {
			if strings.TrimSpace(text) == "" {
				return fmt.Errorf("enter a model ID")
			}
			return nil
		}
		items = append(items, widget.NewFormItem("Provider", route), widget.NewFormItem("Model ID", model))
	}
	d := dialog.NewForm(title, action, "Cancel", items, func(ok bool) {
		if ok {
			name := strings.TrimSpace(entry.Text)
			if name != "" && name != from {
				if model != nil {
					choice.Provider = cloudProviderID(route.Selected)
					choice.Model = strings.TrimSpace(model.Text)
				}
				change(from, name, choice)
			}
		}
	}, w)
	entry.OnSubmitted = func(string) { d.Submit() }
	if model != nil {
		entry.OnSubmitted = func(string) { w.Canvas().Focus(model) }
		model.OnSubmitted = func(string) { d.Submit() }
	}
	d.Resize(fyne.NewSize(420, d.MinSize().Height))
	d.Show()
	w.Canvas().Focus(entry)
}

func fileField(w fyne.Window, e *settingEntry) fyne.CanvasObject {
	return container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
		if e.Disabled() {
			return
		}
		dialog.ShowFileOpen(func(f fyne.URIReadCloser, err error) {
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			if f == nil {
				return
			}
			defer f.Close()
			e.SetText(f.URI().Path())
		}, w)
	}), e)
}

func (a *focstApp) localEditor(panel *settingsPanel, footer *fyne.Container) fyne.CanvasObject {
	w := panel.window
	selection := &a.config.Selection
	profiles, loadErr := llamaserver.LoadProfiles()
	if loadErr != nil {
		return caption(loadErr.Error())
	}
	var names []string
	for name := range profiles {
		names = append(names, name)
	}
	slices.Sort(names)
	const blank = "New profile…"
	const gemma = "Use Gemma 4 31B template…"
	picked := options(append(names, blank, gemma), selection.Profile)
	name, alias, bin, gguf, mtpPath, endpoint := field(""), field(""), field(""), field(""), field(""), field("")
	bin.SetPlaceHolder("llama-server on PATH")
	alias.SetPlaceHolder("Model ID or server alias")
	ctx, slots, tokens, concurrency, port, timeout, layers := field(""), field(""), field(""), field(""), field(""), field(""), field("")
	extra := field("")
	extra.MultiLine = true
	extra.SetMinRowsVisible(3)
	extra.SetPlaceHolder("One argument per line")
	auto := options([]string{"Managed llama.cpp", "External server"}, "Managed llama.cpp")
	stay := check("Keep loaded until FoCST closes", nil)
	mtp := check("Use MTP", nil)
	gpu := check("Require all layers on GPU", nil)
	reasoning := options([]string{modelDefault, "off", "on", "auto"}, modelDefault)
	cache := options([]string{modelDefault, "q8_0", "f16", "q4_0", "q4_1", "q5_0", "q5_1"}, modelDefault)
	flash := options([]string{modelDefault, "on", "off", "auto"}, modelDefault)
	defaulted := func(value string) string {
		if value == "" {
			return modelDefault
		}
		return value
	}
	raw := func(s *settingSelect) string {
		if s.Selected == modelDefault {
			return ""
		}
		return s.Selected
	}
	advanced := widget.NewAccordion(widget.NewAccordionItem("Server options", stack(7,
		labeled("Executable", fileField(w, bin)), columns(labeled("KV cache", cache), labeled("Reasoning", reasoning)),
		columns(labeled("Port", port), labeled("Load timeout · seconds", timeout)), columns(labeled("Flash attention", flash), labeled("GPU layers", layers)),
		gpu, stay, labeled("Extra arguments", extra))))
	mtpFile := fileField(w, mtpPath)
	managed := stack(8, labeled("GGUF model", fileField(w, gguf)), columns(labeled("Context size · tokens", ctx), labeled("Parallel slots", slots)), container.NewBorder(nil, nil, mtp, nil, mtpFile), advanced)
	external := labeled("Server URL", endpoint)
	status := widget.NewLabel("")
	start := widget.NewButtonWithIcon("Start server", theme.MediaPlayIcon(), nil)
	stop := widget.NewButtonWithIcon("Stop", theme.MediaStopIcon(), nil)
	footer.Add(start)
	footer.Add(stop)
	logButton := widget.NewButton("View log", func() {
		server, ok := a.servers.Current()
		if !ok || server.LogFile == "" {
			return
		}
		f, err := os.Open(server.LogFile)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		defer f.Close()
		if info, err := f.Stat(); err == nil && info.Size() > 16384 {
			_, _ = f.Seek(-16384, io.SeekEnd)
		}
		data, err := io.ReadAll(io.LimitReader(f, 16384))
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		showTextDialog(w, "llama.cpp log", string(data))
	})
	footer.Add(logButton)
	footer.Add(status)
	update := func() {
		if auto.SelectedIndex() == 0 {
			managed.Show()
			external.Hide()
			start.SetText("Start server")
		} else {
			managed.Hide()
			external.Show()
			start.SetText("Test connection")
		}
		if gpu.Checked {
			layers.Disable()
		} else {
			layers.Enable()
		}
		if mtp.Checked {
			mtpPath.Enable()
		} else {
			mtpPath.Disable()
		}
		logButton.Hide()
		if server, ok := a.servers.Current(); ok {
			if server.LogFile != "" {
				logButton.Show()
			}
			status.SetText("Running")
			stop.Show()
		} else {
			status.SetText("")
			stop.Hide()
		}
	}
	loading := false
	selected := ""
	load := func(id string) {
		loading = true
		selected = id
		defer func() { loading = false; panel.localDirty = false }()
		p, ok := profiles[id]
		if !ok {
			if id == gemma {
				p = llamaserver.Gemma31B()
				id = llamaserver.GemmaProfile
			} else {
				p = llamaserver.DefaultProfile()
				id = "Local"
			}
		}
		l := p.Launch
		name.SetText(id)
		alias.SetText(l.ModelAlias)
		bin.SetText(l.ServerBin)
		gguf.SetText(l.ModelPath)
		mtpPath.SetText(l.MTPPath)
		endpoint.SetText(l.BaseURL)
		for e, n := range map[*settingEntry]int{ctx: l.CtxSize, slots: l.Parallel, tokens: p.MaxTokens, concurrency: p.Concurrency, port: l.Port, timeout: int(l.LoadTimeout / time.Second)} {
			e.SetText(strconv.Itoa(n))
		}
		layers.SetText(l.GPULayers)
		extra.SetText(strings.Join(l.ExtraArgs, "\n"))
		if l.Mode == llamaserver.ModeStart {
			auto.SetSelectedIndex(0)
		} else {
			auto.SetSelectedIndex(1)
		}
		stay.SetChecked(p.StayLoaded)
		mtp.SetChecked(l.MTP)
		gpu.SetChecked(l.GPUOnly)
		cache.SetSelected(defaulted(l.CacheType))
		reasoning.SetSelected(defaulted(l.Reasoning))
		flash.SetSelected(defaulted(l.FlashAttention))
		update()
	}
	if picked.Selected == "" {
		picked.SetSelected(blank)
	}
	load(picked.Selected)
	selectProfile := func(id string) {
		load(id)
		if _, ok := profiles[id]; ok {
			selection.Profile = id
			a.saveConfig()
		} else {
			status.SetText("Save to activate")
		}
	}
	picked.OnChanged = func(id string) {
		if loading || selected == id {
			return
		}
		if !panel.localDirty {
			selectProfile(id)
			return
		}
		dialog.ShowConfirm("Switch profile", "Discard unsaved profile changes?", func(ok bool) {
			if ok {
				selectProfile(id)
				return
			}
			loading = true
			picked.SetSelected(selected)
			loading = false
		}, w)
	}
	modified := func(refresh bool) {
		if loading {
			return
		}
		panel.localDirty = true
		if !a.serverBusy {
			if refresh {
				update()
			}
			status.SetText("Unsaved edits")
		}
	}
	for _, e := range []*settingEntry{name, alias, bin, gguf, mtpPath, endpoint, ctx, slots, tokens, concurrency, port, timeout, layers, extra} {
		e.OnChanged = func(string) { modified(false) }
	}
	for _, v := range []*settingSelect{auto, reasoning, cache, flash} {
		v.OnChanged = func(string) { modified(true) }
	}
	for _, v := range []*settingCheck{stay, mtp, gpu} {
		v.OnChanged = func(bool) { modified(true) }
	}
	read := func() (string, llamaserver.Profile, error) {
		id := strings.TrimSpace(name.Text)
		p, exists := profiles[selected]
		if !exists {
			p = llamaserver.DefaultProfile()
		}
		if id == "" || id == blank || id == gemma || id == "gemma-31b" {
			return id, p, fmt.Errorf("choose a profile name")
		}
		p.Concurrency = integer(concurrency)
		p.MaxTokens = integer(tokens)
		p.StayLoaded = stay.Checked
		l := &p.Launch
		l.ModelAlias = strings.TrimSpace(alias.Text)
		l.ServerBin = strings.TrimSpace(bin.Text)
		l.ModelPath = strings.TrimSpace(gguf.Text)
		l.MTP = mtp.Checked
		l.MTPPath = strings.TrimSpace(mtpPath.Text)
		l.CtxSize = integer(ctx)
		l.Port = integer(port)
		l.Parallel = integer(slots)
		if auto.SelectedIndex() == 0 {
			seconds, err := number("Load timeout", timeout.Text, 1, 2147483647, false)
			if err != nil {
				return id, p, err
			}
			l.LoadTimeout = time.Duration(seconds) * time.Second
		}
		l.CacheType = raw(cache)
		l.FlashAttention = raw(flash)
		l.Reasoning = raw(reasoning)
		l.GPUOnly = gpu.Checked
		l.GPULayers = strings.TrimSpace(layers.Text)
		l.ExtraArgs = nil
		for _, arg := range strings.Split(extra.Text, "\n") {
			if v := strings.TrimSpace(arg); v != "" {
				l.ExtraArgs = append(l.ExtraArgs, v)
			}
		}
		l.Mode = llamaserver.ModeStart
		l.BaseURL = llamaserver.BaseURL(l.Host, l.Port)
		if auto.SelectedIndex() != 0 {
			l.Mode = llamaserver.ModeExternal
			l.BaseURL = strings.TrimSpace(endpoint.Text)
		}
		_, err := localConfig(id, p)
		return id, p, err
	}
	run := func(stopping bool) {
		if a.serverBusy {
			a.cancelActive("cancel server start")
			return
		}
		if a.busy() {
			dialog.ShowError(fmt.Errorf("wait for the current operation"), w)
			return
		}
		var cfg pipeline.Config
		if !stopping {
			id, p, err := read()
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
			cfg, err = localConfig(id, p)
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
		}
		a.serverBusy = true
		op, cancel := context.WithCancel(context.Background())
		token := a.setActiveCancel(cancel)
		status.SetText("Working…")
		start.SetText("Cancel")
		stop.Hide()
		a.workers.Add(1)
		a.safeGo("server", func() {
			defer a.workers.Done()
			defer a.clearActiveCancel(token)
			defer cancel()
			var err error
			switch {
			case stopping:
				err = a.servers.Stop(op)
			case cfg.LlamaServer.Mode == llamaserver.ModeExternal:
				_, _, err = llamaserver.NewManager().Ensure(op, cfg.LlamaServer)
			default:
				_, err = a.servers.Start(op, cfg.LlamaServer)
			}
			a.safeDo("server.status", func() {
				a.serverBusy = false
				if a.currentSettingsWin != w {
					return
				}
				update()
				if err != nil {
					dialog.ShowError(err, w)
				} else if !stopping && cfg.LlamaServer.Mode == llamaserver.ModeExternal {
					status.SetText("Connected")
				}
			})
		})
	}
	start.OnTapped = func() { run(false) }
	stop.OnTapped = func() { run(true) }
	copyProfile := widget.NewButtonWithIcon("Duplicate", theme.ContentCopyIcon(), func() { name.SetText(name.Text + " copy"); w.Canvas().Focus(name) })
	body := stack(8, columns(labeled("Profile", picked), labeled("Server", auto)),
		columns(labeled("Profile name", container.NewBorder(nil, nil, nil, copyProfile, name)), labeled("Model ID", alias)), external, managed,
		columns(labeled("Concurrent requests", concurrency), labeled("Max output tokens", tokens)))
	save := func() error {
		id, p, err := read()
		if err != nil {
			return err
		}
		latest, err := llamaserver.LoadProfiles()
		if err != nil {
			return err
		}
		if _, exists := latest[id]; exists && picked.Selected != id {
			return fmt.Errorf("profile name already exists")
		}
		latest[id] = p
		if err = llamaserver.SaveProfiles(latest); err != nil {
			return err
		}
		profiles = latest
		names = names[:0]
		for key := range profiles {
			names = append(names, key)
		}
		slices.Sort(names)
		loading = true
		picked.SetOptions(append(names, blank, gemma))
		picked.SetSelected(id)
		selectProfile(id)
		return nil
	}
	saveButton := widget.NewButton("Save profile", func() {
		if err := save(); err != nil {
			dialog.ShowError(err, w)
			return
		}
		status.SetText("Saved")
	})
	saveButton.Importance = widget.HighImportance
	footer.Add(layout.NewSpacer())
	footer.Add(saveButton)
	return body
}
