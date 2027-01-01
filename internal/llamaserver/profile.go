package llamaserver

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/localllm"
	"github.com/oukeidos/focst/internal/userconfig"
)

// Profiles are trusted, machine-local preferences. They are never loaded from recovery logs.
type Profile struct {
	Launch                 LaunchConfig
	Concurrency, MaxTokens int
	StayLoaded             bool
	Overrides              userconfig.TranslationOverrides `json:",omitzero"`
}

// Read the earlier local-only repair switch without rewriting a user's file.
// The next explicit save persists just the new representation.
func (p *Profile) UnmarshalJSON(data []byte) error {
	type plain Profile
	var stored struct {
		plain
		RepairResidue bool
	}
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}
	*p = Profile(stored.plain)
	if stored.RepairResidue && p.Overrides.Cleanup == "" {
		p.Overrides.Cleanup = userconfig.CleanupRepair
	}
	return nil
}

func DefaultProfile() Profile {
	return Profile{Launch: Normalize(LaunchConfig{Mode: ModeStart, ModelAlias: "local-model"}), Concurrency: 1, MaxTokens: localllm.DefaultMaxTokens}
}

func ValidateURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("use an HTTP(S) endpoint without credentials, query or fragment")
	}
	return nil
}

func (p Profile) Validate() error {
	if err := p.Overrides.Validate(); err != nil {
		return err
	}
	l := p.Launch
	if p.MaxTokens <= 0 || p.Concurrency < 1 || p.Concurrency > 20 || strings.TrimSpace(l.ModelAlias) == "" {
		return fmt.Errorf("enter a model ID, a positive output limit and 1–20 concurrent requests")
	}
	if l.Mode == ModeExternal {
		return ValidateURL(l.BaseURL)
	}
	if l.Mode != ModeStart || l.Port <= 0 || l.Port > 65535 || l.Parallel <= 0 || l.CtxSize <= 0 || l.LoadTimeout <= 0 {
		return fmt.Errorf("invalid server mode, port, context, slot count or load timeout")
	}
	if l.MTP && strings.TrimSpace(l.MTPPath) == "" {
		return fmt.Errorf("select the MTP draft GGUF or turn off MTP")
	}
	if err := l.ValidateCapacity(p.Concurrency, p.MaxTokens); err != nil {
		return err
	}
	_, err := BuildArgs(l)
	return err
}

func (l LaunchConfig) ValidateCapacity(concurrency, maxTokens int) error {
	if l.Mode != ModeStart {
		return nil
	}
	if l.Parallel <= 0 || l.CtxSize <= 0 {
		return fmt.Errorf("context and slot count must be positive")
	}
	if concurrency > l.Parallel {
		return fmt.Errorf("increase the number of server slots or reduce concurrency")
	}
	if maxTokens >= l.CtxSize/l.Parallel {
		return fmt.Errorf("the output limit must leave space for the prompt in each context slot")
	}
	return nil
}

type Profiles map[string]Profile

func (p Profiles) Names() []string { return slices.Sorted(maps.Keys(p)) }

func (p Profiles) CheckName(name, replacing string) error {
	return userconfig.CheckPresetName(p, name, replacing)
}

// Change replaces one preset only after validation and a successful write.
// A blank source creates a preset. A blank destination removes its settings.
func (p Profiles) Change(from, to string, value Profile) error {
	current, err := LoadProfiles()
	if err != nil {
		return err
	}
	if p == nil || !reflect.DeepEqual(current, p) {
		return fmt.Errorf("local presets changed on disk, reopen Settings")
	}
	if _, ok := p[from]; from != "" && !ok {
		return fmt.Errorf("unknown local preset %q", from)
	}
	if to != "" || from == "" {
		if err := p.CheckName(to, from); err != nil {
			return err
		}
		if err := value.Validate(); err != nil {
			return err
		}
		current[to] = value
	}
	if from != to {
		delete(current, from)
	}
	if err := SaveProfiles(current); err != nil {
		return err
	}
	delete(p, from)
	if to != "" {
		p[to] = value
	}
	return nil
}

func profilesPath() (string, error) {
	path, err := userconfig.DefaultPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "local-profiles.json"), nil
}

func LoadProfiles() (Profiles, error) {
	path, err := profilesPath()
	if err != nil {
		return nil, err
	}
	p := Profiles{}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &p); err != nil || p == nil {
		return nil, fmt.Errorf("invalid profile file %s", path)
	}
	return p, nil
}

func SaveProfiles(p Profiles) error {
	path, err := profilesPath()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return files.AtomicWrite(path, append(b, '\n'), 0600)
}
