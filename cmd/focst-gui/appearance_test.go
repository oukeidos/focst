package main

import (
	"image"
	"image/color"
	"os"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestAppearanceVariants(t *testing.T) {
	app := guiFixture(t)
	for _, mode := range []string{systemTheme, lightTheme, darkTheme} {
		th := orbitTheme{Theme: theme.DefaultTheme(), mode: mode}
		for _, v := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark, app.Settings().ThemeVariant()} {
			dark := mode == darkTheme || mode == systemTheme && v != theme.VariantLight
			bg := color.NRGBAModel.Convert(th.Color(theme.ColorNameBackground, v)).(color.NRGBA)
			fg := color.NRGBAModel.Convert(th.Color(theme.ColorNameForeground, v)).(color.NRGBA)
			if (bg.R < 128) != dark || (fg.R > 128) != dark {
				t.Errorf("mode %s variant %v has background %v, foreground %v", mode, v, bg, fg)
			}
		}
	}
}

func TestOrbitTransparentBackground(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, state := range []AppState{StateIdle, StateProcessing, StateSuccess, StateFailure, StatePartialSuccess, StateCanceled} {
			frame := orbitFrame{state: state, dark: dark, progress: .5}
			img := frame.image(204, 204)
			for _, p := range []image.Point{{0, 0}, {203, 203}, {70, 102}, {82, 82}} {
				if _, _, _, a := img.At(p.X, p.Y).RGBA(); a != 0 {
					t.Fatalf("dark=%v state=%v: background painted at %v", dark, state, p)
				}
			}
			if _, _, _, a := img.At(102, 102).RGBA(); state == StateIdle && a != 0xffff {
				t.Fatal("plus sign is missing")
			}
		}
	}
}

func TestAppearanceControls(t *testing.T) {
	t.Setenv("FYNE_SCALE", "1.15")
	app := guiFixture(t)
	p := app.Preferences()
	a := newFocstApp(app.NewWindow("FoCST"))
	if a.appearance.mode != systemTheme || a.appearance.percent != 0 {
		t.Fatal(a.appearance)
	}
	a.showSettingsWindow()
	defer a.currentSettingsWin.Close()
	a.panel.selectPage("Appearance")
	tab := a.panel.pages["Appearance"]
	modes := func(label string) {
		for _, btn := range widgets[*widget.Button](tab) {
			if btn.Text == label {
				btn.OnTapped()
				return
			}
		}
		t.Fatal("theme option not found", label)
	}
	scale := widgets[*settingSelect](tab)[0]
	modes(darkTheme)
	scale.SetSelected("150%")
	saved := loadAppearance(p)
	if saved.mode != darkTheme || saved.percent != 150 || os.Getenv("FYNE_SCALE") != "1.5" {
		t.Fatal(saved)
	}
	a.home.orbit.Refresh()
	if !a.home.orbit.frame.dark {
		t.Fatal("orbit did not follow dark mode")
	}
	modes(lightTheme)
	scale.SetSelected("70%")
	a.home.orbit.Refresh()
	if a.home.orbit.frame.dark || os.Getenv("FYNE_SCALE") != "0.7" {
		t.Fatal(a.appearance)
	}
	scale.SetSelected("Auto")
	modes(systemTheme)
	if os.Getenv("FYNE_SCALE") != "1.15" || p.Int("AppearanceScale") != 0 || p.String("AppearanceTheme") != systemTheme {
		t.Fatal(a.appearance)
	}
}

func TestInvalidAppearanceFallsBackToAuto(t *testing.T) {
	t.Setenv("FYNE_SCALE", "")
	if err := os.Unsetenv("FYNE_SCALE"); err != nil {
		t.Fatal(err)
	}
	p := guiFixture(t).Preferences()
	p.SetString("AppearanceTheme", "unknown")
	for _, percent := range []int{-1, 69, 105, 160} {
		p.SetInt("AppearanceScale", percent)
		a := loadAppearance(p)
		if a.mode != systemTheme || a.percent != 0 {
			t.Fatal(a)
		}
		if err := a.apply(); err != nil {
			t.Fatal(err)
		}
		if _, ok := os.LookupEnv("FYNE_SCALE"); ok {
			t.Fatal("unexpected scale override")
		}
	}
}
