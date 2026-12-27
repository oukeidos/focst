package userconfig

import (
	"os"
	"runtime"
	"testing"
)

func TestInstructionStorage(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(key, t.TempDir())
	}
	path, err := instructionsPath()
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadInstructions()
	if err != nil || s.Enabled || len(s.Names()) != 0 {
		t.Fatal(s, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("read wrote settings")
	}
	stale := s
	if err := s.Change("", "Drama", "a"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "FREE TEXT", "drama", "has\nnewline"} {
		if err := s.Change("", name, "b"); err == nil {
			t.Fatal(name)
		}
	}
	if err := stale.Update(true, "", "c"); err == nil || stale.Enabled {
		t.Fatal("stale draft overwrote presets")
	}
	if fi, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0600 {
		t.Fatal(fi, err)
	}
	if err := os.WriteFile(path, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadInstructions(); err == nil {
		t.Fatal("malformed file ignored")
	}
	if err := s.Change("Drama", "Other", "d"); err == nil || s.Selected != "Drama" {
		t.Fatal("overwrote malformed file")
	}
}
