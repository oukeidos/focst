package main

import (
	"encoding/json"
	"fmt"

	"github.com/oukeidos/focst/internal/userconfig"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	root := &cobra.Command{Use: "config", Short: "Manage CLI preferences separately from the GUI"}
	root.AddCommand(&cobra.Command{Use: "show", Short: "Show saved preferences and the effective translation mode", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		cfg, path, err := userconfig.LoadDefault()
		if err != nil {
			return err
		}
		mode, err := effectiveMode(cmd, "", cfg.Mode)
		if err != nil {
			return err
		}
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "File: %s\nEffective mode: %s\n%s\n", path, mode, data)
		return nil
	}})
	for _, unset := range []bool{false, true} {
		use, short, n := "set <key> <value>", "Save a preference", 2
		if unset {
			use, short, n = "unset <key>", "Restore a default", 1
		}
		var requested string
		sub := &cobra.Command{Use: use, Short: short, Long: short + ". Keys: mode, model. Gemini: thinking-level. OpenRouter: names-model, reasoning-effort. OpenAI: reasoning-effort. Local: llama-server-bin, model-path, ctx-size, parallel.", Args: cobra.ExactArgs(n), RunE: func(cmd *cobra.Command, args []string) error {
			cfg, path, err := userconfig.LoadDefault()
			if err != nil {
				return err
			}
			mode, err := effectiveMode(cmd, requested, cfg.Mode)
			if err != nil {
				return err
			}
			if args[0] == "mode" && flagChanged(cmd, "mode") {
				return fmt.Errorf("omit --mode when changing the default mode")
			}
			value := ""
			if !unset {
				value = args[1]
			}
			if err := cfg.Set(mode, args[0], value, unset); err != nil {
				return err
			}
			return userconfig.Save(path, cfg)
		}}
		sub.Flags().StringVar(&requested, "mode", "", "Apply a preference to this mode without switching the default")
		root.AddCommand(sub)
	}
	return root
}
