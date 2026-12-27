package pipeline

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oukeidos/focst/internal/httpclient"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/llamaserver"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translator"
)

// Keep direct OpenAI and Gemini calls on the same loopback server used by
// OpenRouter and llama.cpp, without changing their production endpoints.
type loopbackTransport struct{ target *url.URL }

func (l loopbackTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.URL.Scheme, req.URL.Host, req.Host = l.target.Scheme, l.target.Host, l.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

func TestTranslationRequestPolicy(t *testing.T) {
	for _, provider := range []string{ProviderGemini, ProviderOpenAI, ProviderOpenRouter, ProviderLocal} {
		t.Run(provider, func(t *testing.T) {
			cfg, _ := (Config{Provider: provider, APIKey: "mock", ChunkSize: 1, Concurrency: 1}).Normalize()
			if cfg.TranslationTimeout != 0 || cfg.TranslationRetryAttempts != 3 || cfg.TranslationRetryBaseBackoff != 2*time.Second || cfg.TranslationRetryMaxBackoff != time.Minute || cfg.TranslationRetryJitter != time.Second {
				t.Fatal("unexpected request defaults")
			}
			// Simulate an older session with non-default delays and attempt limit.
			saved := &recovery.RequestSettings{TranslationTimeout: 90 * time.Second, RetryAttempts: 5, RetryBaseBackoff: time.Second, RetryMaxBackoff: 20 * time.Second, RetryJitter: 2 * time.Second}
			restored, err := restoreRequestSettings(cfg, recovery.SessionLog{Model: cfg.Model, RequestSettings: saved})
			if err != nil || restored.TranslationTimeout != saved.TranslationTimeout || restored.TranslationRetryAttempts != 5 || restored.TranslationRetryBaseBackoff != time.Second || restored.TranslationRetryMaxBackoff != 20*time.Second || restored.TranslationRetryJitter != 2*time.Second {
				t.Fatal("lost saved request settings", err)
			}

			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					fmt.Fprint(w, `{"data":[{"id":"test"}],"status":"ok","models":[{"name":"test"}]}`)
					return
				}
				_, _ = io.Copy(io.Discard, r.Body)
				var status int
				switch hits.Add(1) {
				case 1:
					// This attempt must expire while the overall job remains active.
					select {
					case <-r.Context().Done():
					case <-time.After(3 * time.Second):
						t.Error("request deadline was not applied")
					}
					return
				case 2:
					status = 408
				case 3:
					status = 429
				case 4:
					status = 503
				default:
					status = 400
				}
				w.WriteHeader(status)
				fmt.Fprintf(w, `{"error":{"code":%d,"message":"test"}}`, status)
			}))
			defer server.Close()
			dest, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			shared := &http.Client{Transport: loopbackTransport{dest}, Timeout: httpclient.DefaultTimeout}
			defer httpclient.SetDefaultClientForTesting(shared)()
			cfg.BaseURL = server.URL + "/v1"
			if provider == ProviderLocal {
				cfg.Model = "test"
				cfg.LlamaServer.Mode = llamaserver.ModeExternal
			}
			cfg.TranslationTimeout = 250 * time.Millisecond
			cfg.TranslationRetryAttempts = 6
			cfg.TranslationRetryBaseBackoff, cfg.TranslationRetryMaxBackoff, cfg.TranslationRetryJitter = time.Millisecond, time.Millisecond, 0
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			tr, _, cleanup, err := openTranslator(ctx, cfg, language.Languages["ja"], language.Languages["ko"])
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			var attempts int
			_, failed, err := tr.TranslateSRT(ctx, []srt.Segment{{ID: 1, Lines: []string{"テスト"}}}, func(p translator.TranslationProgress) {
				attempts = max(attempts, p.Attempt)
			})
			if err == nil || len(failed) != 1 || attempts != 5 || hits.Load() != 5 || ctx.Err() != nil {
				t.Fatalf("expected timeout, 408, 429 and 503 retries then immediate stop on 400, got attempts=%d requests=%d failed=%v err=%v", attempts, hits.Load(), failed, err)
			}
			if shared.Timeout != httpclient.DefaultTimeout {
				t.Fatal("changed non-translation client timeout")
			}
		})
	}
}
