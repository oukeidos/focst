package apperrors

import (
	"net/http"
	"strings"
	"time"
)

// HTTP keeps retry and abort decisions independent of provider-specific messages.
// Some SDKs expose the status but not the response headers.
func HTTP(status int, header http.Header, message string, cause error) error {
	kind := KindBadRequest
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		kind = KindAuth
	case status == http.StatusTooManyRequests:
		kind = KindRateLimit
	case status == http.StatusRequestTimeout || status >= 500 && status < 600:
		kind = KindTransient
	}
	err := New(kind, message, cause)
	if IsRetryable(err) {
		return withRetryAfter(err, parseRetryAfter(header.Get("Retry-After"), time.Now()))
	}
	return err
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := time.ParseDuration(value + "s"); err == nil {
		if seconds > 0 {
			return seconds
		}
		return 0
	}
	if when, err := http.ParseTime(value); err == nil {
		if delay := when.Sub(now); delay > 0 {
			return delay
		}
	}
	return 0
}
