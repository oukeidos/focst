package userconfig

import (
	"fmt"
	"strings"
	"unicode"
)

// CheckPresetName compares names only within the supplied store.
func CheckPresetName[T any](saved map[string]T, name, replacing string) error {
	if name == "" || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("enter a preset name")
	}
	for existing := range saved {
		if existing != replacing && strings.EqualFold(existing, name) {
			return fmt.Errorf("preset name already in use")
		}
	}
	return nil
}
