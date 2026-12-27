package pipeline

import (
	"context"
	"fmt"
	"time"

	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/logger"
)

func ensureLlamaServer(ctx context.Context, cfg Config, baseURL, model string) (llamaserver.ManagedServer, func(context.Context) error, error) {
	launch := cfg.LlamaServer
	launch.BaseURL = baseURL
	launch.ModelAlias = model
	manager := cfg.LlamaManager
	if manager == nil {
		manager = llamaserver.NewManager()
	}
	start := time.Now()
	server, cleanup, err := manager.Ensure(ctx, launch)
	if cfg.serverPreparation != nil {
		*cfg.serverPreparation = time.Since(start)
	}
	if err != nil {
		return llamaserver.ManagedServer{}, nil, fmt.Errorf("local LLM is not ready: %w", err)
	}
	if cleanup == nil {
		cleanup = func(context.Context) error { return nil }
	}
	return server, cleanup, nil
}

func cleanupLlamaServer(cleanup func(context.Context) error) {
	if cleanup == nil {
		return
	}
	if err := cleanup(context.Background()); err != nil {
		logger.Warn("Failed to clean up managed llama.cpp server", "error", err)
	}
}
