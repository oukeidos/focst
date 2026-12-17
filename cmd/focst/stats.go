package main

import (
	"fmt"
	"time"

	"github.com/oukeidos/focst/internal/translation"
)

func printTextStats(usage *translation.UsageMetadata, duration time.Duration, model string) {
	fmt.Println("\n--- Execution Stats ---")
	fmt.Printf("Time: %s\n", duration)
	fmt.Printf("Model: %s\n", model)
	if usage != nil && usage.TotalTokenCount > 0 {
		fmt.Printf("Tokens: In=%d, Out=%d, Total=%d\n",
			usage.PromptTokenCount, usage.CandidatesTokenCount, usage.TotalTokenCount)
		if usage.ReasoningTokenCount > 0 ||
			usage.CachedTokenCount > 0 ||
			usage.CacheWriteTokenCount > 0 ||
			usage.PromptAudioTokenCount > 0 ||
			usage.CompletionAudioTokenCount > 0 {
			fmt.Printf("Token Details: Reasoning=%d, Cached=%d, CacheWrite=%d, PromptAudio=%d, CompletionAudio=%d\n",
				usage.ReasoningTokenCount,
				usage.CachedTokenCount,
				usage.CacheWriteTokenCount,
				usage.PromptAudioTokenCount,
				usage.CompletionAudioTokenCount)
		}
		if usage.CostUnavailable {
			if usage.CostReported {
				fmt.Printf("Cost: reported subtotal $%.8f (some requests did not report cost)\n", usage.Cost)
			} else {
				fmt.Println("Cost: not reported by OpenRouter")
			}
		} else if usage.CostReported || usage.Cost != 0 || usage.UpstreamInferenceCost != 0 {
			fmt.Printf("Cost: Total=%.8f, UpstreamInference=%.8f\n",
				usage.Cost,
				usage.UpstreamInferenceCost)
		}
		if seconds := duration.Seconds(); seconds > 0 {
			if usage.CandidatesTokenCount > 0 {
				fmt.Printf("Output Throughput: %.2f tok/s (out/run time)\n", float64(usage.CandidatesTokenCount)/seconds)
			}
			fmt.Printf("Total Throughput: %.2f tok/s (in+out/run time)\n", float64(usage.TotalTokenCount)/seconds)
		}
	}
}
