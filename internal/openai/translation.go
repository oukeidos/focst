package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/translation"
)

// TranslationClient uses the Responses API without the tools used by name extraction.
type TranslationClient struct {
	client         *Client
	prompt, effort string
	maxTokens      int
}

func NewTranslationClient(apiKey, model, effort string, maxTokens int) *TranslationClient {
	client := NewClient(apiKey, model)
	client.httpClient = httpclient.ForTranslation()
	return &TranslationClient{client: client, effort: effort, maxTokens: maxTokens}
}

func (c *TranslationClient) SetSystemInstruction(prompt string) { c.prompt = prompt }

func (c *TranslationClient) Translate(ctx context.Context, data translation.RequestData) (*translation.ResponseData, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	out, err := c.completeJSON(ctx, c.prompt, string(raw), "subtitle_translation", translation.CloudSchema(), c.maxTokens)
	if err != nil {
		if out != nil {
			return &translation.ResponseData{Usage: out.Usage}, err
		}
		return nil, err
	}
	return translation.DecodeResponse(out.Content, out.Usage)
}

func (c *TranslationClient) CompleteJSONWithOptions(ctx context.Context, system, user string, schema map[string]any, opts translation.TextCompletionOptions) (*translation.TextCompletion, error) {
	return c.completeJSON(ctx, system, user, "subtitle_cleanup", schema, opts.MaxTokens)
}

func (c *TranslationClient) completeJSON(ctx context.Context, system, user, name string, schema map[string]any, limit int) (*translation.TextCompletion, error) {
	req := RequestData{
		Input: []InputItem{
			{Type: "message", Role: "system", Content: system},
			{Type: "message", Role: "user", Content: user},
		},
		Text:            &TextOptions{Format: &ResponseFormat{Type: "json_schema", Name: name, Strict: true, Schema: schema}},
		MaxOutputTokens: limit,
	}
	if c.effort != "" {
		req.Reasoning = &ReasoningOptions{Effort: c.effort}
	}
	resp, err := c.client.Generate(ctx, req)
	if err != nil {
		return nil, err
	}
	u := resp.Usage
	usage := translation.UsageMetadata{PromptTokenCount: u.InputTokens, CandidatesTokenCount: u.OutputTokens, TotalTokenCount: u.TotalTokens}
	if u.InputDetails != nil {
		usage.CachedTokenCount = u.InputDetails.CachedTokens
	}
	if u.OutputDetails != nil {
		usage.ReasoningTokenCount = u.OutputDetails.ReasoningTokens
	}
	usage.EstimatedUSD = usage.EstimateUSD("openai", c.client.GetModelID())
	invalid := func(msg string) (*translation.TextCompletion, error) {
		return &translation.TextCompletion{Usage: usage}, apperrors.Validation(fmt.Errorf("invalid OpenAI translation: %s", msg))
	}
	if resp.Status != "completed" || resp.IncompleteDetails != nil {
		reason := resp.Status
		if resp.IncompleteDetails != nil {
			reason += " " + resp.IncompleteDetails.Reason
		}
		return invalid("response status " + reason)
	}
	var text strings.Builder
	for _, item := range resp.Output {
		if item.Type != "message" || item.Role != "assistant" {
			continue
		}
		if item.Status != "" && item.Status != "completed" {
			return invalid("incomplete message")
		}
		for _, part := range item.Content {
			switch part.Type {
			case "refusal":
				return invalid("refusal")
			case "output_text":
				text.WriteString(part.Text)
			}
		}
	}
	return &translation.TextCompletion{Content: text.String(), Usage: usage}, nil
}
