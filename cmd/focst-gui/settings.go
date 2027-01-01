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
	menu := presetMenu[cloudChoice]{
		window: p.window, kind: "cloud", store: saved, loadErr: loadErr, builtins: labels,
		current: func() cloudChoice { return selection.Cloud },
		create:  func(entry *widget.Entry, save func(string, cloudChoice)) { newCloudPreset(p.window, entry, save) },
	}
	route := options(nil, "")
	model := field("")
	level := options(nil, "")
	limit, concurrency := field(""), field("")
	cpl := options([]string{"Off"}, "Off")
	overrides := a.newOverrideEditor(p, false)
	var fields presetFields
	readOnly := false
	help := caption("")
	editing := false
	p.updateLayout = func() {
		defer fields.refresh(readOnly)
		editing = true
		defer func() { editing = false }()
		t, ok := language.GetLanguage(a.config.TargetLang)
		index := cpl.SelectedIndex()
		if !ok {
			cpl.SetOptions([]string{"Off", "On"})
			cpl.SetSelectedIndex(index)
			help.SetText("Choose a target language to see the line limit.")
			return
		}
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
	populate := func(choice cloudChoice, builtin bool) {
		editing = true
		defer func() { editing = false }()
		inheritedLevel = choice.PresetLevel
		readOnly = builtin
		defer fields.refresh(readOnly)
		overrides.setReadOnly(readOnly)
		overrides.load(choice.Overrides)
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
	populate(selection.Cloud, selection.CloudName == "")
	service := func() string { return cloudProviderID(route.Selected) }
	group := p.auto(func() error {
		if readOnly {
			return nil
		}
		if level.Selected == "" {
			return fmt.Errorf("choose a reasoning level for this provider")
		}
		effort := level.Selected
		if effort == modelDefault {
			effort = ""
		}
		choice := cloudChoice{Provider: service(), Model: strings.TrimSpace(model.Text), Level: effort, Concurrency: integer(concurrency), MaxTokens: integer(limit), PromptCPL: cpl.SelectedIndex() == 1, PresetLevel: inheritedLevel && effort != ""}
		o, err := overrides.read()
		if err != nil {
			return err
		}
		choice.Overrides = o
		cfg, err := choice.Config()
		if err != nil {
			return err
		}
		choice.Model = cfg.Model
		if name := selection.CloudName; saved[name] != choice {
			if err := saved.Change(name, name, choice); err != nil {
				return err
			}
		}
		selection.Cloud = choice
		a.saveConfig()
		return nil
	}, model, limit, concurrency)

	group.scope = "cloud"
	overrides.group = group
	menu.group = group
	var form *fyne.Container
	menu.pick = func(s string) {
		choice, named := saved[s]
		selection.CloudName = ""
		if named {
			selection.CloudName = s
		} else if i := slices.Index(labels, s); i >= 0 && i < len(presets) {
			choice = presets[i].Choice()
		} else {
			return
		}
		selection.Cloud = choice
		populate(choice, !named)
		group.dirty = false
		group.message.Hide()
		form.Refresh()
		a.saveConfig()
	}
	route.OnChanged = func(_ string) {
		if editing {
			return
		}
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
			group.changed()
		}
	}
	level.OnChanged = func(value string) {
		if !editing {
			inheritedLevel = false
		}
		cpl.OnChanged(value)
	}
	form = stack(5, menu.build(initial), widget.NewSeparator(), bold("Model settings"),
		columns(fields.field("Provider", route, func() string { return route.Selected }), fields.field("Model ID", model, func() string { return model.Text })),
		container.NewGridWithColumns(3,
			fields.field("Reasoning", level, func() string { return level.Selected }),
			fields.field("Concurrent requests", concurrency, func() string { return concurrency.Text }),
			fields.field("Max output tokens", limit, func() string { return limit.Text })),
		widget.NewSeparator(), bold("Subtitle layout"),
		columns(fields.field("Characters per line", cpl, func() string { return cpl.Selected }), labeled("Line breaks", caption("Up to two lines, with natural breaks."))),
		help, overrides.box, group.message)
	fields.refresh(readOnly)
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

func newCloudPreset(w fyne.Window, entry *widget.Entry, save func(string, cloudChoice)) {
	route := widget.NewSelect(cloudProviders(), nil)
	route.SetSelected(providerName(pipeline.ProviderOpenRouter))
	model := widget.NewEntry()
	model.SetPlaceHolder("Enter a model ID")
	model.Validator = func(text string) error {
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("enter a model ID")
		}
		return nil
	}
	items := []*widget.FormItem{widget.NewFormItem("Name", entry), widget.NewFormItem("Provider", route), widget.NewFormItem("Model ID", model)}
	d := dialog.NewForm("New cloud preset", "Create", "Cancel", items, func(ok bool) {
		if ok {
			save(strings.TrimSpace(entry.Text), cloudChoice{Provider: cloudProviderID(route.Selected), Model: strings.TrimSpace(model.Text), Concurrency: 7, MaxTokens: pipeline.DefaultCloudMaxTokens})
		}
	}, w)
	entry.OnSubmitted = func(string) { w.Canvas().Focus(model) }
	model.OnSubmitted = func(string) { d.Submit() }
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
			if e.commit != nil {
				e.commit()
			}
		}, w)
	}), e)
}

var localServerModes = []string{"Managed llama.cpp", "External server"}

func newLocalPreset(w fyne.Window, name *widget.Entry, save func(string, llamaserver.Profile)) {
	mode := options(localServerModes, localServerModes[0])
	model, draft := field(""), field("")
	url, alias := field(llamaserver.DefaultProfile().Launch.BaseURL), field("")
	alias.SetPlaceHolder("Model ID advertised by the server")
	managed := stack(6, labeled("GGUF model", fileField(w, model)), labeled("MTP draft GGUF (optional)", fileField(w, draft)))
	external := stack(6, labeled("Server URL", url), labeled("Model ID", alias))
	message := caption("")
	message.Importance = widget.DangerImportance
	body := stack(6, labeled("Name", name), labeled("Server", mode), managed, external, message)
	d := dialog.NewCustomWithoutButtons("New local preset", body, w)
	update := func(string) {
		message.Hide()
		if mode.SelectedIndex() == 0 {
			managed.Show()
			external.Hide()
		} else {
			managed.Hide()
			external.Show()
		}
		d.Resize(fyne.NewSize(460, d.MinSize().Height))
	}
	mode.OnChanged = update
	create := widget.NewButton("Create", func() {
		p := llamaserver.DefaultProfile()
		if mode.SelectedIndex() == 0 {
			p.Launch.ModelPath = strings.TrimSpace(model.Text)
			p.Launch.MTPPath = strings.TrimSpace(draft.Text)
			p.Launch.MTP = p.Launch.MTPPath != ""
		} else {
			p.Launch.Mode = llamaserver.ModeExternal
			p.Launch.BaseURL = strings.TrimSpace(url.Text)
			p.Launch.ModelAlias = strings.TrimSpace(alias.Text)
		}
		err := name.Validate()
		if err == nil {
			err = p.Validate()
		}
		if err != nil {
			message.SetText(err.Error())
			message.Show()
			d.Resize(fyne.NewSize(460, d.MinSize().Height))
			return
		}
		d.Hide()
		save(strings.TrimSpace(name.Text), p)
	})
	create.Importance = widget.HighImportance
	d.SetButtons([]fyne.CanvasObject{widget.NewButton("Cancel", d.Hide), create})
	update("")
	d.Show()
	w.Canvas().Focus(name)
}

func (a *focstApp) localEditor(panel *settingsPanel, footer *fyne.Container) fyne.CanvasObject {
	w := panel.window
	selection := &a.config.Selection
	profiles, loadErr := llamaserver.LoadProfiles()
	if loadErr != nil {
		return caption(loadErr.Error())
	}
	selected := selection.Profile
	if _, ok := profiles[selected]; !ok {
		selected = ""
	}
	alias, bin, gguf, mtpPath, endpoint := field(""), field(""), field(""), field(""), field("")
	bin.SetPlaceHolder("llama-server on PATH")
	alias.SetPlaceHolder("Model ID or server alias")
	ctx, slots, tokens, concurrency, port, timeout, layers := field(""), field(""), field(""), field(""), field(""), field(""), field("")
	extra := field("")
	extra.MultiLine = true
	extra.SetMinRowsVisible(3)
	extra.SetPlaceHolder("One argument per line")
	auto := options(localServerModes, localServerModes[0])
	stay := check("Keep loaded until FoCST closes", nil)
	overrides := a.newOverrideEditor(panel, true)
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
	advanced := stack(7, widget.NewSeparator(),
		labeled("Executable", fileField(w, bin)), columns(labeled("KV cache", cache), labeled("Reasoning", reasoning)),
		columns(labeled("Port", port), labeled("Load timeout · seconds", timeout)), columns(labeled("Flash attention", flash), labeled("GPU layers", layers)),
		gpu, stay, labeled("Extra arguments", extra))
	mtpFile := fileField(w, mtpPath)
	managed := stack(8, labeled("GGUF model", fileField(w, gguf)), columns(labeled("Context size · tokens", ctx), labeled("Parallel slots", slots)), container.NewBorder(nil, nil, mtp, nil, mtpFile), advanced)
	external := labeled("Server URL", endpoint)
	serverBox := widget.NewAccordion(widget.NewAccordionItem("Server settings", stack(7, labeled("Server", auto), external, managed)))
	status := widget.NewLabel("")
	clearConnection := func(string) {
		if status.Text == "Connected" {
			status.SetText("")
		}
	}
	alias.OnChanged, endpoint.OnChanged = clearConnection, clearConnection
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
	footer.Add(layout.NewSpacer())
	footer.Add(status)
	update := func() {
		serverBox.Items[0].Title = "Server settings · " + auto.Selected
		serverBox.Refresh()
		if a.serverBusy {
			return
		}
		start.Show()
		if selected == "" {
			start.Hide()
		}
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
			if cfg, err := localConfig(selected, profiles[selected]); err == nil && a.servers.NeedsRestart(cfg.LlamaServer) {
				status.SetText("Running · Restart required")
			}
			stop.Show()
		} else {
			status.SetText("")
			stop.Hide()
		}
	}
	loading := false
	load := func(p llamaserver.Profile) {
		loading = true
		defer func() { loading = false }()
		l := p.Launch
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
		overrides.load(p.Overrides)
		mtp.SetChecked(l.MTP)
		gpu.SetChecked(l.GPUOnly)
		cache.SetSelected(defaulted(l.CacheType))
		reasoning.SetSelected(defaulted(l.Reasoning))
		flash.SetSelected(defaulted(l.FlashAttention))
		update()
	}
	read := func() (llamaserver.Profile, error) {
		p := profiles[selected]
		p.Concurrency = integer(concurrency)
		p.MaxTokens = integer(tokens)
		p.StayLoaded = stay.Checked
		o, err := overrides.read()
		if err != nil {
			return p, err
		}
		p.Overrides = o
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
				return p, err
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
		_, err = localConfig(selected, p)
		return p, err
	}
	group := panel.auto(func() error {
		if loading || selected == "" {
			return nil
		}
		value, err := read()
		if err != nil {
			return err
		}
		if err := profiles.Change(selected, selected, value); err != nil {
			return err
		}
		selection.selectProfile(selected, value)
		update()
		return nil
	}, alias, bin, gguf, mtpPath, endpoint, ctx, slots, tokens, concurrency, port, timeout, layers, extra)
	group.scope = "local"
	overrides.group = group
	changed := func() {
		if !loading {
			update()
			group.changed()
		}
	}
	for _, v := range []*settingSelect{auto, reasoning, cache, flash} {
		v.OnChanged = func(string) { changed() }
	}
	for _, v := range []*settingCheck{stay, mtp, gpu} {
		v.OnChanged = func(bool) { changed() }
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
			if !group.flush() {
				return
			}
			var err error
			cfg, err = selection.config()
			if err != nil {
				dialog.ShowError(err, w)
				return
			}
		}
		a.serverBusy = true
		tested := selection.localProfile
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
				// Settings can be edited or switched while the probe is in flight.
				// Neither success nor failure belongs to the new destination.
				if cfg.LlamaServer.Mode == llamaserver.ModeExternal && (group.dirty || tested != selection.localProfile) {
					return
				}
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
	form := stack(5, widget.NewSeparator(), bold("Model settings"),
		labeled("Model ID", alias), columns(labeled("Concurrent requests", concurrency), labeled("Max output tokens", tokens)),
		widget.NewSeparator(), serverBox, overrides.box)
	empty := caption("Choose a local preset or click New preset to set up a model.")
	display := func(id string) {
		selected = id
		selection.selectProfile(id, profiles[id])
		if value, ok := profiles[id]; ok {
			empty.Hide()
			form.Show()
			load(value)
		} else {
			form.Hide()
			empty.Show()
			update()
		}
		group.dirty = false
		group.message.Hide()
	}
	display(selected)
	menu := presetMenu[llamaserver.Profile]{
		window: w, kind: "local", store: profiles, group: group,
		current: func() llamaserver.Profile { return profiles[selected] },
		create:  func(entry *widget.Entry, save func(string, llamaserver.Profile)) { newLocalPreset(w, entry, save) },
		pick: func(id string) {
			display(id)
			a.saveConfig()
		},
	}
	return stack(5, menu.build(selected), group.message, empty, form)
}
