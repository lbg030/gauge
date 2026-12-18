package main

// Claude: the 5-hour and weekly limits of the account Claude Code is signed in
// with. Claude Code keeps its sign-in in ~/.claude/.credentials.json
// (claudeAiOauth); the access token is used only for the usage request below,
// is never stored or logged, and is never refreshed here (refreshing rotates
// the token Claude Code itself holds). When it has expired, Gauge has Claude
// Code renew it (claude_renew.go).
//
// The answer has the same buckets as claude.ai's own usage endpoint:
// five_hour / seven_day {utilization (percent used), resets_at}.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const claudeUsageURL = "https://api.anthropic.com/api/oauth/usage"

type claudeCreds struct {
	ClaudeAiOauth *struct {
		AccessToken      string `json:"accessToken"`
		ExpiresAt        int64  `json:"expiresAt"` // Unix ms
		SubscriptionType string `json:"subscriptionType"`
		RateLimitTier    string `json:"rateLimitTier"`
	} `json:"claudeAiOauth"`
}

type claudeBucket struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

func claudeCredsPath() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".credentials.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", ".credentials.json")
}

var maxTier = regexp.MustCompile(`max_(5|20)x`)

// claudePlan: a fixed label from Claude Code's subscriptionType / rateLimitTier.
func claudePlan(subscription, tier string) string {
	switch strings.ToLower(subscription) {
	case "max":
		if m := maxTier.FindStringSubmatch(strings.ToLower(tier)); m != nil {
			return "Max " + m[1] + "x"
		}
		return "Max"
	case "pro":
		return "Pro"
	case "team":
		return "Team"
	case "enterprise":
		return "Enterprise"
	}
	return ""
}

func collectClaude(ctx context.Context, client *http.Client, credsPath, url string, now time.Time) (Provider, error) {
	p := Provider{ID: "claude", Name: "Claude", Source: "src_claude_code"}
	raw, err := os.ReadFile(credsPath)
	if errors.Is(err, os.ErrNotExist) {
		return p, fail(ErrNotInstalled, "no Claude Code sign-in file")
	}
	if err != nil {
		return p, fail(ErrNotLoggedIn, "Claude Code sign-in file unreadable")
	}
	var creds claudeCreds
	if json.Unmarshal(raw, &creds) != nil || creds.ClaudeAiOauth == nil || creds.ClaudeAiOauth.AccessToken == "" {
		return p, fail(ErrNotLoggedIn, "Claude Code is not signed in with a Claude account")
	}
	o := creds.ClaudeAiOauth
	p.Plan = claudePlan(o.SubscriptionType, o.RateLimitTier)
	if o.ExpiresAt > 0 && time.UnixMilli(o.ExpiresAt).Before(now) {
		return p, fail(ErrTokenExpired, "Claude Code sign-in expired")
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+o.AccessToken)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "gauge/"+version)
	body, err := doJSON(client, req)
	if err != nil {
		return p, err
	}
	limits, err := claudeLimits(body, now)
	if err != nil {
		return p, err
	}
	p.Limits = limits
	return p, nil
}

func claudeLimits(body []byte, now time.Time) ([]Limit, error) {
	var buckets map[string]json.RawMessage
	if err := json.Unmarshal(body, &buckets); err != nil {
		return nil, fail(ErrParse, "usage answer is not a JSON object")
	}
	read := func(key, id, window string) (Limit, bool) {
		rawBucket, ok := buckets[key]
		if !ok || string(rawBucket) == "null" {
			return Limit{}, false
		}
		var b claudeBucket
		if json.Unmarshal(rawBucket, &b) != nil {
			return Limit{}, false
		}
		l := Limit{ID: id, Label: id, Window: window}
		if b.Utilization != nil {
			l.RemainingPct = pct(100 - *b.Utilization)
		}
		if t, err := time.Parse(time.RFC3339, b.ResetsAt); err == nil {
			l.ResetsAt = isoOrEmpty(t, now)
		}
		return l, true
	}
	// The 5-hour entry is always listed (nil when unreadable): leaving it out
	// would read as "no 5-hour limit" and promote the weekly one.
	five, ok := read("five_hour", "5h", "5h")
	if !ok {
		five = Limit{ID: "5h", Label: "5h", Window: "5h"}
	}
	limits := []Limit{five}
	if l, ok := read("seven_day", "weekly", "weekly"); ok {
		limits = append(limits, l)
	}
	for _, extra := range []struct{ key, id string }{{"seven_day_opus", "weekly_opus"}, {"seven_day_sonnet", "weekly_sonnet"}} {
		if l, ok := read(extra.key, extra.id, "weekly"); ok && l.RemainingPct != nil {
			limits = append(limits, l)
		}
	}
	if five.RemainingPct == nil && (len(limits) < 2 || limits[1].RemainingPct == nil) {
		return nil, fail(ErrParse, "usage answer has no five_hour / seven_day utilization")
	}
	return limits, nil
}

// doJSON sends req and returns the body of a 2xx answer. Bodies of failed
// answers are not kept: they can carry account details.
// retryAfter reads a Retry-After header: seconds, or an HTTP date.
func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

func doJSON(client *http.Client, req *http.Request) ([]byte, error) {
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fail(ErrTimeout, "no answer in time from "+req.URL.Host)
		}
		return nil, fail(ErrNetwork, "could not reach "+req.URL.Host)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		e := fail(ErrRateLimited, req.URL.Host+" answered "+resp.Status)
		e.RetryAfter = retryAfter(resp.Header.Get("Retry-After"), time.Now())
		return nil, e
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fail(ErrTokenExpired, req.URL.Host+" refused the sign-in ("+resp.Status+")")
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, fail(ErrHTTP, req.URL.Host+" answered "+resp.Status)
	case err != nil:
		return nil, fail(ErrNetwork, "answer from "+req.URL.Host+" was cut off")
	}
	return body, nil
}
