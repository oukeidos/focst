package llamaserver

import (
	"maps"
	"reflect"
	"testing"
)

func TestLocalPresetUpdates(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, dir)
	}
	p := DefaultProfile()
	p.Launch.Mode = ModeExternal
	store := Profiles{}
	if err := store.Change("", "First", p); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "  ", "First", "first", "x\ny", "gemma-31b"} {
		if err := store.Change("", name, p); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	stale := maps.Clone(store)
	if err := store.Change("", "Second", p); err != nil {
		t.Fatal(err)
	}
	if err := store.Change("First", "second", p); err == nil {
		t.Fatal("overwrote duplicate")
	}
	if err := stale.Change("First", "", p); err == nil {
		t.Fatal("accepted stale edit")
	}
	p.Concurrency = 0
	if err := store.Change("First", "First", p); err == nil {
		t.Fatal("accepted invalid config")
	}
	if got, err := LoadProfiles(); err != nil || !reflect.DeepEqual(got, store) || len(got) != 2 {
		t.Fatal(got, err)
	}
}
