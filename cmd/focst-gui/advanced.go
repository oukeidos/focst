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
)

func (c *AppConfig) loadOptions(p fyne.Preferences) {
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
	p.SetBool("FixedChunks", c.FixedChunks)
	p.SetInt("MinCues", c.MinCues)
	p.SetInt("MaxCues", c.MaxCues)
	p.SetInt("Attempts", c.Attempts)
	p.SetInt("TimeoutSeconds", c.TimeoutSeconds)
	p.SetString("NamesProvider", c.NamesProvider)
	p.SetString("NamesModel", c.NamesModel)
}

func supportsTimeout(provider string) bool {
	return provider == pipeline.ProviderOpenRouter || provider == pipeline.ProviderLocal
}

func (c AppConfig) applyAdvanced(cfg *pipeline.Config) {
	cfg.ChunkSize, cfg.ContextSize = c.ChunkSize, c.ContextSize
	cfg.SentenceAwareChunks = !c.FixedChunks
	if !c.FixedChunks {
		cfg.MinChunkSize, cfg.MaxChunkSize = c.MinCues, c.MaxCues
	}
	cfg.TranslationRetryAttempts = c.Attempts
	if supportsTimeout(cfg.Provider) {
		cfg.TranslationTimeout = time.Duration(c.TimeoutSeconds) * time.Second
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

func optionalField(n int) *widget.Entry {
	e := field("")
	if n != 0 {
		e.SetText(strconv.Itoa(n))
	}
	e.SetPlaceHolder("Auto")
	return e
}

func (a *focstApp) advancedTab(p *settingsPanel) fyne.CanvasObject {
	c := &p.draft
	target, context := field(strconv.Itoa(c.ChunkSize)), field(strconv.Itoa(c.ContextSize))
	lo, hi := optionalField(c.MinCues), optionalField(c.MaxCues)
	attempts, timeout := optionalField(c.Attempts), optionalField(c.TimeoutSeconds)
	aware := widget.NewCheck("Sentence-aware", nil)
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
			hint.SetText(err.Error())
			return
		}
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
	savedTimeout := timeout.Text
	p.updateRequests = func() {
		provider := p.cloudProvider()
		if c.Selection.Local {
			provider = pipeline.ProviderLocal
		}
		cfg, _ := (pipeline.Config{Provider: provider}).Normalize()
		attempts.SetPlaceHolder(fmt.Sprintf("Auto · %d for %s", cfg.TranslationRetryAttempts, providerName(provider)))
		if supportsTimeout(provider) {
			timeout.Enable()
			timeout.SetPlaceHolder("Off")
			timeout.SetText(savedTimeout)
		} else {
			timeout.Disable()
			timeout.SetPlaceHolder("Unavailable for " + providerName(provider))
			timeout.SetText("")
		}
	}
	// Keep the user's unsubmitted timeout when visiting another page or provider.
	timeout.OnChanged = func(s string) {
		if !timeout.Disabled() {
			savedTimeout = s
		}
	}
	processing := func(label string, off, noRules bool) (*widget.Check, *widget.Check) {
		rules := widget.NewCheck("Language rules", nil)
		parent := widget.NewCheck(label, func(on bool) {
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
	p.applyAdvanced = func() error {
		cfg, err := readRange()
		if err != nil {
			return err
		}
		ctx, err := number("Context cues", context.Text, 0, maxContextSizeGUI, false)
		if err != nil {
			return err
		}
		tries, err := number("Max attempts", attempts.Text, 1, math.MaxInt32, true)
		if err != nil {
			return err
		}
		sec := c.TimeoutSeconds
		if c.Selection.Local || supportsTimeout(p.cloudProvider()) {
			sec, err = number("Timeout", savedTimeout, 0, math.MaxInt32, true)
			if err != nil {
				return err
			}
		}
		c.FixedChunks = !aware.Checked
		c.ChunkSize, c.ContextSize = cfg.ChunkSize, ctx
		if aware.Checked {
			c.MinCues, c.MaxCues = cfg.MinChunkSize, cfg.MaxChunkSize
		}
		c.Attempts, c.TimeoutSeconds = tries, sec
		c.NoPreprocess, c.NoLangPreprocess = !pre.Checked, !preLang.Checked
		c.NoPostprocess, c.NoLangPostprocess = !post.Checked, !postLang.Checked
		return nil
	}
	reset := smallButton("Reset defaults", func() {
		target.SetText("100")
		context.SetText("5")
		for _, e := range []*widget.Entry{lo, hi, attempts, timeout} {
			e.SetText("")
		}
		savedTimeout = ""
		c.MinCues, c.MaxCues, c.TimeoutSeconds = 0, 0, 0
		for _, v := range []*widget.Check{aware, pre, preLang, post, postLang} {
			v.SetChecked(true)
		}
	})
	body := stack(6, container.NewBorder(nil, nil, bold("Chunking"), aware),
		columns(labeled("Target cues per chunk", target), labeled("Context cues per side", context)),
		columns(labeled("Minimum cues", lo), labeled("Maximum cues", hi)), hint, widget.NewSeparator(), bold("Translation requests"),
		columns(labeled("Max attempts", attempts), labeled("Timeout · seconds", timeout)), widget.NewSeparator(), bold("Subtitle processing"),
		columns(stack(0, pre, inset(0, 0, 22, 0, preLang)), stack(0, post, inset(0, 0, 22, 0, postLang))))
	return page("Advanced", nil, container.NewVScroll(body), a.actions(p, reset))
}
