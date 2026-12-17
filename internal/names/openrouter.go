package names

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/openrouter"
)

type Client interface {
	Generate(context.Context, openrouter.RequestData) (*openrouter.ResponseData, error)
}

type SearchEvidence struct {
	ResponseID string                  `json:"response_id"`
	Calls      []openrouter.OutputItem `json:"search_calls"`
	Citations  []openrouter.Annotation `json:"citations,omitempty"`
}

type RouterExtractor struct {
	Evidence SearchEvidence
	client   Client
}

func NewRouterExtractor(client Client) *RouterExtractor {
	return &RouterExtractor{client: client}
}

func (e *RouterExtractor) Extract(ctx context.Context, workType, title, year string, maxTokens int, sourceCode, targetCode string) ([]CharacterMapping, openrouter.Usage, error) {
	sourceLang, ok := language.GetLanguage(sourceCode)
	if !ok {
		return nil, openrouter.Usage{}, fmt.Errorf("unsupported source language: %s", sourceCode)
	}
	targetLang, ok := language.GetLanguage(targetCode)
	if !ok {
		return nil, openrouter.Usage{}, fmt.Errorf("unsupported target language: %s", targetCode)
	}
	sourceKey := sourceLang.Code
	targetKey := targetLang.Code

	prompt := fmt.Sprintf("Search for the %s %s titled \"%s\" released in %s. \n"+`Extract a list of major characters. For each character, provide their name in %s and its standard %s transliteration.
IMPORTANT: Return ONLY the name itself. Do NOT include any URLs, source links, brackets, or explanations.`,
		sourceLang.Name, workType, title, year, sourceLang.Name, targetLang.Name)

	if maxTokens <= 0 {
		maxTokens = 16384 // Default to 16k if not specified
	}

	req := openrouter.RequestData{
		Input: []openrouter.InputItem{
			{
				Type:    "message",
				Role:    "user",
				Content: prompt,
			},
		},
		Tools: []openrouter.Tool{
			{Type: "openrouter:web_search", Parameters: map[string]string{"engine": "native"}},
		},
		ToolChoice: "required", // Force tool use as requested
		Reasoning: &openrouter.ResponsesReasoningOptions{
			Effort: "medium",
		},
		Text: &openrouter.TextOptions{
			Format: &openrouter.ResponseFormat{
				Type:   "json_schema",
				Name:   "character_extraction",
				Strict: true,
				Schema: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"characters": map[string]interface{}{
							"type": "array",
							"items": map[string]interface{}{
								"type": "object",
								"properties": map[string]interface{}{
									sourceKey: map[string]interface{}{
										"type":        "string",
										"description": "The name of the character in the source language. MUST contain ONLY the name, no URLs or comments.",
									},
									targetKey: map[string]interface{}{
										"type":        "string",
										"description": "Standard transliteration of the name. ONLY the name.",
									},
								},
								"required":             []string{sourceKey, targetKey},
								"additionalProperties": false,
							},
						},
					},
					"required":             []string{"characters"},
					"additionalProperties": false,
				},
			},
		},
		MaxOutputTokens: maxTokens,
	}

	e.Evidence = SearchEvidence{}
	resp, err := e.client.Generate(ctx, req)
	if err != nil {
		return nil, openrouter.Usage{}, err
	}

	if resp.Status == "incomplete" {
		reason := "unknown"
		if resp.IncompleteDetails != nil {
			reason = resp.IncompleteDetails.Reason
		}
		return nil, resp.Usage, fmt.Errorf("API response is incomplete (reason: %s). Try increasing --max-tokens.", reason)
	}

	if resp.Status != "completed" {
		return nil, resp.Usage, fmt.Errorf("names response did not complete: %s", resp.Status)
	}
	e.Evidence.ResponseID = resp.ID
	searched := false
	for _, item := range resp.Output {
		if item.Type == "web_search_call" && item.Status == "completed" {
			searched = true
			e.Evidence.Calls = append(e.Evidence.Calls, item)
		}
	}
	if !searched {
		return nil, resp.Usage, fmt.Errorf("names requires completed web search evidence; refusing an unsearched answer")
	}
	if len(resp.Output) == 0 {
		return nil, resp.Usage, fmt.Errorf("no output from API")
	}

	// Find assistant's message text
	var content string
	for _, item := range resp.Output {
		if item.Type == "message" && item.Role == "assistant" {
			for _, c := range item.Content {
				// Responses API uses "output_text" for the assistant's response content
				if c.Type == "output_text" {
					content = c.Text
					e.Evidence.Citations = append(e.Evidence.Citations, c.Annotations...)
					break
				}
			}
		}
		if content != "" {
			break
		}
	}

	if content == "" {
		return nil, resp.Usage, fmt.Errorf("no assistant text message found in output")
	}

	var raw struct {
		Characters []map[string]string `json:"characters"`
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return nil, resp.Usage, fmt.Errorf("failed to parse character mapping: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, resp.Usage, fmt.Errorf("extra data in character mapping response")
	}
	if len(raw.Characters) == 0 {
		return nil, resp.Usage, fmt.Errorf("empty character list")
	}
	result := ExtractionResult{
		Characters: make([]CharacterMapping, 0, len(raw.Characters)),
	}

	for _, entry := range raw.Characters {
		srcVal, ok := entry[sourceKey]
		if !ok {
			return nil, resp.Usage, fmt.Errorf("missing source field %q in response", sourceKey)
		}
		tgtVal, ok := entry[targetKey]
		if !ok {
			return nil, resp.Usage, fmt.Errorf("missing target field %q in response", targetKey)
		}
		if len(entry) != 2 || cleanName(srcVal) == "" || cleanName(tgtVal) == "" {
			return nil, resp.Usage, fmt.Errorf("invalid character mapping fields")
		}
		result.Characters = append(result.Characters, CharacterMapping{
			Source: cleanName(srcVal),
			Target: cleanName(tgtVal),
		})
	}

	return result.Characters, resp.Usage, nil
}
