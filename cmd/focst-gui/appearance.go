package main

import (
	"fmt"
	"os"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	systemTheme = "System"
	lightTheme  = "Light"
	darkTheme   = "Dark"
	minScale    = 70
	maxScale    = 150
	scaleStep   = 10
)

type appearance struct {
	mode            string
	percent         int // Zero follows Fyne's startup settings.
	initialScale    string
	hasInitialScale bool
}

func loadAppearance(p fyne.Preferences) appearance {
	var a appearance
	a.initialScale, a.hasInitialScale = os.LookupEnv("FYNE_SCALE")
	a.mode = p.String("AppearanceTheme")
	if a.mode != lightTheme && a.mode != darkTheme {
		a.mode = systemTheme
	}
	a.percent = p.Int("AppearanceScale")
	if a.percent < minScale || a.percent > maxScale || a.percent%scaleStep != 0 {
		a.percent = 0
	}
	return a
}

// Fyne reads FYNE_SCALE when it creates a window and on every settings
// notification. Only change this process, never the shared Fyne settings file.
func (a appearance) apply() error {
	var err error
	switch {
	case a.percent != 0:
		err = os.Setenv("FYNE_SCALE", strconv.FormatFloat(float64(a.percent)/100, 'f', -1, 64))
	case a.hasInitialScale:
		err = os.Setenv("FYNE_SCALE", a.initialScale)
	default:
		err = os.Unsetenv("FYNE_SCALE")
	}
	if err != nil {
		return err
	}
	fyne.CurrentApp().Settings().SetTheme(orbitTheme{Theme: theme.DefaultTheme(), mode: a.mode})
	return nil
}

func scaleLabel(percent int) string {
	if percent == 0 {
		return "Auto"
	}
	return fmt.Sprintf("%d%%", percent)
}

func (a *focstApp) appearanceTab(w fyne.Window) fyne.CanvasObject {
	title := widget.NewLabelWithStyle("Appearance", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	modes := widget.NewRadioGroup([]string{systemTheme, lightTheme, darkTheme}, nil)
	modes.Horizontal = true
	modes.Required = true
	modes.SetSelected(a.appearance.mode)
	choices := []string{scaleLabel(0)}
	for n := minScale; n <= maxScale; n += scaleStep {
		choices = append(choices, scaleLabel(n))
	}
	scale := options(choices, scaleLabel(a.appearance.percent))
	update := func(string) {
		next := a.appearance
		next.mode = modes.Selected
		next.percent = 0
		if index := scale.SelectedIndex(); index > 0 {
			next.percent = minScale + (index-1)*scaleStep
		}
		if next == a.appearance {
			return
		}
		settingsSize := w.Canvas().Size()
		if err := next.apply(); err != nil {
			dialog.ShowError(err, w)
			return
		}
		if next.percent != a.appearance.percent {
			// Refresh native size limits at the new scale. Using the last physical
			// window size accumulates rounding error after several scale changes.
			a.window.SetFixedSize(false)
			a.window.Resize(mainWindowSize)
			a.window.SetFixedSize(true)
			if !w.FullScreen() {
				w.Resize(settingsSize)
			}
		}
		a.appearance = next
		prefs := fyne.CurrentApp().Preferences()
		prefs.SetString("AppearanceTheme", next.mode)
		prefs.SetInt("AppearanceScale", next.percent)
	}
	modes.OnChanged = update
	scale.OnChanged = update
	form := widget.NewForm(
		widget.NewFormItem("Theme", container.NewHBox(modes)),
		widget.NewFormItem("UI scale", container.NewHBox(scale)),
	)
	help := widget.NewLabel("Auto uses the default display settings. Percentages scale the entire interface relative to the display scale.")
	help.Wrapping = fyne.TextWrapWord
	return container.New(layout.NewCustomPaddedLayout(12, 12, 16, 16), container.NewVBox(title, widget.NewSeparator(), form, help))
}
