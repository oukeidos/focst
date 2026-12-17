package main

import "testing"

func TestNormalizeGeminiModel(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty uses hydrogen", input: "", want: "gemini-4-hydrogen"},
		{name: "hydrogen kept", input: "gemini-4-hydrogen", want: "gemini-4-hydrogen"},
		{name: "neon kept", input: "gemini-4-neon", want: "gemini-4-neon"},
		{name: "carbon kept", input: "gemini-4-carbon", want: "gemini-4-carbon"},
		{name: "argon falls back", input: "gemini-4-argon", want: defaultGUIModel},
		{name: "flash falls back", input: "gemini-3.8-flash", want: defaultGUIModel},
		{name: "flash lite falls back", input: "gemini-3.5-flash-lite", want: defaultGUIModel},
		{name: "pro falls back", input: "gemini-3.1-pro-preview", want: defaultGUIModel},
		{name: "old flash migrates", input: "gemini-3.7-flash", want: defaultGUIModel},
		{
			name:  "removed flash preview falls back",
			input: "gemini-3-flash-preview",
			want:  defaultGUIModel,
		},
		{
			name:  "removed legacy model falls back",
			input: "gemini-3-pro-preview",
			want:  defaultGUIModel,
		},
		{
			name:  "unknown model falls back",
			input: "unknown-model",
			want:  defaultGUIModel,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeGeminiModel(tc.input)
			if got != tc.want {
				t.Fatalf("normalizeGeminiModel(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
