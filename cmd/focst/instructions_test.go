package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oukeidos/focst/internal/userconfig"
	"github.com/spf13/cobra"
)

func TestTranslationInstructionFlags(t *testing.T) {
	dir := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(k, dir)
	}
	path := filepath.Join(dir, "instructions.txt")
	if err := os.WriteFile(path, []byte("\uFEFF  존댓말\n名前\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := userconfig.LoadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Change("", "영화", "영화 대사"); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(true, "", "other"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
		fail bool
	}{
		{nil, "", false},
		{[]string{"--instructions", "  안녕\n世界  "}, "안녕\n世界", false},
		{[]string{"--instructions-file", path}, "존댓말\n名前", false},
		{[]string{"--instructions-preset", "영화"}, "영화 대사", false},
		{[]string{"--instructions-preset", "missing"}, "", true},
		{[]string{"--instructions-file", path + ".missing"}, "", true},
		{[]string{"--instructions", "\xff"}, "", true},
		{[]string{"--instructions", "test", "--instructions-preset", "영화"}, "", true},
	} {
		var o translateOptions
		c := &cobra.Command{Use: "translate"}
		addTranslateFlags(c, &o)
		if err := c.ParseFlags(tc.args); err != nil {
			t.Fatal(err)
		}
		err := c.ValidateFlagGroups()
		var got string
		if err == nil {
			got, err = o.resolveInstructions(c)
		}
		if got != tc.want || tc.fail != (err != nil) {
			t.Fatal(tc, got, err)
		}
	}
}
