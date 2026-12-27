package main

import (
	"fmt"
	"io"
	"os"

	"github.com/oukeidos/focst/internal/translation"
)

func printStats(provider string, u translation.UsageMetadata, t translation.Timing, model string) {
	printStatsTo(os.Stdout, provider, u, t, model)
}

func printStatsTo(w io.Writer, provider string, u translation.UsageMetadata, t translation.Timing, model string) {
	stats := translation.Summarize(provider, model, u, t)
	fmt.Fprintf(w, "\n--- Execution Stats ---\nTime: %s\nModel: %s\nProvider: %s\n", t.Elapsed, model, provider)
	if t.ServerPreparation > 0 {
		fmt.Fprintf(w, "Server preparation: %s\n", t.ServerPreparation)
	}
	if u.TotalTokenCount > 0 {
		fmt.Fprintf(w, "Tokens: In=%d, Out=%d, Total=%d, Web=%d\n", u.PromptTokenCount, u.CandidatesTokenCount, u.TotalTokenCount, u.WebSearchCount)
		fmt.Fprintf(w, "Token Details: Reasoning=%d, Cached=%d, CacheWrite=%d, PromptAudio=%d, CompletionAudio=%d\n", u.ReasoningTokenCount, u.CachedTokenCount, u.CacheWriteTokenCount, u.PromptAudioTokenCount, u.CompletionAudioTokenCount)
		if t.Elapsed > 0 {
			fmt.Fprintf(w, "Output Throughput: %.2f tok/s (out/run time)\nTotal Throughput: %.2f tok/s (in+out/run time)\n", stats.OutputRate, stats.TotalRate)
		}
	}
	fmt.Fprintln(w, stats.Cost())
	if u.CostReported && u.CostUnavailable {
		fmt.Fprintln(w, "Some requests did not report a cost.")
	}
	if u.UpstreamInferenceCost != 0 {
		fmt.Fprintf(w, "Upstream inference: $%.8f\n", u.UpstreamInferenceCost)
	}
}
