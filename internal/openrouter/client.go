package openrouter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

const (
	DefaultBaseURL          = "https://openrouter.ai/api/v1"
	DefaultModel            = "openai/gpt-5.6-sol"
	DefaultMaxTokens        = 8192
	DefaultPlannerMaxTokens = 192
	// DefaultTranslationTimeout disables per-request timeout for long model responses.
	DefaultTranslationTimeout time.Duration = 0

	OpenRouterBaseURL        = "https://openrouter.ai/api/v1"
	EnvOpenRouterEnvFile     = "OPENROUTER_ENV_FILE"
	EnvOpenRouterAPIKey      = "OPENROUTER_API_KEY"
	EnvOpenRouterHTTPReferer = "OPENROUTER_HTTP_REFERER"
	EnvOpenRouterAppTitle    = "OPENROUTER_APP_TITLE"
)

type Client struct {
	baseURL           string
	model             string
	systemInstruction string
	maxTokens         int
	translationClient *http.Client
	apiKey            string
	httpReferer       string
	appTitle          string
	disableSourceEcho bool
	reasoning         *ReasoningOptions
}

type ClientOptions struct {
	APIKey            string
	HTTPReferer       string
	AppTitle          string
	SourceEcho        bool
	DisableSourceEcho bool
	Reasoning         *ReasoningOptions
}

type ReasoningOptions struct {
	Enabled   *bool  `json:"enabled,omitempty"`
	Effort    string `json:"effort,omitempty"`
	MaxTokens int    `json:"max_tokens,omitempty"`
}

func NewClient(baseURL, model string) *Client {
	return NewClientWithOptions(baseURL, model, ClientOptions{})
}

func NewClientWithOptions(baseURL, model string, opts ClientOptions) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	if strings.TrimSpace(model) == "" {
		model = DefaultModel
	}

	disableSourceEcho := !opts.SourceEcho || opts.DisableSourceEcho
	return &Client{
		baseURL:           strings.TrimRight(baseURL, "/"),
		model:             model,
		maxTokens:         DefaultMaxTokens,
		translationClient: httpclient.NewClient(DefaultTranslationTimeout),
		apiKey:            strings.TrimSpace(opts.APIKey),
		httpReferer:       strings.TrimSpace(opts.HTTPReferer),
		appTitle:          strings.TrimSpace(opts.AppTitle),
		disableSourceEcho: disableSourceEcho,
		reasoning:         cloneReasoningOptions(opts.Reasoning),
	}
}

func cloneReasoningOptions(opts *ReasoningOptions) *ReasoningOptions {
	if opts == nil {
		return nil
	}
	effort := strings.TrimSpace(opts.Effort)
	if opts.Enabled == nil && effort == "" && opts.MaxTokens <= 0 {
		return nil
	}
	cloned := &ReasoningOptions{
		Effort:    effort,
		MaxTokens: opts.MaxTokens,
	}
	if opts.Enabled != nil {
		enabled := *opts.Enabled
		cloned.Enabled = &enabled
	}
	return cloned
}

func (c *Client) SetMaxTokens(maxTokens int) {
	if maxTokens > 0 {
		c.maxTokens = maxTokens
	}
}

func (c *Client) SetTranslationTimeout(timeout time.Duration) {
	if timeout >= 0 {
		c.translationClient = httpclient.NewClient(timeout)
	}
}

func (c *Client) BaseURL() string {
	return c.baseURL
}

func (c *Client) Model() string {
	return c.model
}

func (c *Client) SetSystemInstruction(prompt string) {
	c.systemInstruction = prompt
}

func (c *Client) Check(ctx context.Context) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		return fmt.Errorf("failed to create OpenRouter health request: %w", err)
	}
	c.applyHeaders(httpReq, false)
	respBody, resp, err := httpclient.DoAndRead(httpclient.GetDefaultClient(), httpReq)
	if err != nil {
		return apperrors.Transient(fmt.Errorf("OpenRouter health check failed: %w", err))
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return apperrors.Validation(fmt.Errorf("OpenRouter health status=%s body=%s", resp.Status, string(respBody)))
	}
	return nil
}

func (c *Client) Translate(ctx context.Context, request translation.RequestData) (*translation.ResponseData, error) {
	requestJSON, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	payload := chatCompletionRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: c.systemInstruction},
			{Role: "user", Content: string(requestJSON)},
		},
		MaxTokens:      c.maxTokens,
		ResponseFormat: c.jsonResponseFormat("subtitle_translation", c.translationSchema(request.Target)),
		Reasoning:      c.reasoning,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal OpenRouter request: %w", err)
	}

	httpReq, err := c.newChatCompletionRequest(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create OpenRouter request: %w", err)
	}

	client := c.translationClient
	if client == nil {
		client = httpclient.NewClient(DefaultTranslationTimeout)
		c.translationClient = client
	}
	respBody, resp, err := httpclient.DoAndRead(client, httpReq)
	if err != nil {
		return nil, apperrors.Transient(fmt.Errorf("OpenRouter request failed: %w", err))
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, classifyTranslationHTTPError(resp, respBody)
	}

	var completion chatCompletionResponse
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, apperrors.Validation(fmt.Errorf("failed to decode OpenRouter response: %w", err))
	}
	if len(completion.Choices) == 0 {
		return nil, apperrors.Validation(fmt.Errorf("OpenRouter response had no choices"))
	}

	var responseData translation.ResponseData
	content := completion.Choices[0].Message.Content
	if err := json.Unmarshal([]byte(content), &responseData); err != nil {
		var translations []translation.TranslatedSegment
		if err2 := json.Unmarshal([]byte(content), &translations); err2 == nil {
			responseData.Translations = translations
		} else {
			return nil, apperrors.Validation(fmt.Errorf("failed to unmarshal OpenRouter content: %w", err))
		}
	}

	responseData.Usage = usageMetadata(completion.Usage)
	return &responseData, nil
}

// CompleteText sends a plain text chat-completion request without JSON schema
// forcing. It is used for local helper passes where experiments showed that
// plaintext Markdown is more reliable than structured JSON.
func (c *Client) CompleteText(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (*translation.TextCompletion, error) {
	return c.CompleteTextWithOptions(ctx, systemPrompt, userPrompt, translation.TextCompletionOptions{
		MaxTokens: maxTokens,
	})
}

// CompleteTextWithOptions sends a plain text chat-completion request with
// explicit sampler settings.
func (c *Client) CompleteTextWithOptions(ctx context.Context, systemPrompt, userPrompt string, opts translation.TextCompletionOptions) (*translation.TextCompletion, error) {
	maxTokens := opts.MaxTokens
	if maxTokens <= 0 {
		maxTokens = c.maxTokens
	}
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	payload := chatCompletionRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature:    opts.Temperature,
		MaxTokens:      maxTokens,
		ResponseFormat: c.textResponseFormat(),
		Reasoning:      c.reasoning,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal OpenRouter text request: %w", err)
	}

	httpReq, err := c.newChatCompletionRequest(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create OpenRouter text request: %w", err)
	}

	client := c.translationClient
	if client == nil {
		client = httpclient.NewClient(DefaultTranslationTimeout)
		c.translationClient = client
	}
	respBody, resp, err := httpclient.DoAndRead(client, httpReq)
	if err != nil {
		return nil, apperrors.Transient(fmt.Errorf("OpenRouter text request failed: %w", err))
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, apperrors.Validation(fmt.Errorf("OpenRouter text status=%s body=%s", resp.Status, string(respBody)))
	}

	var completion chatCompletionResponse
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, apperrors.Validation(fmt.Errorf("failed to decode OpenRouter text response: %w", err))
	}
	if len(completion.Choices) == 0 {
		return nil, apperrors.Validation(fmt.Errorf("OpenRouter text response had no choices"))
	}
	return &translation.TextCompletion{
		Content: completion.Choices[0].Message.Content,
		Usage:   usageMetadata(completion.Usage),
	}, nil
}

// CompleteJSONWithOptions sends a chat-completion request with JSON response
// forcing and an explicit schema. It is used by helper passes whose experiments
// were run with structured JSON output rather than plaintext.
func (c *Client) CompleteJSONWithOptions(ctx context.Context, systemPrompt, userPrompt string, schema map[string]any, opts translation.TextCompletionOptions) (*translation.TextCompletion, error) {
	maxTokens := opts.MaxTokens
	if maxTokens <= 0 {
		maxTokens = c.maxTokens
	}
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	payload := chatCompletionRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature:    opts.Temperature,
		MaxTokens:      maxTokens,
		ResponseFormat: c.jsonResponseFormat("json_completion", schema),
		Reasoning:      c.reasoning,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal OpenRouter JSON request: %w", err)
	}

	httpReq, err := c.newChatCompletionRequest(ctx, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create OpenRouter JSON request: %w", err)
	}

	client := c.translationClient
	if client == nil {
		client = httpclient.NewClient(DefaultTranslationTimeout)
		c.translationClient = client
	}
	respBody, resp, err := httpclient.DoAndRead(client, httpReq)
	if err != nil {
		return nil, apperrors.Transient(fmt.Errorf("OpenRouter JSON request failed: %w", err))
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, apperrors.Validation(fmt.Errorf("OpenRouter JSON status=%s body=%s", resp.Status, string(respBody)))
	}

	var completion chatCompletionResponse
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return nil, apperrors.Validation(fmt.Errorf("failed to decode OpenRouter JSON response: %w", err))
	}
	if len(completion.Choices) == 0 {
		return nil, apperrors.Validation(fmt.Errorf("OpenRouter JSON response had no choices"))
	}
	return &translation.TextCompletion{
		Content: completion.Choices[0].Message.Content,
		Usage:   usageMetadata(completion.Usage),
	}, nil
}

// PlanBoundary asks the local model to choose one split_after_id for a subtitle chunk boundary.
func (c *Client) PlanBoundary(ctx context.Context, request chunker.BoundaryRequest) (chunker.BoundaryDecision, error) {
	if len(request.Segments) == 0 {
		return chunker.BoundaryDecision{}, fmt.Errorf("boundary planner request has no segments")
	}
	if len(request.AllowedSplitAfterIDs) == 0 {
		return chunker.BoundaryDecision{}, fmt.Errorf("boundary planner request has no allowed split ids")
	}

	userPayload := boundaryPlannerPayload{
		Task:       "choose_one_split_after_id",
		Segments:   toBoundarySegments(request.Segments),
		Rule:       "Choose the segment id after which the viewing flow is least interrupted and the previous chunk has completed its current thought.",
		Constraint: "Choose one split_after_id from the listed segment ids, except the final listed id.",
		Output: map[string]string{
			"split_after_id": "the segment id after which to split",
		},
	}
	requestJSON, err := json.Marshal(userPayload)
	if err != nil {
		return chunker.BoundaryDecision{}, fmt.Errorf("failed to marshal boundary planner request: %w", err)
	}

	payload := chatCompletionRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: "You are a subtitle editor choosing a chunk boundary. Return only JSON."},
			{Role: "user", Content: string(requestJSON)},
		},
		MaxTokens:      DefaultPlannerMaxTokens,
		ResponseFormat: c.jsonResponseFormat("chunk_boundary", boundarySchema(request.AllowedSplitAfterIDs)),
		Reasoning:      c.reasoning,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return chunker.BoundaryDecision{}, fmt.Errorf("failed to marshal boundary planner payload: %w", err)
	}

	httpReq, err := c.newChatCompletionRequest(ctx, body)
	if err != nil {
		return chunker.BoundaryDecision{}, fmt.Errorf("failed to create boundary planner request: %w", err)
	}

	started := time.Now()
	respBody, resp, err := httpclient.DoAndRead(httpclient.GetDefaultClient(), httpReq)
	wallSeconds := time.Since(started).Seconds()
	if err != nil {
		return chunker.BoundaryDecision{}, apperrors.Transient(fmt.Errorf("boundary planner request failed: %w", err))
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return chunker.BoundaryDecision{}, apperrors.Validation(fmt.Errorf("boundary planner status=%s body=%s", resp.Status, string(respBody)))
	}

	var completion chatCompletionResponse
	if err := json.Unmarshal(respBody, &completion); err != nil {
		return chunker.BoundaryDecision{}, apperrors.Validation(fmt.Errorf("failed to decode boundary planner response: %w", err))
	}
	if len(completion.Choices) == 0 {
		return chunker.BoundaryDecision{}, apperrors.Validation(fmt.Errorf("boundary planner response had no choices"))
	}

	var response boundaryPlannerResponse
	content := completion.Choices[0].Message.Content
	if err := json.Unmarshal([]byte(content), &response); err != nil {
		return chunker.BoundaryDecision{}, apperrors.Validation(fmt.Errorf("failed to unmarshal boundary planner content: %w", err))
	}
	usage := usageMetadata(completion.Usage)
	return chunker.BoundaryDecision{
		SplitAfterID:          response.SplitAfterID,
		PromptTokens:          usage.PromptTokenCount,
		CompletionTokens:      usage.CandidatesTokenCount,
		TotalTokens:           usage.TotalTokenCount,
		ReasoningTokens:       usage.ReasoningTokenCount,
		CachedTokens:          usage.CachedTokenCount,
		CacheWriteTokens:      usage.CacheWriteTokenCount,
		PromptAudioTokens:     usage.PromptAudioTokenCount,
		CompletionAudioTokens: usage.CompletionAudioTokenCount,
		Cost:                  usage.Cost,
		UpstreamInferenceCost: usage.UpstreamInferenceCost,
		WallSeconds:           wallSeconds,
	}, nil
}

func boundarySchema(allowedIDs []int) map[string]any {
	enum := make([]any, 0, len(allowedIDs))
	for _, id := range allowedIDs {
		enum = append(enum, id)
	}
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"split_after_id"},
		"properties": map[string]any{
			"split_after_id": map[string]any{
				"type": "integer",
				"enum": enum,
			},
		},
	}
}

type boundaryPlannerPayload struct {
	Task       string            `json:"task"`
	Segments   []boundarySegment `json:"segments"`
	Rule       string            `json:"rule"`
	Constraint string            `json:"constraint"`
	Output     map[string]string `json:"output"`
}

type boundarySegment struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}

type boundaryPlannerResponse struct {
	SplitAfterID int `json:"split_after_id"`
}

func toBoundarySegments(segments []srt.Segment) []boundarySegment {
	data := make([]boundarySegment, len(segments))
	for i, segment := range segments {
		data[i] = boundarySegment{
			ID:   segment.ID,
			Text: strings.Join(segment.Lines, " "),
		}
	}
	return data
}

type chatCompletionRequest struct {
	Model          string            `json:"model"`
	Messages       []chatMessage     `json:"messages"`
	Temperature    *float64          `json:"temperature,omitempty"`
	MaxTokens      int               `json:"max_tokens"`
	ResponseFormat *responseFormat   `json:"response_format,omitempty"`
	Reasoning      *ReasoningOptions `json:"reasoning,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type       string                    `json:"type"`
	Schema     map[string]any            `json:"schema,omitempty"`
	JSONSchema *jsonSchemaResponseFormat `json:"json_schema,omitempty"`
}

type jsonSchemaResponseFormat struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict"`
	Schema map[string]any `json:"schema"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage chatCompletionUsage `json:"usage"`
}

type chatCompletionUsage struct {
	PromptTokens            int               `json:"prompt_tokens"`
	CompletionTokens        int               `json:"completion_tokens"`
	TotalTokens             int               `json:"total_tokens"`
	PromptTokensDetails     tokenUsageDetails `json:"prompt_tokens_details"`
	CompletionTokensDetails tokenUsageDetails `json:"completion_tokens_details"`
	Cost                    *float64          `json:"cost"`
	CostDetails             costUsageDetails  `json:"cost_details"`
}

type tokenUsageDetails struct {
	CachedTokens     int `json:"cached_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
	AudioTokens      int `json:"audio_tokens"`
	ReasoningTokens  int `json:"reasoning_tokens"`
}

type costUsageDetails struct {
	UpstreamInferenceCost float64 `json:"upstream_inference_cost"`
}

func usageMetadata(usage chatCompletionUsage) translation.UsageMetadata {
	cost := 0.0
	if usage.Cost != nil {
		cost = *usage.Cost
	}
	return translation.UsageMetadata{
		PromptTokenCount:          usage.PromptTokens,
		CandidatesTokenCount:      usage.CompletionTokens,
		TotalTokenCount:           usage.TotalTokens,
		ReasoningTokenCount:       usage.CompletionTokensDetails.ReasoningTokens,
		CachedTokenCount:          usage.PromptTokensDetails.CachedTokens,
		CacheWriteTokenCount:      usage.PromptTokensDetails.CacheWriteTokens,
		PromptAudioTokenCount:     usage.PromptTokensDetails.AudioTokens,
		CompletionAudioTokenCount: usage.CompletionTokensDetails.AudioTokens,
		Cost:                      cost, CostReported: usage.Cost != nil, CostUnavailable: usage.Cost == nil,
		UpstreamInferenceCost: usage.CostDetails.UpstreamInferenceCost,
	}
}

var _ translation.Translator = (*Client)(nil)
var _ translation.TextCompleter = (*Client)(nil)
var _ translation.TextCompleterWithOptions = (*Client)(nil)
var _ chunker.BoundaryPlanner = (*Client)(nil)

func (c *Client) newChatCompletionRequest(ctx context.Context, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req, true)
	return req, nil
}

func (c *Client) applyHeaders(req *http.Request, contentType bool) {
	if contentType {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	if c.httpReferer != "" {
		req.Header.Set("HTTP-Referer", c.httpReferer)
	}
	if c.appTitle != "" {
		req.Header.Set("X-Title", c.appTitle)
	}
}

func (c *Client) jsonResponseFormat(name string, schema map[string]any) *responseFormat {
	return &responseFormat{Type: "json_schema", JSONSchema: &jsonSchemaResponseFormat{Name: name, Strict: true, Schema: schema}}
}
func (c *Client) textResponseFormat() *responseFormat { return nil }
func (c *Client) translationSchema(_ []translation.SegmentData) map[string]any {
	if c.disableSourceEcho {
		return portableNoEchoSchema()
	}
	return portableEchoSchema()
}

func portableEchoSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"translations"},
		"properties": map[string]any{
			"translations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"id", "source_text", "text"},
					"properties": map[string]any{
						"id": map[string]any{
							"type": "integer",
						},
						"source_text": map[string]any{
							"type": "string",
						},
						"text": map[string]any{
							"type":      "string",
							"minLength": 1,
						},
					},
				},
			},
		},
	}
}

func portableNoEchoSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"translations"},
		"properties": map[string]any{
			"translations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"id", "text"},
					"properties": map[string]any{
						"id": map[string]any{
							"type": "integer",
						},
						"text": map[string]any{
							"type":      "string",
							"minLength": 1,
						},
					},
				},
			},
		},
	}
}

func classifyTranslationHTTPError(resp *http.Response, body []byte) error {
	err := fmt.Errorf("OpenRouter status=%s body=%s", resp.Status, string(body))
	retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return apperrors.Auth(err)
	case http.StatusTooManyRequests:
		return apperrors.RateLimitAfter(err, retryAfter)
	case http.StatusRequestTimeout:
		return apperrors.TransientAfter(err, retryAfter)
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		return apperrors.TransientAfter(err, retryAfter)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return apperrors.BadRequest(err)
	}
	return apperrors.Validation(err)
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := time.ParseDuration(value + "s"); err == nil {
		if seconds > 0 {
			return seconds
		}
		return 0
	}
	if when, err := http.ParseTime(value); err == nil {
		if delay := when.Sub(now); delay > 0 {
			return delay
		}
	}
	return 0
}
