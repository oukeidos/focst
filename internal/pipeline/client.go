package pipeline

import (
	"context"
	"fmt"

	"github.com/oukeidos/focst/internal/gemini"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/localllm"
	"github.com/oukeidos/focst/internal/openai"
	"github.com/oukeidos/focst/internal/openrouter"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/residue"
	"github.com/oukeidos/focst/internal/translation"
	"github.com/oukeidos/focst/internal/translator"
)

// NewOpenRouterClient applies the same authentication and request options to all product workflows.
func NewOpenRouterClient(cfg Config) *openrouter.Client {
	c := openrouter.NewClientWithOptions(cfg.BaseURL, cfg.Model, openrouter.ClientOptions{
		APIKey: cfg.APIKey, HTTPReferer: cfg.HTTPReferer, AppTitle: cfg.AppTitle,
		Reasoning: cfg.OpenRouterReasoningOptions(),
	})
	c.SetMaxTokens(cfg.MaxTokens)
	c.SetTranslationTimeout(cfg.TranslationTimeout)
	return c
}

func requestSettings(cfg Config) *recovery.RequestSettings {
	return &recovery.RequestSettings{
		PromptVersion: recovery.PromptVersion(cfg.Provider, cfg.PromptCPL),
		LocalProfile:  cfg.LlamaServer.Profile, LocalSettings: localSummary(cfg),
		GeminiThinkingLevel: cfg.GeminiThinkingLevel,
		Reasoning:           cfg.OpenRouterReasoningOptions(),
		SourceEcho:          cfg.RequireSourceEcho(),
		TranslationTimeout:  cfg.TranslationTimeout,
		RetryAttempts:       cfg.TranslationRetryAttempts,
		RetryBaseBackoff:    cfg.TranslationRetryBaseBackoff,
		RetryMaxBackoff:     cfg.TranslationRetryMaxBackoff,
		RetryJitter:         cfg.TranslationRetryJitter,
	}
}

// TextClient is shared by the two modes supporting glossary and residue passes.
type TextClient interface {
	translation.Translator
	translation.TextCompleter
	residue.JSONCompleter
}

func OpenTextClient(ctx context.Context, cfg Config) (TextClient, func(), error) {
	switch cfg.Provider {
	case ProviderOpenRouter:
		return NewOpenRouterClient(cfg), func() {}, nil
	case ProviderLocal:
		server, cleanup, err := ensureLlamaServer(ctx, cfg, cfg.BaseURL, cfg.Model)
		if err != nil {
			return nil, nil, err
		}
		client := localllm.NewClient(server.BaseURL, cfg.Model)
		client.SetMaxTokens(cfg.MaxTokens)
		client.SetTranslationTimeout(cfg.TranslationTimeout)
		return client, func() { cleanupLlamaServer(cleanup) }, nil
	default:
		return nil, nil, fmt.Errorf("this operation requires --mode openrouter or local")
	}
}

func openTranslator(ctx context.Context, cfg Config, src, tgt language.Language) (*translator.Translator, TextClient, func(), error) {
	var client translation.Translator
	var helpers TextClient
	closeClient := func() {}
	switch cfg.Provider {
	case ProviderGemini:
		g, err := gemini.NewClient(ctx, cfg.APIKey, cfg.Model, cfg.GeminiThinkingLevel)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to create Gemini client: %w", err)
		}
		g.SetMaxTokens(cfg.MaxTokens)
		client = g
		closeClient = func() { g.Close() }
	case ProviderOpenAI:
		client = openai.NewTranslationClient(cfg.APIKey, cfg.Model, cfg.ReasoningEffort, cfg.MaxTokens)
	default:
		var err error
		helpers, closeClient, err = OpenTextClient(ctx, cfg)
		if err != nil {
			return nil, nil, nil, err
		}
		client = helpers
	}
	tr, err := translator.NewTextTranslator(client, cfg.ChunkSize, cfg.ContextSize, cfg.Concurrency, src, tgt)
	if err != nil {
		closeClient()
		return nil, nil, nil, err
	}
	tr.SetSourceEchoRequired(cfg.RequireSourceEcho())
	tr.SetPromptCPL(cfg.PromptCPL)
	tr.SetRequestTimeout(cfg.TranslationTimeout)
	tr.SetRetryPolicy(translator.RetryPolicy{MaxAttempts: cfg.TranslationRetryAttempts, BaseBackoff: cfg.TranslationRetryBaseBackoff, MaxBackoff: cfg.TranslationRetryMaxBackoff, Jitter: cfg.TranslationRetryJitter})
	return tr, helpers, closeClient, nil
}
