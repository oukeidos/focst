package main

import (
	"image/color"
	"os"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestAppearanceVariants(t *testing.T) {
	guiFixture(t)
	for _, mode := range []string{systemTheme, lightTheme, darkTheme} {
		th := orbitTheme{Theme: theme.DefaultTheme(), mode: mode}
		for _, v := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
			dark := mode == darkTheme || mode == systemTheme && v == theme.VariantDark
			bg := color.NRGBAModel.Convert(th.Color(theme.ColorNameBackground, v)).(color.NRGBA)
			fg := color.NRGBAModel.Convert(th.Color(theme.ColorNameForeground, v)).(color.NRGBA)
			if (bg.R < 128) != dark || (fg.R > 128) != dark {
				t.Errorf("mode %s variant %v has background %v, foreground %v", mode, v, bg, fg)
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
	var tab *fyne.Container
	for _, item := range a.settingsTabs.Items {
		if item.Text == "Appearance" {
			a.settingsTabs.Select(item)
			tab = item.Content.(*fyne.Container)
		}
	}
	if tab == nil {
		t.Fatal("missing appearance tab")
	}
	fields := tab.Objects[0].(*fyne.Container).Objects[2].(*widget.Form).Items
	modes := fields[0].Widget.(*fyne.Container).Objects[0].(*widget.RadioGroup)
	scale := fields[1].Widget.(*fyne.Container).Objects[0].(*widget.Select)
	modes.SetSelected(darkTheme)
	scale.SetSelected("150%")
	saved := loadAppearance(p)
	if saved.mode != darkTheme || saved.percent != 150 || os.Getenv("FYNE_SCALE") != "1.5" {
		t.Fatal(saved)
	}
	a.home.orbit.Refresh()
	if !a.home.orbit.frame.dark {
		t.Fatal("orbit did not follow dark mode")
	}
	modes.SetSelected(lightTheme)
	scale.SetSelected("70%")
	a.home.orbit.Refresh()
	if a.home.orbit.frame.dark || os.Getenv("FYNE_SCALE") != "0.7" {
		t.Fatal(a.appearance)
	}
	scale.SetSelected("Auto")
	modes.SetSelected(systemTheme)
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
