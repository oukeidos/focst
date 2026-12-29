package residue

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/oukeidos/focst/internal/apperrors"
	"github.com/oukeidos/focst/internal/srt"
	"github.com/oukeidos/focst/internal/translation"
)

type JSONCompleter interface {
	CompleteJSONWithOptions(ctx context.Context, systemPrompt, userPrompt string, schema map[string]any, opts translation.TextCompletionOptions) (*translation.TextCompletion, error)
}

type repairResponse struct {
	ID         int    `json:"id"`
	SourceText string `json:"source_text"`
	Text       string `json:"text"`
}

type repairPrompt struct {
	TargetLanguage  string                `json:"target_language"`
	CurrentID       int                   `json:"current_id"`
	DetectedResidue []string              `json:"detected_residue"`
	Segments        []repairPromptSegment `json:"segments"`
}

type repairPromptSegment struct {
	ID         int    `json:"id"`
	Role       string `json:"role"`
	SourceText string `json:"source_text"`
	Text       string `json:"text"`
}

func Repair(ctx context.Context, client JSONCompleter, sourceSegments, translatedSegments []srt.Segment, artifact Artifact, cfg RepairOptions) (RepairResult, error) {
	if err := validateAligned(sourceSegments, translatedSegments); err != nil {
		return RepairResult{}, err
	}
	scripts, err := scriptsFromArtifact(artifact)
	if err != nil {
		return RepairResult{}, err
	}
	cfg = normalizeRepairOptions(cfg)
	out := make([]srt.Segment, len(translatedSegments))
	copy(out, translatedSegments)
	sourceByID := segmentIndex(sourceSegments)
	targetByID := segmentIndex(out)
	targetPosByID := segmentPositionIndex(out)
	result := RepairResult{Segments: out}
	temperature := DefaultTemperature
	opts := translation.TextCompletionOptions{
		MaxTokens:   cfg.MaxTokens,
		Temperature: &temperature,
	}
	for i, candidate := range artifact.Candidates {
		if ctx.Err() != nil {
			break
		}
		if cfg.OnProgress != nil {
			cfg.OnProgress(i, len(artifact.Candidates))
		}
		source, ok := sourceByID[candidate.ID]
		if !ok {
			result.Records = append(result.Records, RepairRecord{ID: candidate.ID, SourceText: candidate.SourceText, Before: candidate.CurrentText, Residues: candidate.Residues, Status: "rejected", Reason: "unknown_source_id"})
			continue
		}
		target, ok := targetByID[candidate.ID]
		if !ok {
			result.Records = append(result.Records, RepairRecord{ID: candidate.ID, SourceText: candidate.SourceText, Before: candidate.CurrentText, Residues: candidate.Residues, Status: "rejected", Reason: "unknown_target_id"})
			continue
		}
		sourceText := strings.Join(source.Lines, "\n")
		before := strings.Join(target.Lines, "\n")
		prompt, err := buildRepairUserPrompt(sourceSegments, out, candidate.ID, candidate.Residues, cfg.TargetLanguage.PromptName())
		if err != nil {
			result.Records = append(result.Records, RepairRecord{ID: candidate.ID, SourceText: sourceText, Before: before, Residues: candidate.Residues, Status: "error", Reason: err.Error()})
			continue
		}
		started := time.Now()
		requestCtx := ctx
		cancel := func() {}
		if cfg.Timeout > 0 {
			requestCtx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		}
		result.Requests++
		completion, err := client.CompleteJSONWithOptions(requestCtx, repairSystemPrompt(), prompt, repairSchema(candidate.ID, sourceText), opts)
		cancel()
		record := RepairRecord{ID: candidate.ID, SourceText: sourceText, Before: before, Residues: candidate.Residues, LatencyMS: time.Since(started).Milliseconds()}
		if completion != nil {
			record.Usage = completion.Usage
			result.Usage = addUsage(result.Usage, completion.Usage)
		} else if err == nil {
			err = fmt.Errorf("empty cleanup response")
		}
		if err != nil {
			record.Status, record.Reason = "error", apperrors.PublicMessage(err)
			result.Records = append(result.Records, record)
			result.RequestErrors++
			kind, _ := apperrors.KindOf(err)
			if result.RequestError == nil || kind == apperrors.KindAuth {
				result.RequestError = err
			}
			if kind == apperrors.KindAuth {
				break // Every remaining candidate would use the same credentials.
			}
			continue
		}
		proposed, status, reason, hits := validateRepairResponse(completion.Content, candidate, sourceText, before, scripts, cfg.ProtectedRenderings)
		record.Proposed = proposed
		record.Status = status
		record.Reason = reason
		record.GuardHits = hits
		if status == "accepted" {
			pos := targetPosByID[candidate.ID]
			out[pos].Lines = strings.Split(proposed, "\n")
			targetByID[candidate.ID] = out[pos]
		}
		result.Records = append(result.Records, record)
	}
	result.Segments = out
	return result, nil
}

func Apply(translated []srt.Segment, records []RepairRecord) []srt.Segment {
	if len(records) == 0 {
		return translated
	}
	accepted := map[int]string{}
	for _, record := range records {
		if record.Status == "accepted" {
			accepted[record.ID] = record.Proposed
		}
	}
	out := make([]srt.Segment, len(translated))
	copy(out, translated)
	for i := range out {
		if text, ok := accepted[out[i].ID]; ok {
			out[i].Lines = strings.Split(text, "\n")
		}
	}
	return out
}

func normalizeRepairOptions(cfg RepairOptions) RepairOptions {
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = DefaultRepairMaxTokens
	}
	if cfg.ProtectedRenderings == nil {
		cfg.ProtectedRenderings = map[string]string{}
	}
	return cfg
}

func scriptsFromArtifact(artifact Artifact) ([]Script, error) {
	if len(artifact.Config.SelectedScripts) == 0 {
		return nil, nil
	}
	return scriptsFromNames(artifact.Config.SelectedScripts)
}

func scriptsFromNames(names []string) ([]Script, error) {
	scripts := make([]Script, 0, len(names))
	for _, name := range names {
		resolved, table, ok := lookupScript(name)
		if !ok {
			return nil, fmt.Errorf("unsupported residue script in artifact: %s", name)
		}
		scripts = append(scripts, Script{Name: resolved, Table: table})
	}
	sort.Slice(scripts, func(i, j int) bool { return scripts[i].Name < scripts[j].Name })
	return scripts, nil
}

func buildRepairUserPrompt(sourceSegments, translatedSegments []srt.Segment, currentID int, residues []string, targetLanguageName string) (string, error) {
	sourceByID := segmentIndex(sourceSegments)
	targetByID := segmentIndex(translatedSegments)
	current, ok := sourceByID[currentID]
	if !ok {
		return "", fmt.Errorf("unknown current source id: %d", currentID)
	}
	if _, ok := targetByID[currentID]; !ok {
		return "", fmt.Errorf("unknown current target id: %d", currentID)
	}
	ids := []int{currentID - 1, currentID, currentID + 1}
	roles := map[int]string{
		currentID - 1: "previous",
		currentID:     "current",
		currentID + 1: "next",
	}
	payload := repairPrompt{
		TargetLanguage:  targetLanguageName,
		CurrentID:       current.ID,
		DetectedResidue: append([]string(nil), residues...),
	}
	for _, id := range ids {
		source, sourceOK := sourceByID[id]
		target, targetOK := targetByID[id]
		if !sourceOK || !targetOK {
			continue
		}
		payload.Segments = append(payload.Segments, repairPromptSegment{
			ID:         id,
			Role:       roles[id],
			SourceText: strings.Join(source.Lines, "\n"),
			Text:       strings.Join(target.Lines, "\n"),
		})
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to encode residue repair prompt: %w", err)
	}
	return string(data), nil
}

func repairSystemPrompt() string {
	return strings.Join([]string{
		"Fix only untranslated source-language residue in the current target subtitle.",
		"Use the neighboring rows only to understand context.",
		"Do not polish style.",
		"Do not rewrite unrelated wording.",
		"Keep exactly the same line breaks and speaker markers in the current translation. Copy lines without residue verbatim.",
		"Return only the corrected current row.",
	}, "\n")
}

func repairSchema(id int, sourceText string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"id", "source_text", "text"},
		"properties": map[string]any{
			"id": map[string]any{
				"type":  "integer",
				"const": id,
			},
			"source_text": map[string]any{
				"type":  "string",
				"const": sourceText,
			},
			"text": map[string]any{
				"type":      "string",
				"minLength": 1,
			},
		},
	}
}

func validateRepairResponse(content string, candidate Candidate, sourceText, before string, scripts []Script, protected map[string]string) (string, string, string, []string) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &raw); err != nil {
		return "", "rejected", "parse_failed: " + err.Error(), nil
	}
	for key := range raw {
		switch key {
		case "id", "source_text", "text":
		default:
			return "", "rejected", "unexpected_field: " + key, nil
		}
	}
	var response repairResponse
	if err := json.Unmarshal([]byte(content), &response); err != nil {
		return "", "rejected", "parse_failed: " + err.Error(), nil
	}
	proposed := strings.TrimSpace(strings.ReplaceAll(response.Text, "\r\n", "\n"))
	switch {
	case response.ID != candidate.ID:
		return proposed, "rejected", "id_mismatch", nil
	case response.SourceText != sourceText:
		return proposed, "rejected", "source_text_mismatch", nil
	case proposed == "":
		return proposed, "rejected", "empty_text", nil
	case proposed == before:
		return proposed, "unchanged", "unchanged_text", nil
	}
	if !sameLayout(before, proposed, scripts) {
		return proposed, "rejected", "line_or_speaker_changed", nil
	}
	if FilterSelectedScripts(proposed, scripts) != "" {
		return proposed, "rejected", "residue_remaining", nil
	}
	if hits := protectedRenderingLosses(before, proposed, protected); len(hits) > 0 {
		return proposed, "rejected", "protected_rendering_removed", hits
	}
	return proposed, "accepted", "", nil
}

func protectedRenderingLosses(before, after string, protected map[string]string) []string {
	if len(protected) == 0 {
		return nil
	}
	var hits []string
	for source, target := range protected {
		target = strings.TrimSpace(target)
		if target == "" {
			continue
		}
		if strings.Contains(before, target) && !strings.Contains(after, target) {
			hits = append(hits, fmt.Sprintf("%s -> %s", source, target))
		}
	}
	sort.Strings(hits)
	return hits
}

func segmentIndex(segments []srt.Segment) map[int]srt.Segment {
	out := make(map[int]srt.Segment, len(segments))
	for _, segment := range segments {
		out[segment.ID] = segment
	}
	return out
}

func segmentPositionIndex(segments []srt.Segment) map[int]int {
	out := make(map[int]int, len(segments))
	for i, segment := range segments {
		out[segment.ID] = i
	}
	return out
}

func addUsage(a, b translation.UsageMetadata) translation.UsageMetadata {
	return translation.AddUsage(a, b)
}

// A correction must stay on the affected line. In dialogue, preserve the
// speaker prefix and the text on both sides of each untranslated fragment.
func sameLayout(before, after string, scripts []Script) bool {
	old, next := strings.Split(before, "\n"), strings.Split(after, "\n")
	if len(old) != len(next) || strings.ContainsAny(after, "\r\u2028\u2029") || strings.Contains(after, "\\n") {
		return false
	}
	marker := func(s string) string {
		s = strings.TrimSpace(s)
		return s[:len(s)-len(strings.TrimLeft(s, "-–—―−•・"))]
	}
	for i, line := range old {
		if strings.TrimSpace(next[i]) == "" || marker(line) != marker(next[i]) {
			return false
		}
		if line == next[i] {
			continue
		}
		if FilterSelectedScripts(line, scripts) == "" {
			return false
		}
		if len(old) > 1 {
			// Require the unmodified parts on this same line, in order.
			rest := next[i]
			for _, part := range strings.FieldsFunc(line, func(r rune) bool { return FilterSelectedScripts(string(r), scripts) != "" }) {
				if strings.TrimSpace(part) == "" {
					continue
				}
				_, tail, ok := strings.Cut(rest, part)
				if !ok {
					return false
				}
				rest = tail
			}
		}
	}
	return true
}
