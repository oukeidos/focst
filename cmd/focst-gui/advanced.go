package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/translator"
)

func (c *AppConfig) loadOptions(p fyne.Preferences) {
	c.CloudGlossary = p.BoolWithFallback("CloudGlossary", true)
	c.LocalGlossary = p.Bool("LocalGlossary")
	c.ReviewGlossary = p.Bool("ReviewGlossary")
	c.CleanupMode = p.String("CleanupMode")
	if c.CleanupMode != cleanupOff && c.CleanupMode != cleanupRepair {
		c.CleanupMode = cleanupDetect
	}
	c.CleanupScripts = p.StringWithFallback("CleanupScripts", "auto")
	c.SaveCleanupReport = p.Bool("SaveCleanupReport")
	c.FixedChunks = p.Bool("FixedChunks")
	c.MinCues = p.Int("MinCues")
	c.MaxCues = p.Int("MaxCues")
	c.Attempts = p.Int("Attempts")
	c.TimeoutSeconds = p.Int("TimeoutSeconds")
	c.NamesProvider = p.String("NamesProvider")
	if c.NamesProvider != pipeline.ProviderOpenAI && c.NamesProvider != pipeline.ProviderOpenRouter {
		c.NamesProvider = pipeline.ProviderOpenRouter
		// Don't silently switch existing installations to a different service.
		if p.String("TranslationSelection") != "" || p.String("Model") != "" {
			c.NamesProvider = pipeline.ProviderOpenAI
		}
	}
	c.NamesModel = p.StringWithFallback("NamesModel", metadata.DefaultOpenRouterNamesModel)
}

func (c AppConfig) saveOptions(p fyne.Preferences) {
	p.SetBool("CloudGlossary", c.CloudGlossary)
	p.SetBool("LocalGlossary", c.LocalGlossary)
	p.SetBool("ReviewGlossary", c.ReviewGlossary)
	p.SetString("CleanupMode", c.CleanupMode)
	p.SetString("CleanupScripts", c.CleanupScripts)
	p.SetBool("SaveCleanupReport", c.SaveCleanupReport)
	p.SetBool("FixedChunks", c.FixedChunks)
	p.SetInt("MinCues", c.MinCues)
	p.SetInt("MaxCues", c.MaxCues)
	p.SetInt("Attempts", c.Attempts)
	p.SetInt("TimeoutSeconds", c.TimeoutSeconds)
	p.SetString("NamesProvider", c.NamesProvider)
	p.SetString("NamesModel", c.NamesModel)
}

func (c AppConfig) glossaryDefault(local bool) bool {
	if local {
		return c.LocalGlossary
	}
	return c.CloudGlossary
}

func (c AppConfig) applyAdvanced(cfg *pipeline.Config) {
	cfg.AutoGlossary = c.glossaryDefault(cfg.Provider == pipeline.ProviderLocal)
	cfg.DetectResidue = c.CleanupMode != cleanupOff
	cfg.RepairResidue = c.CleanupMode == cleanupRepair
	cfg.ResidueScripts = c.CleanupScripts
	if cfg.ResidueScripts == "" {
		cfg.ResidueScripts = "auto"
	}
	cfg.ChunkSize, cfg.ContextSize = c.ChunkSize, c.ContextSize
	cfg.SentenceAwareChunks = !c.FixedChunks
	cfg.MinChunkSize, cfg.MaxChunkSize = c.MinCues, c.MaxCues
	cfg.TranslationRetryAttempts = c.Attempts
	cfg.TranslationTimeout = time.Duration(c.TimeoutSeconds) * time.Second
	cfg.NoPreprocess, cfg.NoLangPreprocess = c.NoPreprocess, c.NoLangPreprocess
	cfg.NoPostprocess, cfg.NoLangPostprocess = c.NoPostprocess, c.NoLangPostprocess
	cfg.ApplyPresetOverrides()
	if !cfg.SentenceAwareChunks {
		cfg.MinChunkSize, cfg.MaxChunkSize = 0, 0
	}
	if cfg.DetectResidue && c.SaveCleanupReport {
		cfg.AutoResidueReport = true
		cfg.ResidueReportPath = cfg.OutputPath + ".cleanup.md"
	}
}

func number(label, text string, lo, hi int, optional bool) (int, error) {
	text = strings.TrimSpace(text)
	if optional && text == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("%s must be a whole number from %d to %d", label, lo, hi)
	}
	return n, nil
}

func optionalField(n int) *settingEntry {
	e := field("")
	if n != 0 {
		e.SetText(strconv.Itoa(n))
	}
	e.SetPlaceHolder("Auto")
	return e
}

func (a *focstApp) advancedTab(p *settingsPanel) fyne.CanvasObject {
	c := &a.config
	target, context := field(strconv.Itoa(c.ChunkSize)), field(strconv.Itoa(c.ContextSize))
	lo, hi := optionalField(c.MinCues), optionalField(c.MaxCues)
	attempts, timeout := optionalField(c.Attempts), optionalField(c.TimeoutSeconds)
	aware := check("Sentence-aware", nil)
	aware.SetChecked(!c.FixedChunks)
	hint := caption("")
	readRange := func() (pipeline.Config, error) {
		cfg := pipeline.Config{SentenceAwareChunks: aware.Checked}
		var err error
		if cfg.ChunkSize, err = number("Target cues", target.Text, 1, maxChunkSizeGUI, false); err != nil {
			return cfg, err
		}
		if aware.Checked {
			if cfg.MinChunkSize, err = number("Minimum cues", lo.Text, 1, maxChunkSizeGUI, true); err != nil {
				return cfg, err
			}
			if cfg.MaxChunkSize, err = number("Maximum cues", hi.Text, 1, maxChunkSizeGUI, true); err != nil {
				return cfg, err
			}
			eff, _ := cfg.Normalize()
			if eff.MinChunkSize > cfg.ChunkSize || eff.MaxChunkSize < cfg.ChunkSize {
				return cfg, fmt.Errorf("target must fall between the minimum and maximum")
			}
		}
		return cfg, nil
	}
	refresh := func(string) {
		cfg, err := readRange()
		if err != nil {
			hint.Importance = widget.DangerImportance
			hint.SetText("Not saved · " + err.Error())
			return
		}
		hint.Importance = widget.MediumImportance
		if !aware.Checked {
			hint.SetText(fmt.Sprintf("Fixed chunks of %d cues.", cfg.ChunkSize))
			return
		}
		eff, _ := cfg.Normalize()
		hint.SetText(fmt.Sprintf("%d–%d cues · Leave limits blank for automatic bounds. No extra model calls.", eff.MinChunkSize, eff.MaxChunkSize))
	}
	aware.OnChanged = func(on bool) {
		if on {
			lo.Enable()
			hi.Enable()
		} else {
			lo.Disable()
			hi.Disable()
		}
		refresh("")
	}
	aware.OnChanged(aware.Checked)
	target.OnChanged, lo.OnChanged, hi.OnChanged = refresh, refresh, refresh
	attempts.SetPlaceHolder(fmt.Sprintf("Auto · %d", translator.DefaultRetryPolicy().MaxAttempts))
	timeout.SetPlaceHolder("Off")
	processing := func(label string, off, noRules bool) (*settingCheck, *settingCheck) {
		rules := check("Language rules", nil)
		parent := check(label, func(on bool) {
			if on {
				rules.Enable()
			} else {
				rules.Disable()
			}
		})
		parent.SetChecked(!off)
		parent.OnChanged(!off)
		rules.SetChecked(!noRules)
		return parent, rules
	}
	pre, preLang := processing("Preprocessing", c.NoPreprocess, c.NoLangPreprocess)
	post, postLang := processing("Postprocessing", c.NoPostprocess, c.NoLangPostprocess)
	resetting := false
	chunk := p.auto(func() error {
		cfg, err := readRange()
		if err != nil {
			return err
		}
		c.FixedChunks = !aware.Checked
		c.ChunkSize = cfg.ChunkSize
		if aware.Checked {
			c.MinCues, c.MaxCues = cfg.MinChunkSize, cfg.MaxChunkSize
		}
		if !resetting {
			a.saveConfig()
		}
		return nil
	}, target, lo, hi)
	toggle := aware.OnChanged
	aware.OnChanged = func(on bool) {
		toggle(on)
		if !resetting {
			chunk.changed()
		}
	}
	bindNumber := func(label string, e *settingEntry, dest *int, low, high int, optional bool) *autoFields {
		return p.auto(func() error {
			n, err := number(label, e.Text, low, high, optional)
			if err != nil {
				return err
			}
			*dest = n
			if !resetting {
				a.saveConfig()
			}
			return nil
		}, e)
	}
	ctx := bindNumber("Context cues", context, &c.ContextSize, 0, maxContextSizeGUI, false)
	tries := bindNumber("Max attempts per chunk", attempts, &c.Attempts, 1, math.MaxInt32, true)
	seconds := bindNumber("Timeout", timeout, &c.TimeoutSeconds, 0, math.MaxInt32, true)
	saveProcessing := func() {
		c.NoPreprocess, c.NoLangPreprocess = !pre.Checked, !preLang.Checked
		c.NoPostprocess, c.NoLangPostprocess = !post.Checked, !postLang.Checked
		if !resetting {
			a.saveConfig()
		}
	}
	for _, v := range []*settingCheck{pre, preLang, post, postLang} {
		changed := v.OnChanged
		v.OnChanged = func(on bool) {
			if changed != nil {
				changed(on)
			}
			if !resetting {
				saveProcessing()
			}
		}
	}
	glossarySection, resetGlossary := a.glossarySettings(&resetting)
	cleanupSection, resetCleanup := a.cleanupSettings(p, &resetting)
	reset := smallButton("Reset defaults", func() {
		resetting = true
		resetCleanup()
		resetGlossary()
		target.SetText("100")
		context.SetText("5")
		for _, e := range []*settingEntry{lo, hi, attempts, timeout} {
			e.SetText("")
		}
		c.MinCues, c.MaxCues, c.TimeoutSeconds = 0, 0, 0
		for _, v := range []*settingCheck{aware, pre, preLang, post, postLang} {
			v.SetChecked(true)
		}
		saveProcessing()
		for _, group := range []*autoFields{chunk, ctx, tries, seconds} {
			group.changed()
		}
		resetting = false
		a.saveConfig()
	})
	body := stack(6, glossarySection, widget.NewSeparator(), container.NewBorder(nil, nil, bold("Chunking"), aware),
		columns(labeled("Target cues per chunk", target), labeled("Context cues per side", context)),
		columns(labeled("Minimum cues", lo), labeled("Maximum cues", hi)), hint, ctx.message, widget.NewSeparator(), bold("Translation requests"),
		columns(labeled("Max attempts per chunk", attempts), labeled("Request timeout · seconds", timeout)), tries.message, seconds.message, caption("Attempts include the first request. The timeout restarts on each attempt."), widget.NewSeparator(), bold("Subtitle processing"),
		columns(stack(0, pre, inset(0, 0, 22, 0, preLang)), stack(0, post, inset(0, 0, 22, 0, postLang))), widget.NewSeparator(), cleanupSection)
	return page("Advanced", reset, container.NewVScroll(body), nil)
}
