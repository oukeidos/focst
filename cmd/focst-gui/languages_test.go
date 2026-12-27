package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/widget"
	"github.com/oukeidos/focst/internal/language"
)

func TestLanguageBrowserAndSearch(t *testing.T) {
	seen := map[string]bool{}
	for _, row := range languageRows("", "") {
		group := languageRows("", row.groupName())
		if len(group) != row.count {
			t.Fatal(row.Name, len(group), row.count)
		}
		for _, item := range group {
			if item.count != 1 || seen[item.Code] || item.native == "" {
				t.Fatal(item)
			}
			seen[item.Code] = true
		}
	}
	if len(seen) != 126 || len(seen) != len(language.GetSupportedLanguages()) {
		t.Fatal("missing language", len(seen))
	}
	for query, code := range map[string]string{
		"日本語": "ja", "한국어": "ko", "Português do Brasil": "pt-BR", "pt_br": "pt-BR", "  iW ": "he", "zh": "zh-Hans",
		"繁體中文": "zh-Hant", "English (Canada)": "en-CA", "American English": "en-US", "Tagalog": "tl", "Filipino": "fil",
		"Northern Sami": "se", "francais canadien": "fr-CA", "ar_001": "ar-001", "粵語": "yue-Hant",
	} {
		rows := languageRows(query, "English")
		if len(rows) == 0 || rows[0].Code != code || rows[0].count != 1 {
			t.Errorf("search %q: %v", query, rows)
		}
	}
	if got := languageRows("zh-Hant-TW", ""); len(got) > 0 {
		t.Fatal(got)
	}
	if len(languageRows("english", "")) != 5 {
		t.Error("English variants hidden")
	}
	jp := languageRows("日本語", "")[0].languageOption
	if visibleNativeName(jp, func(r rune) bool { return r != '語' }) != "" {
		t.Error("incomplete font coverage")
	}
}

func TestLanguagePickerDrillDown(t *testing.T) {
	app := guiFixture(t)
	w := app.NewWindow("Test")
	defer w.Close()
	selected := ""
	content, search := languagePicker("ja", "ko", func(code string) { selected = code })
	w.SetContent(content)
	w.Show()
	list := widgets[*widget.List](content)[0]
	rows := languageRows("", "")
	for i, row := range rows {
		if row.groupName() == "English" {
			list.Select(i)
			break
		}
	}
	if list.Length() != 5 || selected != "" {
		t.Fatal("group should open options")
	}
	press(t, content, "All languages")
	if list.Length() != len(rows) {
		t.Fatal("back did not restore the list")
	}
	search.SetText("no such language")
	if list.Length() != 0 {
		t.Fatal("search retained stale rows")
	}
	search.SetText("eng")
	search.OnSubmitted(search.Text)
	if selected != "" {
		t.Fatal("ambiguous query selected", selected)
	}
	search.SetText("pt_BR")
	search.OnSubmitted(search.Text)
	if selected != "pt-BR" {
		t.Fatal(selected)
	}
	search.SetText("한국어")
	list.Select(0)
	if selected != "ko" {
		t.Fatal(selected)
	}
}

func pickLanguage(t *testing.T, p *settingsPanel, button, query string) {
	t.Helper()
	press(t, p.content, button)
	search, ok := p.window.Canvas().Focused().(*widget.Entry)
	if !ok {
		t.Fatal("language search did not get focus")
	}
	search.SetText(query)
	search.OnSubmitted(query)
}

func TestLanguageDraftAndSwap(t *testing.T) {
	app := guiFixture(t)
	prefs := app.Preferences()
	prefs.SetString("SourceLang", "en")
	prefs.SetString("TargetLang", "en_GB")
	a := newFocstApp(app.NewWindow("Test"))
	a.config.NamesMapping = map[string]string{"a": "b"}
	a.showSettingsWindow()
	p := a.panel
	defer p.window.Close()
	p.selectPage("Languages")
	press(t, p.content, "Swap languages")
	if p.flush() || !p.languageIncomplete {
		t.Fatal("accepted ambiguous target")
	}
	p.selectPage("Translation")
	a.saveConfig()
	if prefs.String("SourceLang") != "en" || prefs.String("TargetLang") != "en-GB" || a.config.NamesMapping["a"] != "b" {
		t.Fatal("draft replaced last valid pair or dictionary")
	}
	p.selectPage("Languages")
	pickLanguage(t, p, "English", "en_US")
	if !p.flush() || prefs.String("SourceLang") != "en-GB" || prefs.String("TargetLang") != "en-US" || len(a.config.NamesMapping) > 0 {
		t.Fatal(a.config)
	}
	if a.home.action.Text != "en-GB   →   en-US" {
		t.Fatal(a.home.action.Text)
	}
	pickLanguage(t, p, "English (United States)", "en-GB")
	if a.config.SourceLang != "en-US" || a.config.TargetLang != "en-GB" {
		t.Fatal("selecting the opposite side did not swap")
	}
	pickLanguage(t, p, "English (United States)", "日本語")
	if prefs.String("SourceLang") != "ja" {
		t.Fatal("native name selection")
	}
}

func TestLanguagePreferencesAndDictionaryDirection(t *testing.T) {
	app := guiFixture(t)
	prefs := app.Preferences()
	prefs.SetString("SourceLang", "IW")
	prefs.SetString("TargetLang", "zh")
	a := newFocstApp(app.NewWindow("Test"))
	if a.config.SourceLang != "he" || a.config.TargetLang != "zh-Hans" {
		t.Fatal(a.config)
	}
	path := filepath.Join(os.Getenv("HOME"), ".focst", "names", "legacy.json")
	data := []byte(`[{"iw":"A","zh":"B"}]`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	a.setDictionaryMeta("legacy", "iw", "zh")
	if m, err := a.loadDictionary("legacy"); err != nil || m["A"] != "B" {
		t.Fatal(m, err)
	}
	a.config.SourceLang, a.config.TargetLang = "zh-Hans", "he"
	if _, err := a.loadDictionary("legacy"); err == nil {
		t.Fatal("explicit reverse direction accepted")
	}
	prefs.SetString("LastDict", "legacy")
	prefs.SetString("TargetLang", "unavailable-code")
	a.loadConfig()
	a.saveConfig()
	if len(a.config.NamesMapping) != 0 || prefs.String("TargetLang") != "unavailable-code" || a.home.action.Text != "Choose languages" {
		t.Fatal(a.config)
	}
	a.showSettingsWindow()
	p := a.panel
	defer p.window.Close()
	p.selectPage("Languages")
	pickLanguage(t, p, "unavailable-code", "Korean")
	if prefs.String("TargetLang") != "ko" || prefs.String("SourceLang") != "he" {
		t.Fatal(a.config)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(data) {
		t.Fatal("changed dictionary file")
	}
}

func TestLanguageGuidance(t *testing.T) {
	for _, tc := range []struct{ src, dst, contains string }{
		{"ja", "ko", ""}, {"zh-Hans", "zh-Hant", "Convert"}, {"en", "en-GB", "Adapt"}, {"ar", "arz", "conventions"}, {"pt-BR", "pt", "specific target"}, {"missing", "ko", "source"}, {"ja", "missing", "target"},
	} {
		msg := pairGuidance(language.ByCode(tc.src), language.ByCode(tc.dst))
		if !strings.Contains(msg, tc.contains) || tc.contains == "" && msg != "" {
			t.Error(tc, msg)
		}
	}
}
