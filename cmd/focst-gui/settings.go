package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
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

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/pipeline"
)

func field(value string) *widget.Entry { e := widget.NewEntry(); e.SetText(value); return e }
func integer(e *widget.Entry) int      { v, _ := strconv.Atoi(strings.TrimSpace(e.Text)); return v }
func options(vals []string, value string) *widget.Select {
	s := widget.NewSelect(vals, nil)
	s.SetSelected(value)
	return s
}

func (a *focstApp) translationTab(w fyne.Window) fyne.CanvasObject {
	draft := a.config.Selection
	space := container.NewStack()
	footer := container.NewHBox()
	mode := options([]string{"Cloud", "Local"}, "Cloud")
	if draft.Local {
		mode.SetSelected("Local")
	}
	var apply func() error
	switchMode := func(choice string) {
		draft.Local = choice == "Local"
		space.RemoveAll()
		footer.RemoveAll()
		if draft.Local {
			var entries fyne.CanvasObject
			entries, apply = a.localEditor(w, &draft, footer)
			space.Add(entries)
		} else {
			entries, save := cloudEditor(&draft)
			space.Add(entries)
			apply = save
		}
	}
	switchMode(mode.Selected)
	mode.OnChanged = switchMode
	title := widget.NewLabelWithStyle("Translation", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	save := widget.NewButton("Apply", func() {
		if a.serverBusy {
			return
		}
		if err := apply(); err != nil {
			dialog.ShowError(err, w)
			return
		}
		a.config.Selection = draft
		a.saveConfig()
		input := a.pendingInput
		w.Close()
		if input != "" {
			route := a.routeLabel()
			if !draft.Local {
				route = providerName(draft.Cloud.Provider) + " · " + shorten(draft.Cloud.Model, 22)
			}
			dialog.ShowConfirm("Start translation", shorten(filepath.Base(input), 30)+"\n"+route, func(ok bool) {
				if ok {
					a.startTranslation(input)
				}
			}, a.window)
		}
	})
	save.Importance = widget.HighImportance
	bottom := container.NewVBox(widget.NewSeparator(), container.NewHBox(footer, layout.NewSpacer(), widget.NewButton("Cancel", w.Close), save))
	return container.New(layout.NewCustomPaddedLayout(12, 12, 16, 16), container.NewBorder(container.NewVBox(container.NewHBox(title, layout.NewSpacer(), mode), widget.NewSeparator()), bottom, nil, nil, container.NewVScroll(space)))
}

const modelDefault = "Model default"

func cloudEditor(draft *selection) (fyne.CanvasObject, func() error) {
	p := draft.Cloud
	presets := pipeline.CloudPresets()
	labels := []string{"GPT-6.2 Sol", "GPT-6 Luna", "Gemini Helium", "Custom"}
	preset := options(labels, "Custom")
	route := options(nil, "")
	model := field("")
	level := options(nil, "")
	limit, concurrency := field(""), field("")
	cpl := widget.NewCheck("Request a character limit per line", nil)
	editing := false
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
	populate := func(choice cloudChoice) {
		editing = true
		defer func() { editing = false }()
		label := labels[3]
		for i, pr := range presets {
			if q, err := pipeline.ResolvePreset(pr.ID, choice.Provider); err == nil && presetChoice(q) == choice {
				label = labels[i]
			}
		}
		preset.SetSelected(label)
		route.SetOptions([]string{"OpenRouter", "OpenAI", "Google"})
		route.SetSelected(providerName(choice.Provider))
		model.SetText(choice.Model)
		setLevels(choice.Provider, choice.Model)
		level.SetSelected(modelDefault)
		if choice.Level != "" {
			level.SetSelected(choice.Level)
		}
		limit.SetText(strconv.Itoa(choice.MaxTokens))
		concurrency.SetText(strconv.Itoa(choice.Concurrency))
		cpl.SetChecked(choice.PromptCPL)
	}
	populate(p)
	service := func() string {
		for _, id := range providers {
			if providerName(id) == route.Selected {
				return id
			}
		}
		return ""
	}
	custom := func() {
		if !editing {
			editing = true
			preset.SetSelected("Custom")
			editing = false
		}
	}
	preset.OnChanged = func(s string) {
		if editing {
			return
		}
		i := slices.Index(labels, s)
		if i >= 0 && i < len(presets) {
			populate(presetChoice(presets[i]))
			return
		}
		if draft.Custom.Model != "" {
			populate(draft.Custom)
			custom()
		}
	}
	route.OnChanged = func(_ string) {
		if editing {
			return
		}
		oldLevel := level.Selected
		editing = true
		defer func() { editing = false }()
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
			preset.SetSelected("Custom")
		}
		setLevels(service(), model.Text)
		if slices.Contains(level.Options, oldLevel) {
			level.SetSelected(oldLevel)
		} else {
			level.ClearSelected()
		}
	}
	model.SetPlaceHolder("Enter any supported model ID")
	model.OnChanged = func(value string) {
		if editing {
			return
		}
		custom()
		previous := level.Selected
		setLevels(service(), value)
		if !slices.Contains(level.Options, previous) {
			level.SetSelected(modelDefault)
		}
	}
	level.OnChanged = func(string) { custom() }
	limit.OnChanged = func(string) { custom() }
	concurrency.OnChanged = func(string) { custom() }
	cpl.OnChanged = func(bool) { custom() }
	form := widget.NewForm(
		widget.NewFormItem("Preset", preset), widget.NewFormItem("Provider", route), widget.NewFormItem("Model ID", model),
		widget.NewFormItem("Reasoning", level), widget.NewFormItem("Concurrency", concurrency), widget.NewFormItem("Max output tokens", limit),
	)
	return container.NewVBox(form, widget.NewSeparator(), cpl), func() error {
		if level.Selected == "" {
			return fmt.Errorf("choose a reasoning level for this provider")
		}
		effort := level.Selected
		if effort == modelDefault {
			effort = ""
		}
		choice := cloudChoice{service(), strings.TrimSpace(model.Text), effort, integer(concurrency), integer(limit), cpl.Checked}
		cfg, err := choice.config()
		if err != nil {
			return err
		}
		choice.Model = cfg.Model
		draft.Cloud = choice
		if preset.Selected == "Custom" || choice.Provider == pipeline.ProviderOpenAI {
			draft.Custom = choice
		}
		return nil
	}
}

func fileField(w fyne.Window, e *widget.Entry) fyne.CanvasObject {
	return container.NewBorder(nil, nil, nil, widget.NewButtonWithIcon("", theme.FolderOpenIcon(), func() {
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

func (a *focstApp) localEditor(w fyne.Window, draft *selection, footer *fyne.Container) (fyne.CanvasObject, func() error) {
	profiles, loadErr := llamaserver.LoadProfiles()
	if loadErr != nil {
		return widget.NewLabel(loadErr.Error()), func() error { return loadErr }
	}
	var names []string
	for name := range profiles {
		names = append(names, name)
	}
	slices.Sort(names)
	const blank = "New profile…"
	const gemma = "Use Gemma 4 31B template…"
	picked := options(append(names, blank, gemma), draft.Profile)
	name, alias, bin, gguf, mtpPath, endpoint := field(""), field(""), field(""), field(""), field(""), field("")
	bin.SetPlaceHolder("llama-server on PATH")
	alias.SetPlaceHolder("Model ID or server alias")
	ctx, slots, tokens, concurrency, port, timeout, layers := field(""), field(""), field(""), field(""), field(""), field(""), field("")
	extra := widget.NewMultiLineEntry()
	extra.SetMinRowsVisible(3)
	extra.SetPlaceHolder("One argument per line")
	auto := widget.NewCheck("Start llama.cpp automatically", nil)
	stay := widget.NewCheck("Keep loaded until FoCST closes", nil)
	mtp := widget.NewCheck("Use MTP", nil)
	gpu := widget.NewCheck("Require all layers on GPU", nil)
	reasoning := options([]string{modelDefault, "off", "on", "auto"}, modelDefault)
	cache := options([]string{modelDefault, "q8_0", "f16", "q4_0", "q4_1", "q5_0", "q5_1"}, modelDefault)
	flash := options([]string{modelDefault, "on", "off", "auto"}, modelDefault)
	defaulted := func(value string) string {
		if value == "" {
			return modelDefault
		}
		return value
	}
	raw := func(s *widget.Select) string {
		if s.Selected == modelDefault {
			return ""
		}
		return s.Selected
	}
	paths := widget.NewForm(widget.NewFormItem("Server", fileField(w, bin)), widget.NewFormItem("Model", fileField(w, gguf)), widget.NewFormItem("MTP", container.NewBorder(nil, nil, mtp, nil, fileField(w, mtpPath))))
	settings := container.NewGridWithColumns(2,
		widget.NewForm(widget.NewFormItem("Context", ctx), widget.NewFormItem("KV cache", cache)),
		widget.NewForm(widget.NewFormItem("Slots", slots), widget.NewFormItem("Reasoning", reasoning)))
	advanced := widget.NewAccordion(widget.NewAccordionItem("Advanced options", container.NewVBox(
		widget.NewForm(widget.NewFormItem("Flash attention", flash), widget.NewFormItem("Port", port), widget.NewFormItem("Load timeout (s)", timeout), widget.NewFormItem("GPU layers", layers), widget.NewFormItem("Extra arguments", extra)), gpu, stay)))
	managed := container.NewVBox(paths, settings, advanced)
	external := widget.NewForm(widget.NewFormItem("Server URL", endpoint))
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
		if auto.Checked {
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
	auto.OnChanged = func(bool) { update() }
	gpu.OnChanged = auto.OnChanged
	mtp.OnChanged = auto.OnChanged
	load := func(id string) {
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
		for e, n := range map[*widget.Entry]int{ctx: l.CtxSize, slots: l.Parallel, tokens: p.MaxTokens, concurrency: p.Concurrency, port: l.Port, timeout: int(l.LoadTimeout / time.Second)} {
			e.SetText(strconv.Itoa(n))
		}
		layers.SetText(l.GPULayers)
		extra.SetText(strings.Join(l.ExtraArgs, "\n"))
		auto.SetChecked(l.Mode == llamaserver.ModeStart)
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
	picked.OnChanged = load
	read := func() (string, llamaserver.Profile, error) {
		id := strings.TrimSpace(name.Text)
		p := llamaserver.DefaultProfile()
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
		l.LoadTimeout = time.Duration(integer(timeout)) * time.Second
		l.CacheType = raw(cache)
		l.FlashAttention = raw(flash)
		l.Reasoning = raw(reasoning)
		l.GPUOnly = gpu.Checked
		l.GPULayers = strings.TrimSpace(layers.Text)
		for _, arg := range strings.Split(extra.Text, "\n") {
			if v := strings.TrimSpace(arg); v != "" {
				l.ExtraArgs = append(l.ExtraArgs, v)
			}
		}
		l.BaseURL = llamaserver.BaseURL(l.Host, l.Port)
		if !auto.Checked {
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
	body := container.NewVBox(container.NewBorder(nil, nil, nil, copyProfile, picked),
		widget.NewForm(widget.NewFormItem("Profile name", name), widget.NewFormItem("Model ID", alias)), auto, external,
		container.NewGridWithColumns(2, widget.NewForm(widget.NewFormItem("Concurrency", concurrency)), widget.NewForm(widget.NewFormItem("Max output", tokens))), managed)
	return body, func() error {
		id, p, err := read()
		if err != nil {
			return err
		}
		if _, exists := profiles[id]; exists && picked.Selected != id {
			return fmt.Errorf("profile name already exists")
		}
		profiles[id] = p
		if err = llamaserver.SaveProfiles(profiles); err != nil {
			return err
		}
		draft.Profile = id
		return nil
	}
}
