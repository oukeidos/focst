package recovery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/oukeidos/focst/internal/chunker"
	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/glossary"
	"github.com/oukeidos/focst/internal/language"
	"github.com/oukeidos/focst/internal/openrouter"
	"github.com/oukeidos/focst/internal/srt"
)

// RequestSettings contains replayable request controls, never credentials.
type RequestSettings struct {
	Instructions        string                       `json:"instructions,omitempty"`
	PromptVersion       string                       `json:"prompt_version,omitempty"`
	LocalProfile        string                       `json:"local_profile,omitempty"`
	LocalSettings       string                       `json:"local_settings,omitempty"`
	GeminiThinkingLevel string                       `json:"gemini_thinking_level,omitempty"`
	Reasoning           *openrouter.ReasoningOptions `json:"reasoning,omitempty"`
	SourceEcho          bool                         `json:"source_echo"`
	TranslationTimeout  time.Duration                `json:"translation_timeout_ns"`
	RetryAttempts       int                          `json:"retry_attempts"`
	RetryBaseBackoff    time.Duration                `json:"retry_base_backoff_ns"`
	RetryMaxBackoff     time.Duration                `json:"retry_max_backoff_ns"`
	RetryJitter         time.Duration                `json:"retry_jitter_ns"`
}

// SubtitleProfile pins the effective subtitle settings for a new job. A
// missing profile identifies an older v8 job, even after a second interruption.
type SubtitleProfile struct {
	Version    string             `json:"version"`
	CPL        int                `json:"cpl"`
	CPS        int                `json:"cps"`
	Adaptation language.Operation `json:"adaptation,omitempty"`
}

func ProfileFor(source, target language.Language) *SubtitleProfile {
	return &SubtitleProfile{Version: srt.TimingVersion, CPL: target.DefaultCPL, CPS: target.DefaultCPS, Adaptation: source.Adaptation(target)}
}

// SessionLog stores the state of a translation session for later repair.
type SessionLog struct {
	SubtitleProfile   *SubtitleProfile `json:"subtitle_profile,omitempty"`
	ResidueDetectOnly bool             `json:"residue_detect_only,omitempty"`
	ResidueScripts    string           `json:"residue_scripts,omitempty"`
	ResidueCandidates string           `json:"residue_candidates,omitempty"`
	ResidueReport     string           `json:"residue_report,omitempty"`
	// Empty for older v8 jobs, "absent" before the first partial write.
	OutputHash string `json:"output_hash,omitempty"`

	NamesID           string           `json:"names_id,omitempty"`
	ChunkStates       []string         `json:"chunk_states,omitempty"`
	PromptCPL         bool             `json:"prompt_cpl,omitempty"`
	TemporaryGlossary bool             `json:"temporary_glossary,omitempty"`
	RequestSettings   *RequestSettings `json:"request_settings,omitempty"`

	LogVersion            int                `json:"log_version"`
	InputPath             string             `json:"input_path"`
	OutputPath            string             `json:"output_path"`
	InputHash             string             `json:"input_hash"`
	SegmentsChecksum      string             `json:"segments_checksum"`
	Model                 string             `json:"model"`
	Provider              string             `json:"provider"`
	BaseURL               string             `json:"base_url"`
	MaxTokens             int                `json:"max_tokens"`
	NamesPath             string             `json:"names_path,omitempty"`
	GlossaryPath          string             `json:"glossary_path,omitempty"`
	GlossaryChecksum      string             `json:"glossary_checksum,omitempty"`
	GlossaryPromptVersion string             `json:"glossary_prompt_version,omitempty"`
	GlossaryOverrideCount int                `json:"glossary_override_count,omitempty"`
	ChunkSize             int                `json:"chunk_size"`
	ContextSize           int                `json:"context_size"`
	SentenceAwareChunks   bool               `json:"sentence_aware_chunks,omitempty"`
	MinChunkSize          int                `json:"min_chunk_size,omitempty"`
	MaxChunkSize          int                `json:"max_chunk_size,omitempty"`
	ChunkBoundaryPlanner  string             `json:"chunk_boundary_planner,omitempty"`
	ChunkPlan             *chunker.ChunkPlan `json:"chunk_plan,omitempty"`
	Concurrency           int                `json:"concurrency"`
	NoPreprocess          bool               `json:"no_preprocess"`
	NoPostprocess         bool               `json:"no_postprocess"`
	NoLangPreprocess      bool               `json:"no_lang_preprocess"`
	NoLangPostprocess     bool               `json:"no_lang_postprocess"`
	SourceLang            string             `json:"source_lang"`
	TargetLang            string             `json:"target_lang"`
	FailedChunks          []int              `json:"failed_chunks"`
	TotalChunks           int                `json:"total_chunks"`
	Status                string             `json:"status"` // "Success", "Partial Success", "Failure"
	StatusReason          string             `json:"status_reason,omitempty"`
}

const CurrentLogVersion = 8

func PromptVersion(provider string, cpl bool) string {
	if provider == "local" {
		return "L3"
	}
	if cpl {
		return "D"
	}
	return "C"
}

// PromptVersionForPair keeps the original C/D/L3 identifiers for all
// pre-existing jobs. New adaptations use a distinct output instruction.
func PromptVersionForPair(provider string, cpl bool, source, target string) string {
	version := PromptVersion(provider, cpl)
	if language.ByCode(source).Adaptation(language.ByCode(target)) != "" {
		version += "-adapt1"
	}
	return version
}

// Version the additional block so older builds cannot silently drop it on resume.
func TranslationPromptVersion(provider string, cpl bool, source, target, instructions string) string {
	version := PromptVersionForPair(provider, cpl, source, target)
	if strings.TrimSpace(instructions) != "" {
		version += "-instructions1"
	}
	return version
}

// Validate checks if the session log is consistent and safe to resume.
func (log *SessionLog) Validate() error {
	if log.LogVersion != CurrentLogVersion {
		return fmt.Errorf("unsupported log_version %d (expected %d), resume in the original version or start a new translation", log.LogVersion, CurrentLogVersion)
	}
	switch log.Provider {
	case "openrouter", "local":
	case "openai", "gemini":
		if log.GlossaryPath != "" && log.GlossaryPromptVersion != glossary.CloudPromptVersion {
			return fmt.Errorf("invalid %s recovery settings", log.Provider)
		}
	default:
		return fmt.Errorf("unknown recovery provider %q", log.Provider)
	}
	if log.ResidueDetectOnly && log.ResidueScripts == "" {
		return fmt.Errorf("missing residue scripts for detection")
	}
	for _, path := range []string{log.ResidueReport, log.ResidueCandidates} {
		if path != "" && (log.ResidueScripts == "" || !filepath.IsLocal(path) || filepath.Clean(path) == ".") {
			return fmt.Errorf("invalid recovery residue output path")
		}
	}
	if log.RequestSettings == nil {
		return fmt.Errorf("recovery log has no request_settings")
	}
	if log.RequestSettings.SourceEcho != (log.Provider == "local") || log.PromptCPL && log.Provider == "local" {
		return fmt.Errorf("recovery layout does not match %s mode", log.Provider)
	}
	want := TranslationPromptVersion(log.Provider, log.PromptCPL, log.SourceLang, log.TargetLang, log.RequestSettings.Instructions)
	version := log.RequestSettings.PromptVersion
	if version == "" {
		version = PromptVersion(log.Provider, log.PromptCPL)
	}
	if version != want {
		return fmt.Errorf("incompatible translation prompt %q", version)
	}
	if log.InputPath == "" {
		return fmt.Errorf("input_path is empty")
	}
	if filepath.IsAbs(log.InputPath) {
		return fmt.Errorf("input_path must be relative, not absolute: %s", log.InputPath)
	}
	if log.OutputPath == "" {
		return fmt.Errorf("output_path is empty")
	}
	// Security: Reject absolute paths (must be relative to log file)
	if filepath.IsAbs(log.OutputPath) {
		return fmt.Errorf("output_path must be relative, not absolute: %s", log.OutputPath)
	}
	// Security: Reject path traversal attempts
	clean := filepath.Clean(log.OutputPath)
	if strings.HasPrefix(clean, "..") {
		return fmt.Errorf("output_path cannot traverse parent directories: %s", log.OutputPath)
	}
	if log.NamesPath != "" {
		if filepath.IsAbs(log.NamesPath) {
			return fmt.Errorf("names_path must be relative, not absolute: %s", log.NamesPath)
		}
	}
	if log.GlossaryPath != "" {
		if filepath.IsAbs(log.GlossaryPath) {
			return fmt.Errorf("glossary_path must be relative, not absolute: %s", log.GlossaryPath)
		}
		if log.GlossaryChecksum == "" {
			return fmt.Errorf("glossary_checksum is required when glossary_path is set")
		}
		if !strings.HasPrefix(log.GlossaryChecksum, "sha256:") {
			return fmt.Errorf("invalid glossary_checksum: %s", log.GlossaryChecksum)
		}
	}
	if log.InputHash == "" {
		return fmt.Errorf("input_hash is empty")
	}
	if !strings.HasPrefix(log.InputHash, "sha256:") {
		return fmt.Errorf("invalid input_hash: %s", log.InputHash)
	}
	if log.SegmentsChecksum == "" {
		return fmt.Errorf("segments_checksum is empty")
	}
	if !strings.HasPrefix(log.SegmentsChecksum, "sha256:") {
		return fmt.Errorf("invalid segments_checksum: %s", log.SegmentsChecksum)
	}
	if log.ChunkSize <= 0 || log.ChunkSize > 200 {
		return fmt.Errorf("invalid chunk_size: %d", log.ChunkSize)
	}
	if log.Concurrency <= 0 || log.Concurrency > 20 {
		return fmt.Errorf("invalid concurrency: %d", log.Concurrency)
	}
	if log.ContextSize < 0 || log.ContextSize > 20 {
		return fmt.Errorf("invalid context_size: %d", log.ContextSize)
	}
	if log.SentenceAwareChunks {
		if log.MinChunkSize <= 0 {
			return fmt.Errorf("invalid min_chunk_size: %d", log.MinChunkSize)
		}
		if log.MaxChunkSize <= 0 {
			return fmt.Errorf("invalid max_chunk_size: %d", log.MaxChunkSize)
		}
		if log.MinChunkSize > log.MaxChunkSize {
			return fmt.Errorf("invalid chunk range: min_chunk_size %d > max_chunk_size %d", log.MinChunkSize, log.MaxChunkSize)
		}
		if log.ChunkBoundaryPlanner != "deterministic" {
			return fmt.Errorf("invalid chunk_boundary_planner: %s", log.ChunkBoundaryPlanner)
		}
		if log.ChunkPlan == nil {
			return fmt.Errorf("chunk_plan is required for sentence-aware repair")
		}
	}
	if log.TotalChunks <= 0 {
		return fmt.Errorf("invalid total_chunks: %d", log.TotalChunks)
	}
	if log.ChunkPlan != nil && len(log.ChunkPlan.Chunks) != log.TotalChunks {
		return fmt.Errorf("chunk_plan length mismatch: expected %d, got %d", log.TotalChunks, len(log.ChunkPlan.Chunks))
	}
	if log.ChunkPlan != nil {
		expectedStart := 0
		for i, chunk := range log.ChunkPlan.Chunks {
			if chunk.Index != i {
				return fmt.Errorf("chunk_plan index mismatch at %d: got %d", i, chunk.Index)
			}
			if chunk.StartIndex != expectedStart {
				return fmt.Errorf("chunk_plan start mismatch at %d: got %d, want %d", i, chunk.StartIndex, expectedStart)
			}
			if chunk.EndIndex <= chunk.StartIndex {
				return fmt.Errorf("chunk_plan empty or invalid range at %d: %d..%d", i, chunk.StartIndex, chunk.EndIndex)
			}
			expectedStart = chunk.EndIndex
		}
	}
	if len(log.FailedChunks) == 0 {
		return fmt.Errorf("failed_chunks list is empty")
	}
	failed := map[int]bool{}
	for _, idx := range log.FailedChunks {
		if failed[idx] {
			return fmt.Errorf("duplicate failed chunk %d", idx)
		}
		failed[idx] = true
		if idx < 0 || idx >= log.TotalChunks {
			return fmt.Errorf("failed chunk index out of range: %d", idx)
		}
	}
	if len(log.ChunkStates) > 0 {
		if len(log.ChunkStates) != log.TotalChunks {
			return fmt.Errorf("inconsistent chunk state count")
		}
		for i, state := range log.ChunkStates {
			switch state {
			case "completed", "failed", "interrupted", "pending":
			default:
				return fmt.Errorf("unknown state for chunk %d", i)
			}
			if failed[i] == (state == "completed") {
				return fmt.Errorf("inconsistent state for chunk %d", i)
			}
		}
	}
	if _, ok := language.GetLanguage(log.SourceLang); !ok {
		return fmt.Errorf("unsupported source language: %s", log.SourceLang)
	}
	if _, ok := language.GetLanguage(log.TargetLang); !ok {
		return fmt.Errorf("unsupported target language: %s", log.TargetLang)
	}
	if p := log.SubtitleProfile; p != nil {
		src, dst, err := language.Pair(log.SourceLang, log.TargetLang)
		if err != nil {
			return err
		}
		if p.Version != srt.TimingVersion || p.CPL < 1 || p.CPS < 1 || p.Adaptation != src.Adaptation(dst) {
			return fmt.Errorf("invalid or unsupported subtitle profile %q", p.Version)
		}
	}
	if log.Model == "" {
		return fmt.Errorf("model name is empty")
	}
	if log.MaxTokens <= 0 {
		return fmt.Errorf("invalid max_tokens: %d", log.MaxTokens)
	}
	if log.Status == "" {
		return fmt.Errorf("session status is empty")
	}
	if log.StatusReason != "" && log.StatusReason != "canceled" {
		return fmt.Errorf("invalid status_reason: %s", log.StatusReason)
	}
	return nil
}

// SaveSessionLog saves the session state to a JSON file.
func SaveSessionLog(path string, log *SessionLog) error {
	if log.LogVersion == 0 {
		log.LogVersion = CurrentLogVersion
	}
	data, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		return err
	}
	return files.CreateNew(path, data, 0600)
}

// SaveSeparateSession keeps relative paths valid by staying beside the old
// log. Each log must own its own temporary glossary so either can finish first.
func SaveSeparateSession(previous string, log SessionLog) (string, error) {
	path := GenerateRecoveryPath(filepath.Join(filepath.Dir(previous), filepath.Base(log.OutputPath)))
	if log.TemporaryGlossary {
		data, err := os.ReadFile(ResolveInputPath(previous, log.GlossaryPath))
		if err != nil {
			return "", err
		}
		if fmt.Sprintf("sha256:%x", sha256.Sum256(data)) != log.GlossaryChecksum {
			return "", fmt.Errorf("temporary glossary changed during repair")
		}
		copyPath := path + ".glossary.json"
		if err := files.CreateNew(copyPath, data, 0600); err != nil {
			return "", err
		}
		log.GlossaryPath = filepath.Base(copyPath)
	}
	if err := SaveSessionLog(path, &log); err != nil {
		if log.TemporaryGlossary {
			_ = os.Remove(path + ".glossary.json")
		}
		return "", err
	}
	return path, nil
}

// GenerateRecoveryPath creates a unique filename for the recovery session log.
// Logic:
// 1. [basename]_recovery.json
// 2. [basename]_recovery_0.json ~ _9.json
// 3. [basename]_recovery_[UUIDv7].json (with collision check)
func GenerateRecoveryPath(inputPath string) string {
	dir := filepath.Dir(inputPath)
	base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))

	// Stage 1: Primary
	primary := filepath.Join(dir, fmt.Sprintf("%s_recovery.json", base))
	if _, err := os.Stat(primary); os.IsNotExist(err) {
		return primary
	}

	// Stage 2: Short Loop (0-9)
	for i := 0; i <= 9; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s_recovery_%d.json", base, i))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}

	// Stage 3: Fallback (UUID v7)
	for i := 0; i < 100; i++ {
		u, err := uuid.NewV7()
		var suffix string
		if err != nil {
			suffix = uuid.NewString()[:8]
		} else {
			suffix = u.String()
		}
		candidate := filepath.Join(dir, fmt.Sprintf("%s_recovery_%s.json", base, suffix))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}

	// Final fallback
	return filepath.Join(dir, fmt.Sprintf("%s_recovery_final_%d.json", base, os.Getpid()))
}

// LoadSessionLog loads the session state from a JSON file.
func LoadSessionLog(path string) (*SessionLog, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var log SessionLog
	if err := json.Unmarshal(data, &log); err != nil {
		return nil, err
	}
	return &log, nil
}

// LoadSessionLogWithHash loads the session log and returns a content hash.
func LoadSessionLogWithHash(path string) (*SessionLog, [32]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, [32]byte{}, err
	}
	var log SessionLog
	if err := json.Unmarshal(data, &log); err != nil {
		return nil, [32]byte{}, err
	}
	return &log, sha256.Sum256(data), nil
}

// HashFile returns a SHA-256 hash of the given file contents.
func HashFile(path string) ([32]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return [32]byte{}, err
	}
	defer file.Close()

	h := sha256.New()
	if _, err := io.Copy(h, file); err != nil {
		return [32]byte{}, err
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// HashFileHex returns a sha256-prefixed hex string of the file contents.
func HashFileHex(path string) (string, error) {
	sum, err := HashFile(path)
	if err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// CalculateStatus determines the session status based on failed and total chunks.
func CalculateStatus(failedCount, totalCount int) string {
	if failedCount == 0 {
		return "Success"
	}
	if failedCount < totalCount {
		return "Partial Success"
	}
	return "Failure"
}

// ResolveOutputPath resolves the relative output_path based on the log file location.
func ResolveOutputPath(logPath, outputPath string) string {
	if filepath.IsAbs(outputPath) {
		return outputPath
	}
	logDir := filepath.Dir(logPath)
	return filepath.Join(logDir, outputPath)
}

// ResolveInputPath resolves the relative input_path based on the log file location.
func ResolveInputPath(logPath, inputPath string) string {
	if filepath.IsAbs(inputPath) {
		return inputPath
	}
	logDir := filepath.Dir(logPath)
	return filepath.Join(logDir, inputPath)
}

// ToRelativeOutputPath converts an absolute output path to relative based on log location.
func ToRelativeOutputPath(logPath, outputPath string) (string, error) {
	rel, err := toRelativePath(logPath, outputPath)
	if err != nil {
		return "", err
	}
	// Security check: output path should not traverse parent directories.
	if strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("output path is not within log directory")
	}
	return rel, nil
}

// ToRelativeInputPath converts an absolute input path to relative based on log location.
func ToRelativeInputPath(logPath, inputPath string) (string, error) {
	return toRelativePath(logPath, inputPath)
}

func toRelativePath(logPath, targetPath string) (string, error) {
	logDir := filepath.Dir(logPath)
	absLogDir, err := filepath.Abs(logDir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absLogDir, absTarget)
	if err != nil {
		return "", err
	}
	return rel, nil
}

// UpdateSessionLog replaces an existing session only if its content still matches.
func UpdateSessionLog(path string, log *SessionLog, expectedHash [32]byte) error {
	if err := files.RejectSymlinkPath(path); err != nil {
		return err
	}
	hash, err := HashFile(path)
	if err != nil {
		return err
	}
	if hash != expectedHash {
		return fmt.Errorf("session log changed during repair")
	}
	data, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		return err
	}
	return files.AtomicWrite(path, append(data, '\n'), 0600)
}
