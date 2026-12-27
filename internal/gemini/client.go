package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/translation"
	"google.golang.org/genai"
)

// Client handles communication with the Gemini API.
type Client struct {
	client        *genai.Client
	model         string
	thinkingLevel genai.ThinkingLevel
	config        genai.GenerateContentConfig
}

// NewClient creates a new Gemini client.
func NewClient(ctx context.Context, apiKey, modelName, thinkingLevel string) (*Client, error) {
	if err := metadata.ValidateGeminiThinkingLevel(modelName, thinkingLevel); err != nil {
		return nil, err
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     apiKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: httpclient.ForTranslation(),
		// The translator owns retries and rate-limit backoff.
		HTTPOptions: genai.HTTPOptions{RetryOptions: &genai.HTTPRetryOptions{Attempts: genai.Ptr(int32(1))}},
	})
	if err != nil {
		return nil, err
	}

	return &Client{
		client: client,
		model:  modelName,
		// The REST API also accepts XHIGH, which this SDK version doesn't name yet.
		thinkingLevel: genai.ThinkingLevel(strings.ToUpper(thinkingLevel)),
		config:        genai.GenerateContentConfig{ResponseMIMEType: "application/json"},
	}, nil
}

// Close preserves the caller lifecycle; the GenAI SDK has no close operation.
func (c *Client) Close() error {
	return nil
}

// SetSystemInstruction sets the system prompt for the model.
func (c *Client) SetSystemInstruction(prompt string) {
	c.config.SystemInstruction = &genai.Content{
		Parts: []*genai.Part{{Text: prompt}},
	}
}

var _ translation.Translator = (*Client)(nil)

func (c *Client) SetMaxTokens(n int) { c.config.MaxOutputTokens = int32(n) }

// Translate sends a request to Gemini and returns the translated data.
func (c *Client) Translate(ctx context.Context, request translation.RequestData) (*translation.ResponseData, error) {
	requestJSON, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// The SDK fills defaults in place; each worker needs its own config/content.
	config := c.config
	if request.Glossary != "" {
		var base string
		if config.SystemInstruction != nil && len(config.SystemInstruction.Parts) > 0 {
			base = config.SystemInstruction.Parts[0].Text
		}
		config.SystemInstruction = &genai.Content{Parts: []*genai.Part{{Text: base + request.Glossary}}}
	}
	config.ResponseJsonSchema = translation.CloudSchema()
	out, err := c.complete(ctx, string(requestJSON), config)
	if err != nil {
		if out != nil {
			return &translation.ResponseData{Usage: out.Usage}, err
		}
		return nil, err
	}
	return translation.DecodeResponse(out.Content, out.Usage)
}

func (c *Client) CompleteText(ctx context.Context, system, user string, limit int) (*translation.TextCompletion, error) {
	return c.complete(ctx, user, genai.GenerateContentConfig{
		SystemInstruction: &genai.Content{Parts: []*genai.Part{{Text: system}}},
		MaxOutputTokens:   int32(limit),
	})
}

func (c *Client) CompleteJSONWithOptions(ctx context.Context, system, user string, schema map[string]any, opts translation.TextCompletionOptions) (*translation.TextCompletion, error) {
	config := c.config
	config.SystemInstruction = &genai.Content{Parts: []*genai.Part{{Text: system}}}
	config.ResponseJsonSchema = schema
	config.MaxOutputTokens = int32(opts.MaxTokens)
	return c.complete(ctx, user, config)
}

func (c *Client) complete(ctx context.Context, user string, config genai.GenerateContentConfig) (*translation.TextCompletion, error) {
	if c.thinkingLevel != "" {
		config.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: c.thinkingLevel}
	}
	if config.SystemInstruction != nil {
		instruction := *config.SystemInstruction
		config.SystemInstruction = &instruction
	}
	resp, err := c.client.Models.GenerateContent(ctx, c.model, genai.Text(user), &config)
	if err != nil {
		return nil, classifyGeminiError(err)
	}

	usage := translation.UsageMetadata{}
	if resp == nil {
		return nil, apperrors.Validation(fmt.Errorf("no response received from Gemini"))
	}
	if u := resp.UsageMetadata; u != nil {
		usage.PromptTokenCount = int(u.PromptTokenCount)
		usage.CandidatesTokenCount = int(u.CandidatesTokenCount)
		usage.ReasoningTokenCount = int(u.ThoughtsTokenCount)
		usage.CachedTokenCount = int(u.CachedContentTokenCount)
		usage.TotalTokenCount = int(u.TotalTokenCount)
	}
	usage.EstimatedUSD = usage.EstimateUSD("gemini", c.model)
	text, err := extractResponseText(resp)
	if err != nil {
		return &translation.TextCompletion{Usage: usage}, apperrors.Validation(err)
	}
	return &translation.TextCompletion{Content: text, Usage: usage}, nil
}

func extractResponseText(resp *genai.GenerateContentResponse) (string, error) {
	if resp == nil {
		return "", fmt.Errorf("no response received from Gemini")
	}
	if len(resp.Candidates) == 0 {
		return "", fmt.Errorf("no candidates returned from Gemini")
	}
	for _, candidate := range resp.Candidates {
		if candidate == nil || candidate.Content == nil || len(candidate.Content.Parts) == 0 {
			continue
		}
		if reason := candidate.FinishReason; reason != "" && reason != genai.FinishReasonStop {
			return "", fmt.Errorf("incomplete Gemini response (%s)", reason)
		}
		var combined string
		for _, part := range candidate.Content.Parts {
			if part == nil || part.Thought {
				continue
			}
			combined += part.Text
		}
		if combined != "" {
			return combined, nil
		}
	}
	return "", fmt.Errorf("no text parts found in Gemini response")
}
