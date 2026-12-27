package main

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/pipeline"
	"github.com/oukeidos/focst/internal/userconfig"
	"github.com/spf13/cobra"
)

type llamaServerOptions struct {
	profile, mtpPath                   string
	repairMaxTokens, repairConcurrency int
	mode                               string
	serverBin                          string
	modelPath                          string
	host                               string
	port                               int
	ctxSize                            int
	parallel                           int
	threads                            int
	cacheRAM                           string
	extraArgs                          []string
	keepAlive                          bool
	loadTimeout                        time.Duration
	logFile                            string
}

func addLlamaServerFlags(cmd *cobra.Command, opts *llamaServerOptions) {
	cmd.Flags().StringVar(&opts.profile, "local-preset", "", "Saved local preset or gemma-31b (alias: --local-profile)")
	cmd.Flags().StringVar(&opts.mtpPath, "mtp-path", "", "MTP draft model for a managed server")
	cmd.Flags().StringVar(&opts.mode, "llama-server-mode", string(llamaserver.ModeStart), "llama.cpp server mode: external or start")
	cmd.Flags().StringVar(&opts.serverBin, "llama-server-bin", "", "Path to llama-server executable for start mode")
	cmd.Flags().StringVar(&opts.modelPath, "model-path", "", "Path to GGUF model file for start mode")
	cmd.Flags().StringVar(&opts.host, "llama-host", llamaserver.DefaultHost, "Host for managed llama-server")
	cmd.Flags().IntVar(&opts.port, "llama-port", llamaserver.DefaultPort, "Port for managed llama-server")
	cmd.Flags().IntVar(&opts.ctxSize, "ctx-size", 0, "llama.cpp context size for start mode (default: config/env/16384)")
	cmd.Flags().IntVar(&opts.parallel, "parallel", 0, "llama.cpp parallel slots for start mode (default: config/env/1)")
	cmd.Flags().IntVar(&opts.threads, "threads", 0, "llama.cpp worker threads for start mode")
	cmd.Flags().StringVar(&opts.cacheRAM, "cache-ram", "", "llama.cpp prompt cache RAM setting for start mode")
	cmd.Flags().StringArrayVar(&opts.extraArgs, "llama-arg", nil, "Extra llama.cpp argument token for start mode; repeat for multiple tokens")
	cmd.Flags().BoolVar(&opts.keepAlive, "keep-llama-server", false, "Keep managed llama-server running after command completion")
	cmd.Flags().DurationVar(&opts.loadTimeout, "llama-load-timeout", llamaserver.DefaultLoadTimeout, "Timeout for managed llama-server startup")
	cmd.Flags().StringVar(&opts.logFile, "llama-log-file", "", "Path to managed llama-server log file")
}

func buildLlamaLaunchConfig(cmd *cobra.Command, opts llamaServerOptions, modelAlias, baseURL string, userCfg userconfig.LocalConfig) (llamaserver.LaunchConfig, error) {
	ctxSize, err := resolvePositiveIntOption(cmd, "ctx-size", opts.ctxSize, userconfig.EnvCtxSize, userCfg.CtxSize, llamaserver.DefaultCtxSize)
	if err != nil {
		return llamaserver.LaunchConfig{}, err
	}
	parallel, err := resolvePositiveIntOption(cmd, "parallel", opts.parallel, userconfig.EnvParallel, userCfg.Parallel, llamaserver.DefaultParallel)
	if err != nil {
		return llamaserver.LaunchConfig{}, err
	}
	extraArgs := opts.extraArgs
	if !flagChanged(cmd, "llama-arg") && len(userCfg.ExtraArgs) > 0 {
		extraArgs = append([]string(nil), userCfg.ExtraArgs...)
	}
	mode := llamaserver.Mode(opts.mode)
	if mode == "" {
		mode = llamaserver.ModeStart
	}
	if flagChanged(cmd, "llama-base-url") && !flagChanged(cmd, "llama-server-mode") {
		mode = llamaserver.ModeExternal
	}
	switch mode {
	case llamaserver.ModeStart:
		if flagChanged(cmd, "llama-base-url") {
			return llamaserver.LaunchConfig{}, fmt.Errorf("use --llama-host and --llama-port with --llama-server-mode start")
		}
		baseURL = llamaserver.BaseURL(opts.host, opts.port)
	case llamaserver.ModeExternal:
		if err := llamaserver.ValidateURL(baseURL); err != nil {
			return llamaserver.LaunchConfig{}, fmt.Errorf("--llama-base-url: %w", err)
		}
		if opts.mtpPath != "" {
			return llamaserver.LaunchConfig{}, fmt.Errorf("--mtp-path requires a managed server")
		}
	default:
		return llamaserver.LaunchConfig{}, fmt.Errorf("invalid --llama-server-mode %q", mode)
	}
	return llamaserver.LaunchConfig{
		Mode: mode, MTP: opts.mtpPath != "", MTPPath: opts.mtpPath,
		ServerBin:   opts.serverBin,
		ModelPath:   opts.modelPath,
		ModelAlias:  modelAlias,
		Host:        opts.host,
		Port:        opts.port,
		BaseURL:     baseURL,
		CtxSize:     ctxSize,
		Parallel:    parallel,
		Threads:     opts.threads,
		CacheRAM:    opts.cacheRAM,
		ExtraArgs:   extraArgs,
		LogFile:     opts.logFile,
		LoadTimeout: opts.loadTimeout,
		KeepAlive:   opts.keepAlive,
	}, nil
}

func resolvePositiveIntOption(cmd *cobra.Command, flagName string, flagValue int, envName string, configValue int, defaultValue int) (int, error) {
	if flagChanged(cmd, flagName) {
		if flagValue <= 0 {
			return 0, fmt.Errorf("--%s must be a positive integer", flagName)
		}
		return flagValue, nil
	}
	if value := os.Getenv(envName); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%s must be a positive integer, got %q", envName, value)
		}
		return n, nil
	}
	if configValue > 0 {
		return configValue, nil
	}
	return defaultValue, nil
}

// Named profiles are shared by both front ends. Explicit options win over the profile.
func profileSettings(cmd *cobra.Command, o *modeOptions) (pipeline.Config, error) {
	var cfg pipeline.Config
	f := o.llama
	p := llamaserver.Gemma31B()
	if f.profile != "gemma-31b" {
		profiles, err := llamaserver.LoadProfiles()
		if err != nil {
			return cfg, err
		}
		var ok bool
		p, ok = profiles[f.profile]
		if !ok {
			return cfg, fmt.Errorf("unknown local preset %q", f.profile)
		}
	}
	l := &p.Launch
	l.Profile = f.profile
	if flagChanged(cmd, "model") {
		l.ModelAlias = o.modelName
	}
	if flagChanged(cmd, "llama-server-mode") {
		l.Mode = llamaserver.Mode(f.mode)
	}
	if flagChanged(cmd, "llama-base-url") {
		if flagChanged(cmd, "llama-server-mode") && l.Mode != llamaserver.ModeExternal {
			return cfg, fmt.Errorf("--llama-base-url requires external mode")
		}
		l.Mode = llamaserver.ModeExternal
		l.BaseURL = o.baseURL
	}
	if l.Mode == llamaserver.ModeExternal && f.mtpPath != "" {
		return cfg, fmt.Errorf("--mtp-path requires a managed server")
	}
	if flagChanged(cmd, "llama-server-bin") {
		l.ServerBin = f.serverBin
	}
	if flagChanged(cmd, "model-path") {
		l.ModelPath = f.modelPath
	}
	if flagChanged(cmd, "mtp-path") {
		l.MTPPath = f.mtpPath
		l.MTP = f.mtpPath != ""
	}
	if flagChanged(cmd, "llama-host") {
		l.Host = f.host
	}
	if flagChanged(cmd, "llama-port") {
		l.Port = f.port
	}
	if flagChanged(cmd, "ctx-size") {
		l.CtxSize = f.ctxSize
	}
	if flagChanged(cmd, "parallel") {
		l.Parallel = f.parallel
	}
	if flagChanged(cmd, "threads") {
		l.Threads = f.threads
	}
	if flagChanged(cmd, "cache-ram") {
		l.CacheRAM = f.cacheRAM
	}
	if flagChanged(cmd, "llama-arg") {
		l.ExtraArgs = f.extraArgs
	}
	if flagChanged(cmd, "llama-load-timeout") {
		l.LoadTimeout = f.loadTimeout
	}
	if flagChanged(cmd, "llama-log-file") {
		l.LogFile = f.logFile
	}
	if l.Mode == llamaserver.ModeStart {
		l.BaseURL = llamaserver.BaseURL(l.Host, l.Port)
	}
	if f.repairMaxTokens > 0 {
		p.MaxTokens = f.repairMaxTokens
		p.Concurrency = f.repairConcurrency
	} else if flagChanged(cmd, "max-tokens") {
		p.MaxTokens, _ = cmd.Flags().GetInt("max-tokens")
	}
	if flagChanged(cmd, "concurrency") {
		p.Concurrency, _ = cmd.Flags().GetInt("concurrency")
	}
	l.KeepAlive = f.keepAlive
	if err := p.Validate(); err != nil {
		return cfg, err
	}
	return pipeline.Config{Provider: pipeline.ProviderLocal, Model: l.ModelAlias, BaseURL: l.BaseURL, LlamaServer: *l, MaxTokens: p.MaxTokens, Concurrency: p.Concurrency}, nil
}
