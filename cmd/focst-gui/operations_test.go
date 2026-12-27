package main

import (
	"testing"

	"github.com/oukeidos/focst/internal/pipeline"
)

func TestIsModelNotFound(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"The model `gpt-6.2-sol` does not exist or you do not have access to it.", true},
		{"code: model_not_found", true},
		{"models/gemini-3.8-flash is not found for API version v1beta, or is not supported for generateContent", true},
		{"Publisher Model foo was not found or your project does not have access to it.", true},
		{"Gemini model not found or no access (404).", true},
		{"random error", false},
	}
	for _, tc := range cases {
		if got := isModelNotFound(errString(tc.msg)); got != tc.want {
			t.Fatalf("isModelNotFound(%q) = %v, want %v", tc.msg, got, tc.want)
		}
	}
}

func TestStateForTranslationResult(t *testing.T) {
	cases := []struct {
		name   string
		status pipeline.TranslationStatus
		want   AppState
	}{
		{name: "success", status: pipeline.TranslationStatusSuccess, want: StateSuccess},
		{name: "partial_success", status: pipeline.TranslationStatusPartialSuccess, want: StatePartialSuccess},
		{name: "failure", status: pipeline.TranslationStatusFailure, want: StateFailure},
		{name: "skipped", status: pipeline.TranslationStatusSkipped, want: StateCanceled},
		{name: "unknown", status: pipeline.TranslationStatus(""), want: StateFailure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := stateForTranslationResult(pipeline.TranslationResult{Status: tc.status})
			if got != tc.want {
				t.Fatalf("stateForTranslationResult(%q) = %v, want %v", tc.status, got, tc.want)
			}
		})
	}
}

type errString string

func (e errString) Error() string { return string(e) }
