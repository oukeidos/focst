package main

import (
	"errors"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/oukeidos/focst/internal/auth"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/zalando/go-keyring"
)

var providers = []string{pipeline.ProviderOpenRouter, pipeline.ProviderOpenAI, pipeline.ProviderGemini}

func providerName(service string) string {
	switch service {
	case pipeline.ProviderOpenRouter:
		return "OpenRouter"
	case pipeline.ProviderGemini:
		return "Google"
	case pipeline.ProviderOpenAI:
		return "OpenAI"
	case pipeline.ProviderLocal:
		return "Local"
	}
	return service
}

func (a *focstApp) serviceKey(service string) string {
	if service == pipeline.ProviderLocal {
		return ""
	}
	if key := a.keys[service]; key != "" {
		return key
	}
	key, _ := auth.GetKey(service, false)
	return key
}

func (a *focstApp) withKey(service, file string, start func(string)) {
	if service == pipeline.ProviderLocal {
		start("")
		return
	}
	if key := a.serviceKey(service); key != "" {
		start(key)
		return
	}
	entry := widget.NewPasswordEntry()
	entry.SetPlaceHolder(providerName(service) + " API key")
	save := widget.NewCheck("Save in keychain", nil)
	d := dialog.NewCustomConfirm(providerName(service)+" key", "Start", "Cancel", container.NewVBox(widget.NewLabel(shorten(file, 27)), entry, save), func(ok bool) {
		key := strings.TrimSpace(entry.Text)
		entry.SetText("")
		if !ok || a.busy() {
			return
		}
		if key == "" {
			dialog.ShowError(fmt.Errorf("enter a key for %s", providerName(service)), a.window)
			return
		}
		if save.Checked {
			if err := auth.SaveKey(service, key); err != nil {
				dialog.ShowError(err, a.window)
				return
			}
			delete(a.keys, service)
		} else {
			a.keys[service] = key
		}
		start(key)
	}, a.window)
	d.Show()
}

func (a *focstApp) keyTab(w fyne.Window) (fyne.CanvasObject, func()) {
	body := stack(12, bold("System keychain"))
	var refreshers []func()
	refresh := func() {
		for _, f := range refreshers {
			f()
		}
	}
	for _, svc := range providers {
		name := providerName(svc)
		status := widget.NewLabel("")
		edit := widget.NewButton("Add key", nil)
		del := smallButton("Delete", func() {
			dialog.ShowConfirm("Delete "+name+" key", "Remove this key from the keychain and this session?", func(ok bool) {
				if !ok {
					return
				}
				err := auth.DeleteKey(svc)
				if err != nil && !errors.Is(err, keyring.ErrNotFound) {
					dialog.ShowError(err, w)
					return
				}
				delete(a.keys, svc)
				refresh()
			}, w)
		})
		edit.OnTapped = func() {
			e := widget.NewPasswordEntry()
			e.SetPlaceHolder("New API key")
			dialog.ShowForm(name+" API key", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Key", e)}, func(ok bool) {
				key := strings.TrimSpace(e.Text)
				e.SetText("")
				if !ok {
					return
				}
				if key == "" {
					dialog.ShowError(fmt.Errorf("enter a key for %s", name), w)
					return
				}
				_, err := saveKeysToKeychain(map[string]string{svc: key}, auth.SaveKey)
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				delete(a.keys, svc)
				refresh()
			}, w)
		}
		refreshers = append(refreshers, func() {
			saved := auth.GetStatus(svc)
			session := a.keys[svc] != ""
			if session {
				status.SetText("In use for this session")
			} else if saved {
				status.SetText("Saved in keychain")
			} else {
				status.SetText("Not set")
			}
			if saved || session {
				edit.SetText("Replace")
				del.Show()
			} else {
				edit.SetText("Add key")
				del.Hide()
			}
		})
		body.Add(widget.NewSeparator())
		body.Add(container.NewBorder(nil, nil, stack(0, bold(name), status), container.NewCenter(container.NewHBox(del, edit))))
	}
	reset := widget.NewButton("Reset all keys", func() {
		dialog.ShowConfirm("Reset keys", "Delete all three service keys from the keychain and this session?", func(ok bool) {
			if !ok {
				return
			}
			err := resetKeysInKeychain(auth.DeleteKey)
			clear(a.keys)

			refresh()
			if err != nil {
				dialog.ShowError(err, w)
			}
		}, w)
	})
	body.Add(widget.NewSeparator())
	body.Add(caption("Keys are stored in the system keychain. Replacing a key also clears its session override."))
	return page("API keys", nil, container.NewVScroll(body), container.NewHBox(reset)), refresh
}

func saveKeysToKeychain(keys map[string]string, save func(string, string) error) (map[string]bool, error) {
	ok := map[string]bool{}
	var errs []error
	for _, svc := range []string{"gemini", "openai", "openrouter"} {
		v := strings.TrimSpace(keys[svc])
		if v == "" {
			continue
		}
		if err := save(svc, v); err != nil {
			label := providerName(svc)
			if svc == "gemini" {
				label = "Gemini"
			}
			errs = append(errs, fmt.Errorf("failed to save %s key: %w", label, err))
		} else {
			ok[svc] = true
		}
	}
	return ok, errors.Join(errs...)
}

func resetKeysInKeychain(del func(string) error) error {
	var errs []error
	for _, svc := range []string{"gemini", "openai", "openrouter"} {
		if err := del(svc); err != nil && !errors.Is(err, keyring.ErrNotFound) {
			label := providerName(svc)
			if svc == "gemini" {
				label = "Gemini"
			}
			errs = append(errs, fmt.Errorf("failed to delete %s key: %w", label, err))
		}
	}
	return errors.Join(errs...)
}
