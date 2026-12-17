package openrouter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

func TestClient_TranslationTimeoutDefaultsToUnlimited(t *testing.T) {
	client := NewClient("http://127.0.0.1:8080/v1", "test-model")
	if client.translationClient == nil {
		t.Fatal("translation client is nil")
	}
	if client.translationClient.Timeout != 0 {
		t.Fatalf("translation timeout = %s, want unlimited", client.translationClient.Timeout)
	}
}

func TestClient_SetTranslationTimeout(t *testing.T) {
	client := NewClient("http://127.0.0.1:8080/v1", "test-model")
	client.SetTranslationTimeout(30 * time.Minute)
	if client.translationClient.Timeout != 30*time.Minute {
		t.Fatalf("translation timeout = %s, want 30m", client.translationClient.Timeout)
	}

	client.SetTranslationTimeout(0)
	if client.translationClient.Timeout != 0 {
		t.Fatalf("translation timeout = %s, want unlimited", client.translationClient.Timeout)
	}
}

func TestClient_TranslateUsesTranslationClientTimeout(t *testing.T) {
	restore := httpclient.SetDefaultClientForTesting(httpclient.NewClient(time.Nanosecond))
	defer restore()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"translations\":[{\"id\":1,\"source_text\":\"alpha\",\"text\":\"알파\"}]}"}}],
			"usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
		}`))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1", "test-model")
	client.SetTranslationTimeout(time.Second)
	_, err := client.Translate(context.Background(), translation.RequestData{
		Target: []translation.SegmentData{{ID: 1, SourceText: "alpha"}},
	})
	if err != nil {
		t.Fatalf("Translate should use translation timeout, got error: %v", err)
	}
}

func TestClient_CheckUsesDefaultClientTimeout(t *testing.T) {
	restore := httpclient.SetDefaultClientForTesting(httpclient.NewClient(time.Nanosecond))
	defer restore()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1", "test-model")
	client.SetTranslationTimeout(time.Second)
	if err := client.Check(context.Background()); err == nil {
		t.Fatalf("Check should use default client timeout")
	}
}

func TestClient_TranslateDefaultsToNoSourceEchoSchema(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
					"choices": [{"message": {"role": "assistant", "content": "{\"translations\":[{\"id\":7,\"text\":\"알파 베타\"}]}"}}],
				"usage": {"prompt_tokens": 17, "completion_tokens": 9, "total_tokens": 26}
			}`))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1", "test-model")
	resp, err := client.Translate(context.Background(), translation.RequestData{
		Target: []translation.SegmentData{
			{ID: 7, SourceText: "alpha beta"},
		},
	})
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if len(resp.Translations) != 1 {
		t.Fatalf("translations len = %d, want 1", len(resp.Translations))
	}
	if resp.Translations[0].SourceText != "" {
		t.Fatalf("source text = %q, want omitted", resp.Translations[0].SourceText)
	}
	if got.Temperature != nil {
		t.Fatalf("translation temperature should be omitted: temp=%v", got.Temperature)
	}

	props := got.ResponseFormat.JSONSchema.Schema["properties"].(map[string]any)
	translations := props["translations"].(map[string]any)
	first := translations["items"].(map[string]any)
	required := first["required"].([]any)
	if !reflect.DeepEqual(required, []any{"id", "text"}) {
		t.Fatalf("required = %+v", required)
	}
	firstProps := first["properties"].(map[string]any)
	if _, ok := firstProps["source_text"]; ok {
		t.Fatalf("source_text should be absent in no-echo schema: %+v", firstProps)
	}
}

func TestClient_TranslateUsesSourceTextEchoSchemaWhenEnabled(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
					"choices": [{"message": {"role": "assistant", "content": "{\"translations\":[{\"id\":7,\"source_text\":\"alpha beta\",\"text\":\"알파 베타\"}]}"}}],
				"usage": {"prompt_tokens": 17, "completion_tokens": 9, "total_tokens": 26}
			}`))
	}))
	defer server.Close()

	client := NewClientWithOptions(server.URL+"/v1", "test-model", ClientOptions{SourceEcho: true})
	resp, err := client.Translate(context.Background(), translation.RequestData{
		Target: []translation.SegmentData{
			{ID: 7, SourceText: "alpha beta"},
		},
	})
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if len(resp.Translations) != 1 {
		t.Fatalf("translations len = %d, want 1", len(resp.Translations))
	}
	if resp.Translations[0].SourceText != "alpha beta" {
		t.Fatalf("source text = %q", resp.Translations[0].SourceText)
	}

	props := got.ResponseFormat.JSONSchema.Schema["properties"].(map[string]any)
	translations := props["translations"].(map[string]any)
	first := translations["items"].(map[string]any)
	required := first["required"].([]any)
	if !reflect.DeepEqual(required, []any{"id", "source_text", "text"}) {
		t.Fatalf("required = %+v", required)
	}
	firstProps := first["properties"].(map[string]any)
	sourceText := firstProps["source_text"].(map[string]any)
	if sourceText["type"] != "string" {
		t.Fatalf("source_text const schema = %+v", sourceText)
	}
}

func TestClient_OpenRouterUsesAuthHeadersAndJSONSchema(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-key" {
			t.Fatalf("Authorization = %q, want bearer token", auth)
		}
		if referer := r.Header.Get("HTTP-Referer"); referer != "https://example.test/focst" {
			t.Fatalf("HTTP-Referer = %q", referer)
		}
		if title := r.Header.Get("X-Title"); title != "focst-local-openrouter" {
			t.Fatalf("X-Title = %q", title)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
				"choices": [{"message": {"role": "assistant", "content": "{\"translations\":[{\"id\":7,\"text\":\"알파 베타\"}]}"}}],
				"usage": {
					"prompt_tokens": 17,
				"completion_tokens": 9,
				"total_tokens": 26,
				"prompt_tokens_details": {"cached_tokens": 3, "cache_write_tokens": 2, "audio_tokens": 1},
				"completion_tokens_details": {"reasoning_tokens": 4, "audio_tokens": 5},
				"cost": 0.000123,
				"cost_details": {"upstream_inference_cost": 0.000101}
			}
		}`))
	}))
	defer server.Close()

	client := NewClientWithOptions(server.URL+"/v1", "openrouter/test-model", ClientOptions{
		APIKey:      "test-key",
		HTTPReferer: "https://example.test/focst",
		AppTitle:    "focst-local-openrouter",
	})
	resp, err := client.Translate(context.Background(), translation.RequestData{
		Target: []translation.SegmentData{
			{ID: 7, SourceText: "alpha beta"},
		},
	})
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if got.ResponseFormat == nil {
		t.Fatalf("response_format missing")
	}
	if got.ResponseFormat.Type != "json_schema" {
		t.Fatalf("response format = %q, want json_schema", got.ResponseFormat.Type)
	}
	if got.ResponseFormat.JSONSchema == nil {
		t.Fatalf("json_schema missing: %+v", got.ResponseFormat)
	}
	if got.ResponseFormat.JSONSchema.Name != "subtitle_translation" || !got.ResponseFormat.JSONSchema.Strict {
		t.Fatalf("unexpected json schema wrapper: %+v", got.ResponseFormat.JSONSchema)
	}
	props := got.ResponseFormat.JSONSchema.Schema["properties"].(map[string]any)
	translations, ok := props["translations"].(map[string]any)
	if !ok {
		t.Fatalf("translations schema missing: %+v", props)
	}
	if _, ok := translations["prefixItems"]; ok {
		t.Fatalf("OpenRouter schema should not use prefixItems: %+v", translations)
	}
	if _, ok := translations["minItems"]; ok {
		t.Fatalf("OpenRouter schema should not use minItems: %+v", translations)
	}
	if _, ok := translations["maxItems"]; ok {
		t.Fatalf("OpenRouter schema should not use maxItems: %+v", translations)
	}
	items := translations["items"].(map[string]any)
	required := items["required"].([]any)
	if !reflect.DeepEqual(required, []any{"id", "text"}) {
		t.Fatalf("required = %+v", required)
	}
	itemProps := items["properties"].(map[string]any)
	if _, ok := itemProps["source_text"]; ok {
		t.Fatalf("source_text should be absent by default: %+v", itemProps)
	}
	if id := itemProps["id"].(map[string]any); id["const"] != nil {
		t.Fatalf("OpenRouter schema should not use id const: %+v", id)
	}
	if resp.Usage.ReasoningTokenCount != 4 ||
		resp.Usage.CachedTokenCount != 3 ||
		resp.Usage.CacheWriteTokenCount != 2 ||
		resp.Usage.PromptAudioTokenCount != 1 ||
		resp.Usage.CompletionAudioTokenCount != 5 ||
		resp.Usage.Cost != 0.000123 ||
		resp.Usage.UpstreamInferenceCost != 0.000101 {
		t.Fatalf("unexpected OpenRouter usage: %+v", resp.Usage)
	}
}

func TestClient_OpenRouterSendsReasoningConfig(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"translations\":[{\"id\":7,\"text\":\"알파 베타\"}]}"}}],
			"usage": {"prompt_tokens": 17, "completion_tokens": 5, "total_tokens": 22}
		}`))
	}))
	defer server.Close()

	enabled := false
	client := NewClientWithOptions(server.URL+"/v1", "openrouter/test-model", ClientOptions{
		Reasoning: &ReasoningOptions{
			Enabled:   &enabled,
			Effort:    "none",
			MaxTokens: 123,
		},
	})
	_, err := client.Translate(context.Background(), translation.RequestData{
		Target: []translation.SegmentData{
			{ID: 7, SourceText: "alpha beta"},
		},
	})
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if got.Reasoning == nil {
		t.Fatalf("reasoning config missing")
	}
	if got.Reasoning.Enabled == nil || *got.Reasoning.Enabled {
		t.Fatalf("reasoning enabled = %v, want false", got.Reasoning.Enabled)
	}
	if got.Reasoning.Effort != "none" || got.Reasoning.MaxTokens != 123 {
		t.Fatalf("reasoning config = %+v", got.Reasoning)
	}
}

func TestClient_OpenRouterCanDisableSourceEchoSchema(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"translations\":[{\"id\":7,\"text\":\"알파 베타\"}]}"}}],
			"usage": {"prompt_tokens": 17, "completion_tokens": 5, "total_tokens": 22}
		}`))
	}))
	defer server.Close()

	client := NewClientWithOptions(server.URL+"/v1", "openrouter/test-model", ClientOptions{
		DisableSourceEcho: true,
	})
	resp, err := client.Translate(context.Background(), translation.RequestData{
		Target: []translation.SegmentData{
			{ID: 7, SourceText: "alpha beta"},
		},
	})
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if len(resp.Translations) != 1 || resp.Translations[0].SourceText != "" {
		t.Fatalf("unexpected translations: %+v", resp.Translations)
	}

	props := got.ResponseFormat.JSONSchema.Schema["properties"].(map[string]any)
	translations := props["translations"].(map[string]any)
	items := translations["items"].(map[string]any)
	required := items["required"].([]any)
	if !reflect.DeepEqual(required, []any{"id", "text"}) {
		t.Fatalf("required = %+v", required)
	}
	itemProps := items["properties"].(map[string]any)
	if _, ok := itemProps["source_text"]; ok {
		t.Fatalf("source_text should be absent in no-echo schema: %+v", itemProps)
	}
}

func TestClient_OpenRouterCanEnableSourceEchoSchema(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"translations\":[{\"id\":7,\"source_text\":\"alpha beta\",\"text\":\"알파 베타\"}]}"}}],
			"usage": {"prompt_tokens": 17, "completion_tokens": 9, "total_tokens": 26}
		}`))
	}))
	defer server.Close()

	client := NewClientWithOptions(server.URL+"/v1", "openrouter/test-model", ClientOptions{
		SourceEcho: true,
	})
	resp, err := client.Translate(context.Background(), translation.RequestData{
		Target: []translation.SegmentData{
			{ID: 7, SourceText: "alpha beta"},
		},
	})
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if len(resp.Translations) != 1 || resp.Translations[0].SourceText != "alpha beta" {
		t.Fatalf("unexpected translations: %+v", resp.Translations)
	}

	props := got.ResponseFormat.JSONSchema.Schema["properties"].(map[string]any)
	translations := props["translations"].(map[string]any)
	items := translations["items"].(map[string]any)
	required := items["required"].([]any)
	if !reflect.DeepEqual(required, []any{"id", "source_text", "text"}) {
		t.Fatalf("required = %+v", required)
	}
	itemProps := items["properties"].(map[string]any)
	if sourceText := itemProps["source_text"].(map[string]any); sourceText["type"] != "string" {
		t.Fatalf("source_text schema = %+v, want string echo field", sourceText)
	}
}

func TestClient_TranslateClassifiesHTTPStatusForRetry(t *testing.T) {
	cases := []struct {
		name           string
		status         int
		retryAfter     string
		wantKind       apperrors.Kind
		wantRetryable  bool
		wantRateLimit  bool
		wantRetryAfter time.Duration
	}{
		{
			name:           "rate_limit",
			status:         http.StatusTooManyRequests,
			retryAfter:     "7",
			wantKind:       apperrors.KindRateLimit,
			wantRetryable:  true,
			wantRateLimit:  true,
			wantRetryAfter: 7 * time.Second,
		},
		{
			name:          "auth",
			status:        http.StatusUnauthorized,
			wantKind:      apperrors.KindAuth,
			wantRetryable: false,
		},
		{
			name:          "server_error",
			status:        http.StatusInternalServerError,
			wantKind:      apperrors.KindTransient,
			wantRetryable: true,
		},
		{
			name:          "bad_request",
			status:        http.StatusBadRequest,
			wantKind:      apperrors.KindBadRequest,
			wantRetryable: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":{"message":"test"}}`))
			}))
			defer server.Close()

			client := NewClientWithOptions(server.URL+"/v1", "openrouter/test-model", ClientOptions{
				APIKey: "test-key",
			})
			_, err := client.Translate(context.Background(), translation.RequestData{
				Target: []translation.SegmentData{{ID: 1, SourceText: "alpha"}},
			})
			if err == nil {
				t.Fatalf("expected error")
			}
			gotKind, ok := apperrors.KindOf(err)
			if !ok || gotKind != tc.wantKind {
				t.Fatalf("kind = %q ok=%v, want %q", gotKind, ok, tc.wantKind)
			}
			if got := apperrors.IsRetryable(err); got != tc.wantRetryable {
				t.Fatalf("retryable = %v, want %v", got, tc.wantRetryable)
			}
			if got := apperrors.IsRateLimit(err); got != tc.wantRateLimit {
				t.Fatalf("rate limit = %v, want %v", got, tc.wantRateLimit)
			}
			if tc.wantRetryAfter > 0 {
				got, ok := apperrors.RetryAfter(err)
				if !ok || got != tc.wantRetryAfter {
					t.Fatalf("retry-after = %s ok=%v, want %s", got, ok, tc.wantRetryAfter)
				}
			}
		})
	}
}

func TestClient_CompleteTextUsesTextResponseFormat(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "| Source | Korean rendering |\n| --- | --- |"}}],
			"usage": {"prompt_tokens": 11, "completion_tokens": 7, "total_tokens": 18}
		}`))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1", "test-model")
	resp, err := client.CompleteText(context.Background(), "system", "user", 123)
	if err != nil {
		t.Fatalf("CompleteText failed: %v", err)
	}
	if resp.Content == "" || resp.Usage.TotalTokenCount != 18 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if got.ResponseFormat != nil {
		t.Fatalf("plain text should omit response_format: %+v", got.ResponseFormat)
	}
	if got.MaxTokens != 123 {
		t.Fatalf("max tokens = %d, want 123", got.MaxTokens)
	}
	if got.Temperature != nil {
		t.Fatalf("text completion temperature should be omitted: temp=%v", got.Temperature)
	}
}

func TestClient_CompleteTextWithOptionsPreservesZeroTemperature(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "| Row | Expected strategy | Fit | Decision |\n| --- | --- | --- | --- |"}}],
			"usage": {"prompt_tokens": 11, "completion_tokens": 7, "total_tokens": 18}
		}`))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1", "test-model")
	temperature := 0.0
	_, err := client.CompleteTextWithOptions(context.Background(), "system", "user", translation.TextCompletionOptions{
		MaxTokens:   2048,
		Temperature: &temperature,
	})
	if err != nil {
		t.Fatalf("CompleteTextWithOptions failed: %v", err)
	}
	if got.Temperature == nil || *got.Temperature != 0.0 {
		t.Fatalf("temperature = %v, want 0.0", got.Temperature)
	}
	if got.MaxTokens != 2048 {
		t.Fatalf("max_tokens = %d, want 2048", got.MaxTokens)
	}
	if got.ResponseFormat != nil {
		t.Fatalf("plain text should omit response_format: %+v", got.ResponseFormat)
	}
}

func TestClient_CompleteJSONWithOptionsUsesSchemaAndSampler(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"corrections\":[]}"}}],
			"usage": {"prompt_tokens": 13, "completion_tokens": 5, "total_tokens": 18}
		}`))
	}))
	defer server.Close()

	schema := map[string]any{
		"type":     "object",
		"required": []string{"corrections"},
	}
	client := NewClient(server.URL+"/v1", "test-model")
	temperature := 0.0
	resp, err := client.CompleteJSONWithOptions(context.Background(), "system", "user", schema, translation.TextCompletionOptions{
		MaxTokens:   2048,
		Temperature: &temperature,
	})
	if err != nil {
		t.Fatalf("CompleteJSONWithOptions failed: %v", err)
	}
	if resp.Content != `{"corrections":[]}` || resp.Usage.TotalTokenCount != 18 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if got.ResponseFormat.Type != "json_schema" {
		t.Fatalf("response format = %q, want json_object", got.ResponseFormat.Type)
	}
	if got.ResponseFormat.JSONSchema.Schema["type"] != "object" {
		t.Fatalf("schema type = %+v, want object", got.ResponseFormat.JSONSchema.Schema["type"])
	}
	required, ok := got.ResponseFormat.JSONSchema.Schema["required"].([]any)
	if !ok || !reflect.DeepEqual(required, []any{"corrections"}) {
		t.Fatalf("schema required = %+v, want corrections", got.ResponseFormat.JSONSchema.Schema["required"])
	}
	if got.Temperature == nil || *got.Temperature != 0.0 || got.MaxTokens != 2048 {
		t.Fatalf("sampler mismatch: temp=%v max=%d", got.Temperature, got.MaxTokens)
	}
}

func TestClient_PlanBoundary(t *testing.T) {
	var got chatCompletionRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("failed to decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "{\"split_after_id\":2}"}}],
			"usage": {"prompt_tokens": 11, "completion_tokens": 3, "total_tokens": 14}
		}`))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1", "test-model")
	decision, err := client.PlanBoundary(context.Background(), chunker.BoundaryRequest{
		Segments: []srt.Segment{
			{ID: 1, Lines: []string{"first"}},
			{ID: 2, Lines: []string{"second"}},
			{ID: 3, Lines: []string{"third"}},
		},
		AllowedSplitAfterIDs: []int{1, 2},
	})
	if err != nil {
		t.Fatalf("PlanBoundary failed: %v", err)
	}
	if decision.SplitAfterID != 2 {
		t.Fatalf("SplitAfterID = %d, want 2", decision.SplitAfterID)
	}
	if decision.PromptTokens != 11 || decision.CompletionTokens != 3 || decision.TotalTokens != 14 {
		t.Fatalf("unexpected usage: %+v", decision)
	}
	if got.Model != "test-model" {
		t.Fatalf("model = %q, want test-model", got.Model)
	}
	if got.MaxTokens != DefaultPlannerMaxTokens {
		t.Fatalf("max tokens = %d, want %d", got.MaxTokens, DefaultPlannerMaxTokens)
	}
	if got.Temperature != nil {
		t.Fatalf("boundary planner temperature should be omitted: temp=%v", got.Temperature)
	}
	if len(got.Messages) != 2 || got.Messages[0].Role != "system" || got.Messages[1].Role != "user" {
		t.Fatalf("unexpected messages: %+v", got.Messages)
	}
	props, ok := got.ResponseFormat.JSONSchema.Schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("schema properties missing: %+v", got.ResponseFormat.JSONSchema.Schema)
	}
	split, ok := props["split_after_id"].(map[string]any)
	if !ok {
		t.Fatalf("split_after_id schema missing: %+v", props)
	}
	enum, ok := split["enum"].([]any)
	if !ok || len(enum) != 2 {
		t.Fatalf("split_after_id enum = %+v, want two allowed ids", split["enum"])
	}
}
