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

// TextClient also supports plain text glossary extraction.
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

// SubtitleClient handles both translation and targeted cleanup on the same provider.
type SubtitleClient interface {
	translation.Translator
	residue.JSONCompleter
}

func OpenSubtitleClient(ctx context.Context, cfg Config) (SubtitleClient, func(), error) {
	if err := cfg.validateModel(); err != nil {
		return nil, nil, err
	}
	switch cfg.Provider {
	case ProviderGemini:
		g, err := gemini.NewClient(ctx, cfg.APIKey, cfg.Model, cfg.GeminiThinkingLevel)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create Gemini client: %w", err)
		}
		g.SetMaxTokens(cfg.MaxTokens)
		return g, func() { g.Close() }, nil
	case ProviderOpenAI:
		return openai.NewTranslationClient(cfg.APIKey, cfg.Model, cfg.ReasoningEffort, cfg.MaxTokens), func() {}, nil
	default:
		return OpenTextClient(ctx, cfg)
	}
}

func openTranslator(ctx context.Context, cfg Config, src, tgt language.Language) (*translator.Translator, SubtitleClient, func(), error) {
	client, closeClient, err := OpenSubtitleClient(ctx, cfg)
	if err != nil {
		return nil, nil, nil, err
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
	return tr, client, closeClient, nil
}
