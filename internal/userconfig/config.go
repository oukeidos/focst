package userconfig

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/metadata"
)

const (
	EnvLlamaServerBin = "FOCST_LLAMA_SERVER_BIN"
	EnvModelPath      = "FOCST_LLAMA_MODEL_PATH"
	EnvCtxSize        = "FOCST_LLAMA_CTX_SIZE"
	EnvParallel       = "FOCST_LLAMA_PARALLEL"
)

// LocalConfig stores user-specific local llama.cpp defaults.
type LocalConfig struct {
	LlamaServerBin string   `json:"llama_server_bin,omitempty"`
	ModelPath      string   `json:"model_path,omitempty"`
	Model          string   `json:"model,omitempty"`
	CtxSize        int      `json:"ctx_size,omitempty"`
	Parallel       int      `json:"parallel,omitempty"`
	ExtraArgs      []string `json:"extra_args,omitempty"`
}

type Config struct {
	Mode   string `json:"mode,omitempty"`
	Gemini struct {
		Model         string `json:"model,omitempty"`
		ThinkingLevel string `json:"thinking_level,omitempty"`
	} `json:"gemini"`
	OpenAI struct {
		Model           string `json:"model,omitempty"`
		ReasoningEffort string `json:"reasoning_effort,omitempty"`
	} `json:"openai"`
	OpenRouter CloudConfig `json:"openrouter"`
	Local      LocalConfig `json:"local"`
}

type CloudConfig struct {
	Model           string `json:"model,omitempty"`
	NamesModel      string `json:"names_model,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

func CheckMode(mode string) error {
	switch mode {
	case "gemini", "openrouter", "openai", "local":
		return nil
	}
	return fmt.Errorf("invalid mode %q (choose openrouter, gemini, openai or local)", mode)
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve user config dir: %w", err)
	}
	return filepath.Join(dir, "focst", "cli.json"), nil
}

func LoadDefault() (Config, string, error) {
	path, err := DefaultPath()
	if err != nil {
		return Config{}, "", err
	}
	cfg, err := Load(path)
	return cfg, path, err
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Config{}, nil
		}
		return Config{}, fmt.Errorf("failed to read config: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return Config{}, fmt.Errorf("empty CLI preferences file %s", path)
	}
	var cfg Config
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("failed to parse config %s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Config{}, fmt.Errorf("config contains trailing data")
	}
	if cfg.Mode != "" {
		if err := CheckMode(cfg.Mode); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

func Save(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := files.AtomicWrite(path, data, 0600); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}
	return nil
}

func (cfg *Config) Set(mode, key, value string, unset bool) error {
	key = strings.ReplaceAll(key, "-", "_")
	value = strings.TrimSpace(value)
	if unset {
		value = ""
	} else if value == "" {
		return fmt.Errorf("empty value, use config unset")
	}
	if key == "mode" {
		if !unset {
			if err := CheckMode(value); err != nil {
				return err
			}
		}
		cfg.Mode = value
		return nil
	}
	switch mode {
	case "gemini":
		switch key {
		case "model":
			cfg.Gemini.Model = value
			return nil
		case "thinking_level":
			if err := metadata.ValidateGeminiThinkingLevel("", value); err != nil {
				return err
			}
			cfg.Gemini.ThinkingLevel = value
			return nil
		}
	case "openai":
		switch key {
		case "model":
			cfg.OpenAI.Model = value
		case "reasoning_effort":
			switch value {
			case "", "none", "minimal", "low", "medium", "high", "xhigh":
				cfg.OpenAI.ReasoningEffort = value
			default:
				return fmt.Errorf("invalid reasoning effort %q", value)
			}
		default:
			return fmt.Errorf("unknown OpenAI option %q", key)
		}
		return nil
	case "openrouter":
		switch key {
		case "model":
			cfg.OpenRouter.Model = value
		case "names_model":
			cfg.OpenRouter.NamesModel = value
		case "reasoning_effort":
			switch value {
			case "", "max", "xhigh", "high", "medium", "low", "minimal", "none":
				cfg.OpenRouter.ReasoningEffort = value
			default:
				return fmt.Errorf("invalid reasoning effort %q", value)
			}
		default:
			return fmt.Errorf("unknown OpenRouter option %q", key)
		}
		return nil
	case "local":
		switch key {
		case "model":
			cfg.Local.Model = value
		case "llama_server_bin":
			cfg.Local.LlamaServerBin = value
		case "model_path":
			cfg.Local.ModelPath = value
		case "parallel", "ctx_size":
			n, err := strconv.Atoi(value)
			if !unset && (err != nil || n < 1) {
				return fmt.Errorf("%s must be positive", key)
			}
			if key == "parallel" {
				cfg.Local.Parallel = n
			} else {
				cfg.Local.CtxSize = n
			}
		default:
			return fmt.Errorf("unknown local option %q", key)
		}
		return nil
	}
	return fmt.Errorf("unknown %s option %q", mode, key)
}
