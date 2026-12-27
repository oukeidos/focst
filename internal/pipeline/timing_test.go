package pipeline

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/recovery"
	"github.com/oukeidos/focst/internal/srt"
)

func TestFinalTimingProfiles(t *testing.T) {
	src, dst, err := language.Pair("ja", "ko")
	if err != nil {
		t.Fatal(err)
	}
	profile := recovery.ProfileFor(src, dst)
	for _, tc := range []struct {
		name              string
		cfg               Config
		profile           *recovery.SubtitleProfile
		text, first, last string
	}{
		{"old v8", Config{}, nil, "가", "00:00:00,995", "00:00:02,083"},
		{"new", Config{}, profile, "가", "00:00:01,000", "00:00:02,084"},
		{"keep punctuation", Config{NoLangPostprocess: true}, profile, "가.", "00:00:01,000", "00:00:02,084"},
		{"disabled", Config{NoPostprocess: true}, profile, "가.", "00:00:01,000", "00:00:01,900"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []srt.Segment{
				{ID: 1, StartTime: "00:00:00,000", EndTime: "00:00:01,000", Lines: []string{"가."}},
				{ID: 2, StartTime: "00:00:01,000", EndTime: "00:00:01,900", Lines: []string{"1234567890123"}},
			}
			final, err := finishTranslation(context.Background(), tc.cfg, nil, src, dst, nil, rows, "", nil, tc.profile)
			if err != nil || final.segments[0].Lines[0] != tc.text || final.segments[0].EndTime != tc.first || final.segments[1].EndTime != tc.last {
				t.Fatal(err, final.segments)
			}
			if (final.timing == nil) != (tc.profile == nil || tc.cfg.NoPostprocess) {
				t.Fatal(final.timing)
			}
		})
	}
}

func TestResumeUsesSavedTiming(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in.srt")
	if err := os.WriteFile(path, []byte("1\n00:00:01,000 --> 00:00:01,900\nA\n"), 0600); err != nil {
		t.Fatal(err)
	}
	base := Config{Provider: ProviderOpenRouter, APIKey: "mock", InputPath: path, SourceLang: "ja", TargetLang: "ko", ChunkSize: 1, Concurrency: 1, TranslationRetryAttempts: 1, PromptCPL: true}
	for _, legacy := range []bool{false, true} {
		cfg := base
		cfg.OutputPath = filepath.Join(dir, "new.srt")
		if legacy {
			cfg.OutputPath = filepath.Join(dir, "legacy.srt")
		}
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				http.Error(w, "stop", 400)
				return
			}
			body, _ := io.ReadAll(r.Body)
			want := "Keep each line to 19 characters"
			if legacy {
				want = "Keep each line to 16 characters"
			}
			if !strings.Contains(string(body), want) {
				t.Error("lost saved CPL", want)
			}
			writeChatContent(t, w, `{"translations":[{"id":1,"text":"1234567890123"}]}`, 2, 3)
		}))
		defer srv.Close()
		cfg.BaseURL = srv.URL
		original, err := RunTranslation(context.Background(), cfg)
		if err == nil || original.RecoveryLogPath == "" {
			t.Fatal(original, err)
		}
		cfg.LogPath = original.RecoveryLogPath
		log, h, err := recovery.LoadSessionLogWithHash(cfg.LogPath)
		if err != nil || log.SubtitleProfile == nil {
			t.Fatal(log, err)
		}
		if legacy {
			log.SubtitleProfile = nil
		} else {
			log.SubtitleProfile.CPL, log.SubtitleProfile.CPS = 19, 10
		}
		if err := recovery.UpdateSessionLog(cfg.LogPath, log, h); err != nil {
			t.Fatal(err)
		}
		res, err := RunRepair(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := srt.Load(res.OutputPath)
		expected := "00:00:02,300"
		if legacy {
			expected = "00:00:02,083"
		}
		if err != nil || len(rows) != 1 || rows[0].EndTime != expected || (res.SubtitleTiming == nil) != legacy {
			t.Fatal(rows, res, err)
		}
	}
}
