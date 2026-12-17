package auth

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

const (
	serviceName   = "focst"
	geminiAccount = "gemini-api-key"
	openaiAccount = "openai-api-key"
)

func account(service string) (string, error) {
	switch service {
	case "gemini":
		return geminiAccount, nil
	case "openai":
		return openaiAccount, nil
	case "openrouter":
		return "openrouter-api-key", nil
	default:
		return "", fmt.Errorf("unknown service %q", service)
	}
}
func KeychainKey(service string) (string, error) {
	name, err := account(service)
	if err != nil {
		return "", err
	}
	key, err := keyring.Get(serviceName, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("keychain unavailable: %w", err)
	}
	return strings.TrimSpace(key), nil
}
func GetKey(service string, allowEnv bool) (string, string) {
	if key, _ := KeychainKey(service); key != "" {
		return key, "Keychain"
	}
	if allowEnv {
		if key, ok := GetEnvKey(service); ok {
			return key, "Environment Variable"
		}
	}
	return "", ""
}
func SaveKey(service, key string) error {
	name, err := account(service)
	if err != nil {
		return err
	}
	return keyring.Set(serviceName, name, strings.TrimSpace(key))
}
func DeleteKey(service string) error {
	name, err := account(service)
	if err != nil {
		return err
	}
	return keyring.Delete(serviceName, name)
}
func GetStatus(service string) bool { key, _ := KeychainKey(service); return key != "" }

// PromptForAPIKey securely prompts the user for their API key.
func PromptForAPIKey(prompt string) (string, error) {
	fmt.Print(prompt)
	bytePassword, err := term.ReadPassword(int(syscall.Stdin))
	if err != nil {
		return "", err
	}
	fmt.Println() // Add newline after password input
	return strings.TrimSpace(string(bytePassword)), nil
}

// GetEnvKey retrieves the key from environment variables only.
func GetEnvKey(service string) (string, bool) {
	if _, err := account(service); err != nil {
		return "", false
	}
	envVar := strings.ToUpper(service) + "_API_KEY"
	key := strings.TrimSpace(os.Getenv(envVar))
	if key == "" {
		return "", false
	}
	return key, true
}
