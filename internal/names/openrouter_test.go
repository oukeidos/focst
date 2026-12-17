package names

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/oukeidos/focst/internal/metadata"
	"github.com/oukeidos/focst/internal/openrouter"
)

func TestNamesOpenRouterSearchContract(t *testing.T) {
	for _, tc := range []struct {
		name, status, searchStatus, content string
		wantErr                             bool
	}{
		{"searched", "completed", "completed", `{"characters":[{"ja":"鈴愛","ko":"스즈메"}]}`, false},
		{"unsearched", "completed", "", `{"characters":[{"ja":"鈴愛","ko":"스즈메"}]}`, true},
		{"failed_search", "completed", "failed", `{"characters":[{"ja":"鈴愛","ko":"스즈메"}]}`, true},
		{"incomplete", "incomplete", "completed", `{"characters":[]}`, true},
		{"empty", "completed", "completed", `{"characters":[]}`, true},
		{"invalid", "completed", "completed", `not json`, true},
		{"empty_name", "completed", "completed", `{"characters":[{"ja":"","ko":"x"}]}`, true},
		{"extra_field", "completed", "completed", `{"characters":[{"ja":"x","ko":"y","url":"z"}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "Bearer shared-key" || r.Header.Get("X-Title") != "focst-cloud" {
					t.Error("wrong route or headers")
					http.Error(w, "bad request", 400)
					return
				}
				var req openrouter.RequestData
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if req.Model != "openai/gpt-6.2-sol" || req.MaxOutputTokens != 16384 || req.ToolChoice != "required" || req.Reasoning.Effort != "medium" {
					t.Error("wrong names defaults")
				}
				if len(req.Tools) != 1 || req.Tools[0].Type != "openrouter:web_search" || req.Tools[0].Parameters["engine"] != "native" || !req.Text.Format.Strict {
					t.Error("wrong search/schema contract")
				}
				out := []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]string{{"type": "output_text", "text": tc.content}}}}
				if tc.searchStatus != "" {
					out = append(out, map[string]any{"type": "web_search_call", "status": tc.searchStatus})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"status": tc.status, "output": out, "usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "total_tokens": 15, "cost": 0.02}})
			}))
			defer server.Close()
			client := openrouter.NewClientWithOptions(server.URL, metadata.DefaultOpenRouterNamesModel, openrouter.ClientOptions{APIKey: "shared-key", AppTitle: "focst-cloud"})
			got, usage, err := NewRouterExtractor(client).Extract(context.Background(), "show", "절반 푸르다", "2018", 16384, "ja", "ko")
			if (err != nil) != tc.wantErr {
				t.Fatalf("got %v, want error %v", err, tc.wantErr)
			}
			if !tc.wantErr && (len(got) != 1 || got[0].Target != "스즈메" || usage.WebSearchCalls != 1 || usage.Cost == nil) {
				t.Fatal(got, usage)
			}
		})
	}
}
