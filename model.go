package main

import (
	"math"
	"time"
)

// Limit is one usage window of a provider (5-hour, weekly, ...).
// RemainingPct is nil when the service did not report a usable number:
// the UI shows "?" instead of a guess.
type Limit struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`  // i18n key on the UI side: "5h", "weekly", "weekly_opus", ...
	Window       string   `json:"window"` // "5h", "weekly", "monthly", "other"
	RemainingPct *float64 `json:"remaining_pct"`
	ResetsAt     string   `json:"resets_at,omitempty"` // RFC 3339, UTC
}

// Status values of a provider.
const (
	StatusOK       = "ok"
	StatusError    = "error"
	StatusLoading  = "loading"
	StatusDisabled = "disabled"
)

// Error codes the UI turns into a message and a hint (see ui/index.html).
const (
	ErrNotInstalled = "not_installed" // CLI or its login file is missing
	ErrNotLoggedIn  = "not_logged_in" // login file has no usable token
	ErrTokenExpired = "token_expired" // the service refused the token
	ErrNetwork      = "network"       // could not reach the service
	ErrHTTP         = "http"          // unexpected HTTP status
	ErrParse        = "parse"         // answer had an unexpected shape
	ErrTimeout      = "timeout"       // the CLI did not answer in time
	ErrCommand      = "command"       // the CLI failed
	ErrRateLimited  = "rate_limited"  // HTTP 429: asked too often, wait
)

// Provider is what one card in the window shows.
type Provider struct {
	ID        string  `json:"id"`     // claude, chatgpt, gemini, antigravity
	Name      string  `json:"name"`   // display name
	Plan      string  `json:"plan"`   // fixed label ("Max 5x", "Plus"), never raw server text
	Source    string  `json:"source"` // where it was read from (i18n key)
	Status    string  `json:"status"`
	Error     string  `json:"error,omitempty"`  // one of the Err* codes
	Detail    string  `json:"detail,omitempty"` // short technical detail, never a token or body
	Limits    []Limit `json:"limits"`
	UpdatedAt string  `json:"updated_at,omitempty"` // when Limits were read successfully
	CheckedAt string  `json:"checked_at,omitempty"` // when the last attempt finished
	Stale     bool    `json:"stale"`                // Limits are from an earlier, successful read
	RetryAt   string  `json:"retry_at,omitempty"`   // rate limited: no request before this time
}

// CollectError carries a code for the UI plus a short detail.
type CollectError struct {
	Code       string
	Detail     string
	RetryAfter time.Duration // from a Retry-After header; 0 when there was none
}

func (e *CollectError) Error() string { return e.Code + ": " + e.Detail }

func fail(code, detail string) *CollectError { return &CollectError{Code: code, Detail: detail} }

func pct(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil
	}
	v = math.Max(0, math.Min(100, v))
	v = math.Round(v*10) / 10
	return &v
}

// isoOrEmpty normalizes a time to RFC 3339 UTC; implausible times become "".
func isoOrEmpty(t time.Time, now time.Time) string {
	if t.IsZero() || t.Before(now.Add(-24*time.Hour)) || t.After(now.Add(400*24*time.Hour)) {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// windowOfSeconds names a window by its length.
func windowOfSeconds(seconds float64) string {
	switch {
	case seconds == 5*3600:
		return "5h"
	case seconds == 7*24*3600:
		return "weekly"
	case seconds >= 28*24*3600:
		return "monthly"
	default:
		return "other"
	}
}
