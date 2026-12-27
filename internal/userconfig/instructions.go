package userconfig

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/oukeidos/focst/internal/files"
)

// InstructionSettings keeps the GUI's unnamed draft independent of named
// presets. CLI callers explicitly choose a preset and ignore the GUI switch.
type InstructionSettings struct {
	Enabled  bool              `json:"enabled"`
	Selected string            `json:"selected,omitempty"`
	Draft    string            `json:"draft,omitempty"`
	Presets  map[string]string `json:"presets"`
	revision [32]byte
}

func instructionsPath() (string, error) {
	path, err := DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "instructions.json"), nil
}

func LoadInstructions() (InstructionSettings, error) {
	s := InstructionSettings{Presets: make(map[string]string)}
	path, err := instructionsPath()
	if err != nil {
		return s, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if !utf8.Valid(data) || json.Unmarshal(data, &s) != nil || s.Presets == nil {
		return InstructionSettings{}, fmt.Errorf("invalid instruction settings in %s", path)
	}
	for name := range s.Presets {
		if err := s.CheckName(name, name); err != nil {
			return InstructionSettings{}, err
		}
	}
	if _, ok := s.Presets[s.Selected]; s.Selected != "" && !ok {
		return InstructionSettings{}, fmt.Errorf("selected instruction preset is missing")
	}
	s.revision = sha256.Sum256(data)
	return s, nil
}

func (s InstructionSettings) Names() []string { return slices.Sorted(maps.Keys(s.Presets)) }
func (s InstructionSettings) CheckName(name, replacing string) error {
	if strings.EqualFold(name, "Free text") {
		return fmt.Errorf("reserved preset name")
	}
	return CheckPresetName(s.Presets, name, replacing)
}
func (s InstructionSettings) Text() string {
	if s.Selected == "" {
		return s.Draft
	}
	return s.Presets[s.Selected]
}
func (s InstructionSettings) Active() string {
	if !s.Enabled {
		return ""
	}
	return strings.TrimSpace(s.Text())
}

// Change implements the shared GUI preset menu. Deleting a preset must
// never activate another preset or send a previously parked draft.
func (s *InstructionSettings) Change(from, to, value string) error {
	if _, ok := s.Presets[from]; from != "" && !ok {
		return fmt.Errorf("unknown instruction preset %q", from)
	}
	next := *s
	next.Presets = maps.Clone(s.Presets)
	if to != "" || from == "" {
		if err := s.CheckName(to, from); err != nil {
			return err
		}
		next.Presets[to] = value
	} else {
		next.Enabled = false
	}
	if from != to {
		delete(next.Presets, from)
	}
	next.Selected = to
	return s.save(next)
}

func (s *InstructionSettings) Update(enabled bool, name, text string) error {
	if name == s.Selected && enabled == s.Enabled && text == s.Text() {
		return nil
	}
	next := *s
	next.Enabled, next.Selected = enabled, name
	if name == "" {
		next.Draft = text
	} else {
		if _, ok := s.Presets[name]; !ok {
			return fmt.Errorf("unknown instruction preset %q", name)
		}
		next.Presets = maps.Clone(s.Presets)
		next.Presets[name] = text
	}
	return s.save(next)
}

func (s *InstructionSettings) save(next InstructionSettings) error {
	current, err := LoadInstructions()
	if err != nil {
		return err
	}
	if current.revision != s.revision {
		return fmt.Errorf("instruction settings changed on disk, restart FoCST before editing")
	}
	path, err := instructionsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := files.AtomicWrite(path, data, 0600); err != nil {
		return err
	}
	next.revision = sha256.Sum256(data)
	*s = next
	return nil
}
