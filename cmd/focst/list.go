package main

import (
	"fmt"
	"strings"

	"github.com/oukeidos/focst/internal/language"
	"github.com/spf13/cobra"
)

func newListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List supported languages",
		Run: func(cmd *cobra.Command, args []string) {
			langs := language.GetSupportedLanguages()
			fmt.Fprintln(cmd.OutOrStdout(), "Supported Languages:")
			for _, l := range langs {
				suffix := ""
				if aliases := l.Aliases(); len(aliases) > 0 {
					suffix = " (alias: " + strings.Join(aliases, ", ") + ")"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "  %-35s [%s]%s\n", l.Name, l.Code, suffix)
			}
		},
	}
	cmd.SetUsageTemplate(subcommandUsageTemplate)
	return cmd
}
