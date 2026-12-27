package main

import (
	"context"
	"errors"
	"fmt"

	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"

	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/logger"
)

var mainWindowSize = fyne.NewSize(346, 380)

type AppState int

const (
	StateIdle AppState = iota
	StateProcessing
	StateSuccess
	StateFailure
	StatePartialSuccess
	StateCanceled
)

type focstApp struct {
	appearance                      appearance
	window                          fyne.Window
	state                           AppState
	home                            *homeView
	keys                            map[string]string
	servers                         *llamaserver.Session
	serverBusy, closing, extracting bool
	workers                         sync.WaitGroup
	job                             *jobView
	settingsTabs                    *container.AppTabs

	currentSettingsWin fyne.Window
	pendingInput       string
	config             AppConfig

	cancelMu        sync.Mutex
	activeCancel    context.CancelFunc
	activeCancelID  uint64
	dictErrOnce     sync.Once
	panicNoticeOnce sync.Once
}

type fixedWidthEntry struct {
	widget.Entry
	width float32
}

func newFixedWidthEntry(width float32) *fixedWidthEntry {
	e := &fixedWidthEntry{width: width}
	e.ExtendBaseWidget(e)
	return e
}

func (e *fixedWidthEntry) MinSize() fyne.Size {
	size := e.Entry.MinSize()
	size.Width = e.width
	return size
}

func newFocstApp(w fyne.Window) *focstApp {
	a := &focstApp{window: w, keys: map[string]string{}, servers: llamaserver.NewSession(nil)}
	a.appearance = loadAppearance(fyne.CurrentApp().Preferences())
	if err := a.appearance.apply(); err != nil {
		logger.Warn("Failed to apply appearance", "error", err)
	}
	a.loadConfig()
	a.setupUI()

	return a
}

func (a *focstApp) setActiveCancel(cancel context.CancelFunc) uint64 {
	a.cancelMu.Lock()
	if a.activeCancel != nil {
		a.activeCancel()
	}
	a.activeCancel = cancel
	a.activeCancelID++
	id := a.activeCancelID
	a.cancelMu.Unlock()
	return id
}

func (a *focstApp) clearActiveCancel(id uint64) {
	a.cancelMu.Lock()
	if a.activeCancelID == id {
		a.activeCancel = nil
	}
	a.cancelMu.Unlock()
}

func (a *focstApp) cancelActive(reason string) {
	a.cancelMu.Lock()
	cancel := a.activeCancel
	a.activeCancel = nil
	a.cancelMu.Unlock()
	if cancel != nil {
		logger.Warn("Cancellation requested", "reason", reason)
		cancel()
	}
}

func (a *focstApp) showSettingsWindow() {
	if a.currentSettingsWin != nil {
		a.currentSettingsWin.RequestFocus()
		return
	}

	w := fyne.CurrentApp().NewWindow("Settings")
	a.currentSettingsWin = w
	w.SetOnClosed(func() {
		if a.serverBusy {
			a.cancelActive("settings closed")
		}
		a.pendingInput = ""
		a.currentSettingsWin = nil
		a.settingsTabs = nil
	})
	modelsTab := a.translationTab(w)
	keysTab, refreshKeys := a.keyTab(w)

	// --- 2. Languages Tab ---
	allLangs := language.GetSupportedLanguages()
	var langNames []string
	codeToName := make(map[string]string)
	nameToCode := make(map[string]string)
	for _, l := range allLangs {
		if l.ID == "zh" {
			continue // Skip redundant Chinese Simplified root
		}
		langNames = append(langNames, l.Name)
		codeToName[l.Code] = l.Name
		nameToCode[l.Name] = l.Code
	}
	refreshDictionaryOptions := func() {}

	srcSelect := newSearchableSelect(w, "Select Source Language", langNames, func(s string) {
		if nameToCode[s] == a.config.TargetLang {
			dialog.ShowError(fmt.Errorf("source and target languages cannot be the same"), w)
			return
		}
		a.config.SourceLang = nameToCode[s]
		a.saveConfig()
		refreshDictionaryOptions()
	})
	srcSelect.SetText(codeToName[a.config.SourceLang])

	tgtSelect := newSearchableSelect(w, "Select Target Language", langNames, func(s string) {
		selectedCode := nameToCode[s]
		if selectedCode == a.config.SourceLang {
			dialog.ShowError(fmt.Errorf("source and target languages cannot be the same"), w)
			return
		}
		a.config.TargetLang = selectedCode
		a.saveConfig()
		refreshDictionaryOptions()
	})
	tgtSelect.SetText(codeToName[a.config.TargetLang])

	langsTab := container.NewPadded(container.NewVBox(
		widget.NewLabelWithStyle("Language Settings", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewForm(
			widget.NewFormItem("Source Language", srcSelect),
			widget.NewFormItem("Target Language", tgtSelect),
		),
	))

	namesResultContainer := container.NewVBox()
	namesScroll := container.NewScroll(namesResultContainer)
	namesScroll.SetMinSize(fyne.NewSize(0, 150))

	refreshNamesResultUI := func() {
		namesResultContainer.Objects = nil
		for sKey, tVal := range a.config.NamesMapping {
			currS := sKey
			currT := tVal
			sEntry := widget.NewEntry()
			sEntry.SetText(currS)
			tEntry := widget.NewEntry()
			tEntry.SetText(currT)

			sEntry.OnChanged = func(newS string) {
				delete(a.config.NamesMapping, currS)
				currS = newS
				a.config.NamesMapping[newS] = tEntry.Text
			}
			tEntry.OnChanged = func(newT string) {
				a.config.NamesMapping[sEntry.Text] = newT
			}
			namesResultContainer.Add(container.NewGridWithColumns(2, sEntry, tEntry))
		}
		namesResultContainer.Refresh()
	}

	dictEntries := a.listDictionaryEntries(w)
	dictSelect := widget.NewSelect(nil, nil)
	dictFilterHint := widget.NewLabel("")
	showAllDictionaries := false
	selectedDictName := a.config.LastDict
	if selectedDictName == "" {
		selectedDictName = emptyDictionaryName
	}
	dictLabelToName := make(map[string]string)
	dictNameToLabel := make(map[string]string)
	buildDictionaryOptions := func() []string {
		filtered := a.filterDictionaryEntries(dictEntries, showAllDictionaries)
		options := make([]string, 0, len(filtered))
		dictLabelToName = make(map[string]string, len(filtered))
		dictNameToLabel = make(map[string]string, len(filtered))
		for _, entry := range filtered {
			label := entry.label()
			options = append(options, label)
			dictLabelToName[label] = entry.Name
			dictNameToLabel[entry.Name] = label
		}
		return options
	}
	setSelectedDictionary := func(name string) {
		mapping, err := a.loadDictionary(name)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		selectedDictName = name
		a.config.LastDict = name
		a.saveConfig()
		a.refreshIdle()
		a.config.NamesMapping = mapping
		refreshNamesResultUI()
	}

	var saveBtn *widget.Button
	updateOverwriteState := func() {
		if saveBtn == nil {
			return
		}
		if selectedDictName == "" || selectedDictName == emptyDictionaryName {
			saveBtn.Disable()
			return
		}
		saveBtn.Enable()
	}
	refreshDictionaryOptions = func() {
		dictEntries = a.listDictionaryEntries(w)
		dictSelect.Options = buildDictionaryOptions()

		noMatch := !showAllDictionaries && len(dictSelect.Options) == 1 && dictNameToLabel[emptyDictionaryName] != ""
		if noMatch {
			dictFilterHint.SetText("No dictionaries match current Source/Target. Enable 'Show all dictionaries' to view all.")
		} else {
			dictFilterHint.SetText("")
		}

		if _, ok := dictNameToLabel[selectedDictName]; !ok {
			if selectedDictName != emptyDictionaryName {
				setSelectedDictionary(emptyDictionaryName)
			}
			selectedDictName = emptyDictionaryName
		}

		label := dictNameToLabel[selectedDictName]
		if label == "" {
			label = dictNameToLabel[emptyDictionaryName]
		}
		dictSelect.SetSelected(label)
		dictSelect.Refresh()
		updateOverwriteState()
	}
	dictSelect.OnChanged = func(s string) {
		name, ok := dictLabelToName[s]
		if !ok || name == "" {
			name = emptyDictionaryName
		}
		if name == selectedDictName {
			updateOverwriteState()
			return
		}
		prevName := selectedDictName
		setSelectedDictionary(name)
		if selectedDictName != name {
			prevLabel := dictNameToLabel[prevName]
			if prevLabel == "" {
				prevLabel = dictNameToLabel[emptyDictionaryName]
			}
			if prevLabel != "" && dictSelect.Selected != prevLabel {
				dictSelect.SetSelected(prevLabel)
			}
		}
		updateOverwriteState()
	}
	showAllCheck := widget.NewCheck("Show all dictionaries", func(checked bool) {
		showAllDictionaries = checked
		refreshDictionaryOptions()
	})
	showAllCheck.SetChecked(false)
	refreshDictionaryOptions()

	deleteDictBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		sel := selectedDictName
		if sel == "" || sel == emptyDictionaryName {
			return
		}
		dialog.ShowConfirm("Delete Dictionary", "Are you sure you want to delete '"+sel+"'?", func(ok bool) {
			if ok {
				a.deleteDictionary(sel)
				a.clearDictionaryMeta(sel)
				setSelectedDictionary(emptyDictionaryName)
				refreshDictionaryOptions()
			}
		}, w)
	})

	workTitle := widget.NewEntry()
	workYear := widget.NewEntry()
	workType := widget.NewSelect([]string{"movie", "drama", "animation"}, nil)
	workType.SetSelected("movie")

	extractBtn := widget.NewButton("Run Name Extraction", nil)
	saveBtn = widget.NewButton("Overwrite Dictionary", nil)
	saveAsBtn := widget.NewButton("Save as New Dictionary", nil)
	updateOverwriteState()

	extractBtn.OnTapped = func() {
		if workTitle.Text == "" {
			dialog.ShowError(fmt.Errorf("please enter a title"), w)
			return
		}
		extractBtn.Disable()
		extractBtn.SetText("Extracting...")

		a.startNameExtraction(workType.Selected, workTitle.Text, workYear.Text, w, func(mapping map[string]string, err error) {
			extractBtn.Enable()
			extractBtn.SetText("Run Name Extraction")
			if err != nil {
				if errors.Is(err, errOpenAIKeyMissing) {
					return
				}
				dialog.ShowError(err, w)
				return
			}
			a.config.NamesMapping = mapping
			refreshNamesResultUI()
		})
	}

	saveAction := func(savePath string) {
		err := a.saveDictionary(savePath)
		if err != nil {
			dialog.ShowError(err, w)
		} else {
			dialog.ShowInformation("Saved", "Dictionary has been saved.", w)
			base := filepath.Base(savePath)
			name := strings.TrimSuffix(base, ".json")
			a.setDictionaryMeta(name, a.config.SourceLang, a.config.TargetLang)
			setSelectedDictionary(name)
			refreshDictionaryOptions()
		}
	}

	saveBtn.OnTapped = func() {
		if selectedDictName == "" || selectedDictName == emptyDictionaryName {
			dialog.ShowError(fmt.Errorf("no dictionary selected to overwrite"), w)
			return
		}
		home, _ := os.UserHomeDir()
		path := filepath.Join(home, ".focst", "names", selectedDictName+".json")
		dialog.ShowConfirm("Confirm Overwrite", "Overwrite the existing dictionary file?", func(ok bool) {
			if ok {
				saveAction(path)
			}
		}, w)
	}

	saveAsBtn.OnTapped = func() {
		home, _ := os.UserHomeDir()
		namesDir := filepath.Join(home, ".focst", "names")
		fd := dialog.NewFileSave(func(writer fyne.URIWriteCloser, err error) {
			if err != nil || writer == nil {
				return
			}
			defer writer.Close()

			savePath := writer.URI().Path()
			if filepath.Ext(savePath) == "" {
				savePath += ".json"
			}
			if !isPathWithinDir(savePath, namesDir) {
				dialog.ShowError(fmt.Errorf("save location must be inside %s", namesDir), w)
				return
			}
			saveAction(savePath)
		}, w)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
		fd.SetFileName("names.json")
		if uri := storage.NewFileURI(namesDir); uri != nil {
			if lister, err := storage.ListerForURI(uri); err == nil {
				fd.SetLocation(lister)
			}
		}
		fd.Show()
	}

	resultsHeader := widget.NewLabelWithStyle("Results / Manual Editing", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	resultsButtons := container.NewHBox(saveBtn, saveAsBtn)
	resultsArea := container.NewBorder(resultsHeader, resultsButtons, nil, nil, namesScroll)

	namesTop := container.NewVBox(
		widget.NewLabelWithStyle("Dictionary Management", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewHBox(
			widget.NewLabel("Load Existing:"),
			container.NewGridWrap(fyne.NewSize(200, 40), dictSelect),
			container.NewGridWrap(fyne.NewSize(40, 40), deleteDictBtn),
		),
		showAllCheck,
		dictFilterHint,
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Run New Extraction", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewForm(
			widget.NewFormItem("Media Title", workTitle),
			widget.NewFormItem("Year", workYear),
			widget.NewFormItem("Type", workType),
		),
		extractBtn,
		widget.NewSeparator(),
	)

	namesTab := container.NewPadded(container.NewBorder(namesTop, nil, nil, nil, resultsArea))

	// --- 5. Advanced Tab ---
	chunkEntry := newFixedWidthEntry(120)
	chunkEntry.SetText(strconv.Itoa(a.config.ChunkSize))
	chunkEntry.OnChanged = func(s string) {
		if v, err := strconv.Atoi(s); err == nil {
			if v < 1 {
				logger.Warn("Chunk size clamped", "requested", v, "effective", 1)
				v = 1
				if strconv.Itoa(v) != s {
					chunkEntry.SetText(strconv.Itoa(v))
				}
			}
			if v > maxChunkSizeGUI {
				logger.Warn("Chunk size clamped", "requested", v, "effective", maxChunkSizeGUI)
				v = maxChunkSizeGUI
				if strconv.Itoa(v) != s {
					chunkEntry.SetText(strconv.Itoa(v))
				}
			}
			a.config.ChunkSize = v
			a.saveConfig()
		}
	}

	contextEntry := newFixedWidthEntry(120)
	contextEntry.SetText(strconv.Itoa(a.config.ContextSize))
	contextEntry.OnChanged = func(s string) {
		if v, err := strconv.Atoi(s); err == nil {
			if v < 0 {
				logger.Warn("Context size clamped", "requested", v, "effective", 0)
				v = 0
				if strconv.Itoa(v) != s {
					contextEntry.SetText(strconv.Itoa(v))
				}
			}
			if v > maxContextSizeGUI {
				logger.Warn("Context size clamped", "requested", v, "effective", maxContextSizeGUI)
				v = maxContextSizeGUI
				if strconv.Itoa(v) != s {
					contextEntry.SetText(strconv.Itoa(v))
				}
			}
			a.config.ContextSize = v
			a.saveConfig()
		}
	}

	preprocessCheck := widget.NewCheck("Preprocessing", func(b bool) {
		a.config.NoPreprocess = !b
		a.saveConfig()
	})
	preprocessCheck.SetChecked(!a.config.NoPreprocess)

	langPreprocessCheck := widget.NewCheck("Lang-Specific Preprocess", func(b bool) {
		a.config.NoLangPreprocess = !b
		a.saveConfig()
	})
	langPreprocessCheck.SetChecked(!a.config.NoLangPreprocess)

	postprocessCheck := widget.NewCheck("Postprocessing", func(b bool) {
		a.config.NoPostprocess = !b
		a.saveConfig()
	})
	postprocessCheck.SetChecked(!a.config.NoPostprocess)

	langPostprocessCheck := widget.NewCheck("Lang-Specific Postprocess", func(b bool) {
		a.config.NoLangPostprocess = !b
		a.saveConfig()
	})
	langPostprocessCheck.SetChecked(!a.config.NoLangPostprocess)

	maxTokensEntry := newFixedWidthEntry(120)
	maxTokensEntry.SetText(strconv.Itoa(a.config.ExtractionMaxTokens))
	maxTokensEntry.OnChanged = func(s string) {
		if v, err := strconv.Atoi(s); err == nil {
			if v > maxExtractionTokens {
				logger.Warn("Extraction max tokens clamped", "requested", v, "effective", maxExtractionTokens)
				v = maxExtractionTokens
				if strconv.Itoa(v) != s {
					maxTokensEntry.SetText(strconv.Itoa(v))
				}
			}
			a.config.ExtractionMaxTokens = v
			a.saveConfig()
		}
	}

	resetBtn := widget.NewButtonWithIcon("Reset to Defaults", theme.HistoryIcon(), func() {
		a.config.ChunkSize = 100

		a.config.ContextSize = 5

		a.config.NoPreprocess = false
		a.config.NoPostprocess = false
		a.config.NoLangPreprocess = false
		a.config.NoLangPostprocess = false
		a.config.ExtractionMaxTokens = 16384

		// Update UI
		chunkEntry.SetText("100")

		contextEntry.SetText("5")

		preprocessCheck.SetChecked(true)
		langPreprocessCheck.SetChecked(true)
		postprocessCheck.SetChecked(true)
		langPostprocessCheck.SetChecked(true)
		maxTokensEntry.SetText("16384")

		a.saveConfig()
		dialog.ShowInformation("Reset", "Advanced settings have been reset to defaults.", w)
	})
	resetBtn.Resize(fyne.NewSize(220, 40))

	leftCol := container.NewVBox(
		widget.NewLabelWithStyle("Technical Parameters", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewForm(

			widget.NewFormItem("Chunk Size (1-200)", chunkEntry),
			widget.NewFormItem("Context Size (0-20)", contextEntry),
		),
		widget.NewSeparator(),
		widget.NewLabelWithStyle("Names Extraction", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewForm(
			widget.NewFormItem("Max Tokens (1-128000)", maxTokensEntry),
		),
	)

	rightCol := container.NewVBox(
		widget.NewLabelWithStyle("Processing Toggles", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),

		preprocessCheck,
		langPreprocessCheck,
		postprocessCheck,
		langPostprocessCheck,
	)

	advancedGrid := container.NewGridWithColumns(2, leftCol, rightCol)
	advancedTab := container.NewPadded(container.NewVBox(
		advancedGrid,
		container.NewCenter(container.NewPadded(container.NewHBox(layout.NewSpacer(), resetBtn, layout.NewSpacer()))),
	))

	// --- About Tab ---
	aboutTab := buildAboutTab(w)

	tabs := container.NewAppTabs(
		container.NewTabItemWithIcon("Translation", theme.GridIcon(), modelsTab),
		container.NewTabItemWithIcon("API keys", theme.StorageIcon(), keysTab),
		container.NewTabItemWithIcon("Languages", theme.SearchReplaceIcon(), langsTab),
		container.NewTabItemWithIcon("Names", theme.DocumentIcon(), namesTab),
		container.NewTabItemWithIcon("Advanced", theme.SettingsIcon(), container.NewVScroll(advancedTab)),
		container.NewTabItemWithIcon("Appearance", theme.ColorPaletteIcon(), a.appearanceTab(w)),
		container.NewTabItemWithIcon("About", theme.InfoIcon(), aboutTab),
	)
	tabs.SetTabLocation(container.TabLocationLeading)
	tabs.OnSelected = func(item *container.TabItem) {
		if item.Content == keysTab {
			refreshKeys()
		}
	}
	a.settingsTabs = tabs
	w.SetContent(tabs)
	w.Resize(fyne.NewSize(900, 660))
	w.CenterOnScreen()
	w.Show()
}

// newSearchableSelect creates a button that opens a searchable dialog for selection
func newSearchableSelect(w fyne.Window, title string, options []string, onSelected func(string)) *widget.Button {
	selectedLabel := "Select..."
	btn := widget.NewButton(selectedLabel, nil)

	btn.OnTapped = func() {
		searchEntry := widget.NewEntry()
		searchEntry.SetPlaceHolder("Search...")

		listItems := options
		list := widget.NewList(
			func() int { return len(listItems) },
			func() fyne.CanvasObject { return widget.NewLabel("") },
			func(id widget.ListItemID, obj fyne.CanvasObject) {
				obj.(*widget.Label).SetText(listItems[id])
			},
		)

		var d dialog.Dialog
		list.OnSelected = func(id widget.ListItemID) {
			onSelected(listItems[id])
			btn.SetText(listItems[id])
			d.Hide()
		}

		searchEntry.OnChanged = func(s string) {
			s = strings.ToLower(s)
			listItems = nil
			for _, opt := range options {
				if strings.Contains(strings.ToLower(opt), s) {
					listItems = append(listItems, opt)
				}
			}
			list.Refresh()
		}

		content := container.NewBorder(searchEntry, nil, nil, nil, container.NewStack(list))
		d = dialog.NewCustom(title, "Cancel", content, w)
		d.Resize(fyne.NewSize(400, 500))
		d.Show()

		// Auto-focus search entry
		w.Canvas().Focus(searchEntry)
	}

	return btn
}

func (a *focstApp) handleDropped(uri fyne.URI) {
	if a.busy() {
		return
	}

	path := uri.Path()
	ext := strings.ToLower(filepath.Ext(path))

	// Supported subtitle formats: .srt, .vtt, .ttml, .stl, .ssa, .ass
	if ext == ".srt" || ext == ".vtt" || ext == ".ttml" || ext == ".stl" || ext == ".ssa" || ext == ".ass" {
		a.startTranslation(path)
	} else if ext == ".json" {
		a.startRepair(path)
	} else {
		dialog.ShowError(fmt.Errorf("choose a subtitle or recovery file"), a.window)
	}
}

func (a *focstApp) showFilePicker() {
	// Create a separate window for the file picker to avoid being cramped in 200x200
	pickerWin := fyne.CurrentApp().NewWindow("Select File")
	pickerWin.Resize(fyne.NewSize(1000, 800))

	fd := dialog.NewFileOpen(func(reader fyne.URIReadCloser, err error) {
		defer pickerWin.Close()
		if err != nil || reader == nil {
			return
		}
		a.handleDropped(reader.URI())
		reader.Close()
	}, pickerWin)

	fd.SetFilter(storage.NewExtensionFileFilter([]string{".srt", ".vtt", ".ttml", ".stl", ".ssa", ".ass", ".json"}))
	fd.Resize(fyne.NewSize(1000, 800))
	pickerWin.Show()
	fd.Show()
}

func isPathWithinDir(path, dir string) bool {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." {
		return false
	}
	return true
}

func main() {
	// Initialize logger for debug/error tracing
	logger.Init(logger.LevelInfo, nil)
	defer func() {
		if r := recover(); r != nil {
			logger.Error("Unrecovered GUI panic", "scope", "main", "panic", fmt.Sprint(r))
			os.Exit(1)
		}
	}()

	myApp := app.NewWithID("com.focst.app")
	myApp.SetIcon(appIcon())

	w := myApp.NewWindow("focst")
	w.SetIcon(appIcon())
	w.SetMaster()
	w.Resize(mainWindowSize)
	w.SetFixedSize(true)
	w.CenterOnScreen()

	fa := newFocstApp(w)
	w.SetCloseIntercept(fa.shutdown)

	w.SetOnDropped(func(pos fyne.Position, uris []fyne.URI) {
		if len(uris) > 0 {
			fa.handleDropped(uris[0])
		}
	})

	w.ShowAndRun()
}
