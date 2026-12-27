package gemini

import (
	"errors"
	"fmt"

	"github.com/oukeidos/focst/internal/apperrors"
	"google.golang.org/genai"
)

func classifyGeminiError(err error) error {
	if err == nil {
		return nil
	}

	wrapped := fmt.Errorf("gemini generate content failed: %w", err)

	var gerr genai.APIError
	if errors.As(err, &gerr) {
		msg := fmt.Sprintf("Gemini API error (%d).", gerr.Code)
		switch gerr.Code {
		case 400:
			msg = "Gemini request rejected (400)."
		case 404:
			msg = "Gemini model not found or no access (404)."
		case 401, 403:
			msg = fmt.Sprintf("Gemini authentication/authorization failed (%d).", gerr.Code)
		case 429:
			msg = "Gemini rate limit exceeded (429). Please try again later."
		default:
			if gerr.Code >= 500 {
				msg = fmt.Sprintf("Gemini service temporary error (%d). Please retry.", gerr.Code)
			}
		}
		return apperrors.HTTP(gerr.Code, nil, msg, wrapped)
	}
	// Non-HTTP transport/runtime failures (DNS, socket, timeout, etc.)
	// should be retried because they are usually transient.
	return apperrors.New(apperrors.KindTransient, "Gemini request failed due to a temporary network/runtime error.", wrapped)
}
