package main

import (
	"strings"
	"testing"

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/userconfig"
	"github.com/spf13/cobra"
)

func TestLlamaServerPort(t *testing.T) {
	t.Setenv(userconfig.EnvCtxSize, "")
	t.Setenv(userconfig.EnvParallel, "")
	for _, tc := range []struct {
		name string
		args []string
		port string
	}{
		{"external", nil, "9931"},
		{"start", []string{"--llama-server-mode", "start"}, "9931"},
		{"external override", []string{"--llama-base-url", "http://127.0.0.1:8080/v1"}, "8080"},
		{"start override", []string{"--llama-server-mode", "start", "--llama-port", "8080"}, "8080"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "translate"}
			var opts modeOptions
			addModeFlags(cmd, &opts)
			if err := cmd.ParseFlags(tc.args); err != nil {
				t.Fatal(err)
			}
			cfg, err := buildLlamaLaunchConfig(cmd, opts.llama, "test", opts.baseURL, userconfig.LocalConfig{})
			if err != nil {
				t.Fatal(err)
			}
			if want := "http://127.0.0.1:" + tc.port + "/v1"; cfg.BaseURL != want {
				t.Fatalf("endpoint = %q, want %q", cfg.BaseURL, want)
			}
			if cfg.Mode == llamaserver.ModeStart {
				cfg.ModelPath = "test.gguf"
				args, err := llamaserver.BuildArgs(cfg)
				if err != nil || !strings.Contains(strings.Join(args, " ")+" ", "--port "+tc.port+" ") {
					t.Fatalf("unexpected server arguments %v, err = %v", args, err)
				}
			}
		})
	}
}

func TestOverwriteFlag_AcceptsYesAndShorthand(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "root_shorthand", args: []string{"-y"}},
		{name: "root_long", args: []string{"--yes"}},
		{name: "names_shorthand", args: []string{"names", "-y"}},
		{name: "names_long", args: []string{"names", "--yes"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := executeCommand(t, tc.args...)
			if err == nil {
				t.Fatalf("expected command error from missing required args, got nil")
			}
			if strings.Contains(out, "unknown shorthand flag: 'y'") || strings.Contains(out, "unknown flag: --yes") {
				t.Fatalf("expected --yes/-y to be parsed, got output: %s", out)
			}
		})
	}
}

func TestOverwriteFlag_RejectsDeprecatedLongY(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "root_deprecated_long_y", args: []string{"--y"}},
		{name: "names_deprecated_long_y", args: []string{"names", "--y"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := executeCommand(t, tc.args...)
			if err == nil {
				t.Fatalf("expected unknown flag error for --y")
			}
			if !strings.Contains(out, "unknown flag: --y") {
				t.Fatalf("expected unknown flag: --y, got output: %s", out)
			}
		})
	}
}

func TestTranslateModelDefault(t *testing.T) {
	for _, tc := range []struct {
		name string
		cmd  *cobra.Command
	}{
		{name: "root", cmd: newRootCmd()},
		{name: "translate", cmd: newTranslateCmd()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flag := tc.cmd.Flags().Lookup("model")
			if flag == nil {
				t.Fatal("model flag not found")
			}
			if flag.DefValue != "openai/gpt-6.2-sol" {
				t.Fatalf("model default = %q, want %q", flag.DefValue, "openai/gpt-6.2-sol")
			}
		})
	}
}
