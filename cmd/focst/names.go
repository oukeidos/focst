package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/logger"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/names"
	"github.com/oukeidos/focst/internal/openai"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/prompt"
	"github.com/oukeidos/focst/internal/userconfig"
	"github.com/spf13/cobra"
)

type namesOptions struct {
	modeOptions
	service, searchEvidencePath string
	workType                    string
	title                       string
	year                        string
	sourceName                  string
	targetName                  string
	maxTokens                   int

	yes   bool
	debug bool
}

func newNamesCmd() *cobra.Command {
	opts := namesOptions{}
	cmd := &cobra.Command{
		Use:   "names [options] <output.json>",
		Short: "Extract names via external web search (OpenAI or OpenRouter)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.title == "" {
				_ = cmd.Usage()
				return fmt.Errorf("-title is required")
			}
			if len(args) < 1 {
				_ = cmd.Usage()
				return fmt.Errorf("output path is required")
			}
			return runNames(cmd, args, &opts)
		},
		SilenceUsage: true,
	}

	cmd.SetUsageTemplate(subcommandUsageTemplate)
	cmd.Flags().StringVar(&opts.workType, "type", "movie", "Type of work (movie, show, etc.)")
	cmd.Flags().StringVar(&opts.title, "title", "", "Title of the work")
	cmd.Flags().StringVar(&opts.year, "year", "", "Release year")
	cmd.Flags().StringVar(&opts.sourceName, "source", "Japanese", "Source language code or English name (see focst list)")
	cmd.Flags().StringVar(&opts.targetName, "target", "Korean", "Target language code or English name (see focst list)")
	cmd.Flags().IntVar(&opts.maxTokens, "max-tokens", 16384, "Max output tokens including reasoning")
	cmd.Flags().StringVar(&opts.service, "service", "openrouter", "External search service (openai or openrouter)")
	cmd.Flags().StringVar(&opts.searchEvidencePath, "search-evidence", "", "OpenRouter search calls and citations output file")
	addProviderFlags(cmd, &opts.modeOptions)
	cmd.Flags().BoolVarP(&opts.yes, "yes", "y", false, "Overwrite output file without asking")
	cmd.Flags().BoolVar(&opts.debug, "debug", false, "Enable debug logging")
	return cmd
}

func runNames(cmd *cobra.Command, args []string, opts *namesOptions) error {
	if err := resolveLanguages(&opts.sourceName, &opts.targetName, false); err != nil {
		return err
	}
	if opts.service != "openai" && opts.service != "openrouter" {
		return fmt.Errorf("choose --service openai or openrouter")
	}
	if opts.service == "openai" {
		for _, name := range []string{"model", "search-evidence", "openrouter-api-key", "openrouter-env-file", "openrouter-http-referer", "openrouter-app-title"} {
			if flagChanged(cmd, name) {
				return fmt.Errorf("--%s requires --service openrouter", name)
			}
		}
	}
	startTime := time.Now()
	outputPath := args[0]

	allowOverwrite := opts.yes
	if !allowOverwrite {
		if _, err := os.Stat(outputPath); err == nil {
			confirmed, err := prompt.DefaultConfirmer().ConfirmOverwrite(outputPath, allowOverwrite)
			if err != nil {
				return err
			}
			if !confirmed {
				fmt.Println("Aborted.")
				return nil
			}
			allowOverwrite = true
		}
	}
	originalOutputPath := outputPath
	pathChanged := false
	if !allowOverwrite {
		safePath, changed, err := files.SafePath(outputPath)
		if err != nil {
			return fmt.Errorf("failed to resolve output path: %w", err)
		}
		if changed {
			outputPath = safePath
			pathChanged = true
		}
	}
	if err := files.RejectSymlinkPath(outputPath); err != nil {
		return err
	}

	logLevel := logger.LevelInfo
	if opts.debug {
		logLevel = logger.LevelDebug
	}
	logger.Init(logLevel, nil)
	if pathChanged {
		logger.Warn("Output path adjusted to avoid overwrite", "original", originalOutputPath, "effective", outputPath)
	}

	maxTokensVal := opts.maxTokens
	if maxTokensVal < 1 || maxTokensVal > names.MaxOutputTokens {
		return fmt.Errorf("--max-tokens must be between 1 and %d", names.MaxOutputTokens)
	}
	logger.Info("Name extraction service", "provider", opts.service)

	sourceCode, targetCode := opts.sourceName, opts.targetName

	if opts.service == "openrouter" {
		saved, _, err := userconfig.LoadDefault()
		if err != nil {
			return err
		}
		cloud, err := resolveCloudSettings(cmd, &opts.modeOptions, true, saved)
		if err != nil {
			return err
		}
		if opts.searchEvidencePath != "" {
			evidencePath, _ := filepath.Abs(opts.searchEvidencePath)
			mappingPath, _ := filepath.Abs(outputPath)
			if evidencePath == mappingPath {
				return fmt.Errorf("search evidence and mapping output must use different paths")
			}
			if err := files.RejectSymlinkPath(opts.searchEvidencePath); err != nil {
				return err
			}
			if _, err := os.Stat(opts.searchEvidencePath); err == nil && !opts.yes {
				return fmt.Errorf("search evidence file already exists; choose another path or use --yes")
			}
		}

		if err := authorize(&cloud, &opts.modeOptions); err != nil {
			return err
		}
		client := pipeline.NewOpenRouterClient(cloud)
		extractor := names.NewRouterExtractor(client)

		logger.Info("Extracting character names", "title", opts.title, "type", opts.workType)
		ctx, stop := signalContext()
		defer stop()
		mappings, usage, err := extractor.Extract(ctx, opts.workType, opts.title, opts.year, maxTokensVal, sourceCode, targetCode)
		if err != nil {
			if ctx.Err() != nil {
				logger.Warn("Name extraction canceled", "error", err)
				return ctx.Err()
			}
			return err
		}

		if opts.searchEvidencePath != "" {
			evidence, err := json.MarshalIndent(extractor.Evidence, "", "  ")
			if err != nil {
				return err
			}
			if opts.yes {
				err = files.AtomicWrite(opts.searchEvidencePath, evidence, 0600)
			} else {
				err = files.AtomicWriteExclusive(opts.searchEvidencePath, evidence, 0600)
			}
			if err != nil {
				return fmt.Errorf("failed to save search evidence: %w", err)
			}
		}

		if err := saveNameMappings(outputPath, sourceCode, targetCode, mappings); err != nil {
			return err
		}
		fmt.Printf("Time: %s, tokens: %d, web searches: %d\n", time.Since(startTime), usage.TotalTokens, usage.WebSearchCalls)
		if usage.Cost != nil {
			fmt.Printf("Reported Cost: $%.8f\n", *usage.Cost)
		} else {
			fmt.Println("Cost: not reported by OpenRouter")
		}
		return nil
	}
	key, source, err := resolveAPIKey("openai", opts.allowEnv, opts.envOnly)
	if err != nil {
		return err
	}
	logger.Info("Using API Key", "service", "openai", "source", source)
	client := openai.NewClient(key, metadata.DefaultOpenAINamesModel)
	extractor := names.NewExtractor(client)

	logger.Info("Extracting character names", "title", opts.title, "type", opts.workType)
	ctx, stop := signalContext()
	defer stop()
	mappings, usage, err := extractor.Extract(ctx, opts.workType, opts.title, opts.year, maxTokensVal, sourceCode, targetCode)
	if err != nil {
		if ctx.Err() != nil {
			logger.Warn("Name extraction canceled", "error", err)
			return nil
		}
		return err
	}

	if err := saveNameMappings(outputPath, sourceCode, targetCode, mappings); err != nil {
		return err
	}
	fmt.Println("\n--- Execution Stats ---")
	fmt.Printf("Time: %s\n", time.Since(startTime))
	fmt.Printf("Token Usage: In=%d, Out=%d, Total=%d\n", usage.InputTokens, usage.OutputTokens, usage.TotalTokens)
	if usage.WebSearchCalls > 0 {
		fmt.Printf("Web Search Calls: %d\n", usage.WebSearchCalls)
	}

	cost := estimateOpenAICost(client.GetModelID(), usage)
	fmt.Printf("Estimated Cost: $%.5f\n", cost)
	return nil
}

func saveNameMappings(outputPath, sourceCode, targetCode string, mappings []names.CharacterMapping) error {
	data, err := names.EncodeMappings(mappings, sourceCode, targetCode)
	if err != nil {
		return err
	}

	if err := files.AtomicWrite(outputPath, data, 0600); err != nil {
		return err
	}

	logger.Info("Success", "count", len(mappings), "path", outputPath)

	return nil
}
