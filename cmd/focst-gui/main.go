package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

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
	panel                           *settingsPanel

	currentSettingsWin fyne.Window
	pendingInput       string
	config             AppConfig

	cancelMu        sync.Mutex
	activeCancel    context.CancelFunc
	activeCancelID  uint64
	dictErrOnce     sync.Once
	panicNoticeOnce sync.Once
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
