package llamaserver

import (
	"fmt"
	"strconv"
	"strings"
)

func BuildArgs(cfg LaunchConfig) ([]string, error) {
	cfg = Normalize(cfg)
	if cfg.ModelPath == "" {
		return nil, fmt.Errorf("model path is required")
	}
	if cfg.ModelAlias == "" {
		return nil, fmt.Errorf("model alias is required")
	}
	args := []string{
		"--model", cfg.ModelPath,
		"--alias", cfg.ModelAlias,
		"--host", cfg.Host,
		"--port", strconv.Itoa(cfg.Port),
		"--ctx-size", strconv.Itoa(cfg.CtxSize),
		"--parallel", strconv.Itoa(cfg.Parallel),
	}
	if cfg.LogFile != "" {
		args = append(args, "--log-file", cfg.LogFile)
	}
	if cfg.Threads > 0 {
		args = append(args, "--threads", strconv.Itoa(cfg.Threads))
	}
	if cfg.CacheRAM != "" {
		args = append(args, "--cache-ram", cfg.CacheRAM)
	}
	if cfg.GPUOnly {
		args = append(args, "--gpu-layers", "all", "--fit", "off", "--verbosity", "4")
	} else if cfg.GPULayers != "" {
		args = append(args, "--gpu-layers", cfg.GPULayers)
	}
	if cfg.Reasoning != "" {
		args = append(args, "--reasoning", cfg.Reasoning)
	}
	if cfg.FlashAttention != "" {
		args = append(args, "--flash-attn", cfg.FlashAttention)
	}
	if cfg.CacheType != "" {
		args = append(args, "--cache-type-k", cfg.CacheType, "--cache-type-v", cfg.CacheType)
	}
	if cfg.MTP {
		if cfg.MTPPath == "" {
			return nil, fmt.Errorf("MTP requires a draft model")
		}
		args = append(args, "--spec-type", "draft-mtp", "--spec-draft-model", cfg.MTPPath)
		if cfg.CacheType != "" {
			args = append(args, "--spec-draft-type-k", cfg.CacheType, "--spec-draft-type-v", cfg.CacheType)
		}
	}
	for _, extra := range cfg.ExtraArgs {
		flag, _, _ := strings.Cut(extra, "=")
		switch flag {
		case "--model", "-m", "--host", "--port", "--alias", "-a", "--log-file", "--api-key", "--api-key-file":
			return nil, fmt.Errorf("reserved server argument %s", flag)
		}
	}
	args = append(args, cfg.ExtraArgs...)
	return args, nil
}
