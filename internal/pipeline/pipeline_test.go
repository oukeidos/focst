package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTranslation_InvalidPaths(t *testing.T) {
	tmpDir := t.TempDir()
	inPath := filepath.Join(tmpDir, "input.srt")
	os.WriteFile(inPath, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"), 0644)

	tests := []struct {
		name    string
		cfg     Config
		wantErr string
	}{
		{
			name: "Same input and output",
			cfg: Config{
				InputPath:   inPath,
				OutputPath:  inPath,
				ChunkSize:   10,
				Concurrency: 1,
				APIKey:      "test",
			},
			wantErr: "input and output files are the same",
		},
		{
			name: "Unsupported source language",
			cfg: Config{
				InputPath:   inPath,
				OutputPath:  filepath.Join(tmpDir, "out.srt"),
				SourceLang:  "invalid",
				TargetLang:  "ko",
				ChunkSize:   10,
				Concurrency: 1,
				APIKey:      "test",
			},
			wantErr: "unsupported source language",
		},
		{
			name: "Same source and target",
			cfg: Config{
				InputPath:   inPath,
				OutputPath:  filepath.Join(tmpDir, "out.srt"),
				SourceLang:  "ko",
				TargetLang:  "ko",
				ChunkSize:   10,
				Concurrency: 1,
				APIKey:      "test",
			},
			wantErr: "source and target languages must be different",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := RunTranslation(context.Background(), tt.cfg)
			if err == nil || (tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("RunTranslation() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestConfigNormalize_ConcurrencyClamp(t *testing.T) {
	tests := []struct {
		name        string
		in          int
		want        int
		wantChanged bool
	}{
		{"below_min", 0, MinConcurrency, true},
		{"above_max", MaxConcurrency + 5, MaxConcurrency, true},
		{"within_range", MinConcurrency, MinConcurrency, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Concurrency: tt.in}
			gotCfg, notes := cfg.Normalize()
			if gotCfg.Concurrency != tt.want {
				t.Fatalf("Normalize() concurrency = %d, want %d", gotCfg.Concurrency, tt.want)
			}
			if tt.wantChanged && len(notes) == 0 {
				t.Fatalf("Normalize() expected notes for clamped value")
			}
			if !tt.wantChanged && len(notes) != 0 {
				t.Fatalf("Normalize() unexpected notes for unchanged value")
			}
		})
	}
}

func TestDirectManagedLimits(t *testing.T) {
	c := Config{Provider: ProviderLocal, ChunkSize: 10, Concurrency: 1}
	c.LlamaServer.Mode = "start"
	c.LlamaServer.CtxSize = 4096
	c.LlamaServer.Parallel = 1
	c, _ = c.Normalize()
	if err := c.Validate(); err == nil {
		t.Fatal("accepted output larger than context")
	}
	c.MaxTokens = 2048
	c.Concurrency = 2
	if err := c.Validate(); err == nil {
		t.Fatal("accepted too few slots")
	}
	c.Concurrency = 1
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}
