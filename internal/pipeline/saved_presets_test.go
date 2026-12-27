package pipeline

import (
	"maps"
	"os"
	"testing"
)

func TestSavedPresetProtection(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(key, dir)
	}
	saved, err := LoadSavedPresets()
	if err != nil || len(saved) != 0 {
		t.Fatal(saved, err)
	}
	choice := CloudPresets()[0].Choice()
	if err := saved.Change("", "First", choice); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", " ", "Custom", "SOL", "GPT-6 Luna", "Helium", "first", "First"} {
		if err := saved.Change("", name, choice); err == nil {
			t.Fatalf("allowed reserved or duplicate name %q", name)
		}
	}
	stale := maps.Clone(saved)
	if err := saved.Change("", "Second", choice); err != nil {
		t.Fatal(err)
	}
	if err := stale.Change("First", "", choice); err == nil {
		t.Fatal("stale write accepted")
	}
	if err := saved.Change("First", "second", choice); err == nil {
		t.Fatal("rename overwrote another preset")
	}
	if err := saved.Change("First", "First", CloudChoice{}); err == nil {
		t.Fatal("invalid edit accepted")
	}
	if actual, err := LoadSavedPresets(); err != nil || !maps.Equal(saved, actual) || len(actual) != 2 {
		t.Fatal(actual, err)
	}
	path, err := savedPresetsPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saved.Change("", "Third", choice); err == nil {
		t.Fatal("replaced damaged preset file")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "broken" {
		t.Fatal(string(b), err)
	}
}
