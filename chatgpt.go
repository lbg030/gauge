package main

// ChatGPT: the limits of the ChatGPT account the Codex CLI is signed in with.
// Codex keeps its sign-in in ~/.codex/auth.json (tokens.access_token,
// tokens.account_id). The usage endpoint is the one ChatGPT's own Settings >
// Usage page reads (backend-api/wham/usage); only its rate_limit windows and
// plan_type are read. The token is never logged; when it is about to expire
// Gauge renews it the way Codex does (codex_renew.go).
//
// A window's length says what it is (primary_window was the weekly one on ChatGPT Pro).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const chatgptUsageURL = "https://chatgpt.com/backend-api/wham/usage"

type codexAuth struct {
	Tokens *struct {
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	} `json:"tokens"`
}

type whamWindow struct {
	UsedPercent        *float64 `json:"used_percent"`
	LimitWindowSeconds *float64 `json:"limit_window_seconds"`
	ResetAfterSeconds  *float64 `json:"reset_after_seconds"`
	ResetAt            *float64 `json:"reset_at"` // Unix seconds
}

type whamBody struct {
	PlanType  string `json:"plan_type"`
	RateLimit *struct {
		Primary   *whamWindow `json:"primary_window"`
		Secondary *whamWindow `json:"secondary_window"`
	} `json:"rate_limit"`
}

var chatgptPlans = map[string]string{
	"free": "Free", "go": "Go", "plus": "Plus", "pro": "Pro", "team": "Team",
	"business": "Business", "enterprise": "Enterprise", "edu": "Edu",
}

func codexAuthPath() string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return filepath.Join(dir, "auth.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "auth.json")
}

func collectChatGPT(ctx context.Context, client *http.Client, authPath, url string, now time.Time) (Provider, error) {
	p := Provider{ID: "chatgpt", Name: "ChatGPT", Source: "src_codex"}
	raw, err := os.ReadFile(authPath)
	if errors.Is(err, os.ErrNotExist) {
		return p, fail(ErrNotInstalled, "no Codex sign-in file")
	}
	if err != nil {
		return p, fail(ErrNotLoggedIn, "Codex sign-in file unreadable")
	}
	var auth codexAuth
	if json.Unmarshal(raw, &auth) != nil || auth.Tokens == nil || auth.Tokens.AccessToken == "" {
		return p, fail(ErrNotLoggedIn, "Codex is not signed in with a ChatGPT account")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+auth.Tokens.AccessToken)
	if auth.Tokens.AccountID != "" {
		req.Header.Set("ChatGPT-Account-Id", auth.Tokens.AccountID)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "gauge/"+version)
	body, err := doJSON(client, req)
	if err != nil {
		return p, err
	}
	plan, limits, err := whamLimits(body, now)
	p.Plan = plan
	if err != nil {
		return p, err
	}
	p.Limits = limits
	return p, nil
}

func whamLimits(body []byte, now time.Time) (string, []Limit, error) {
	var w whamBody
	if err := json.Unmarshal(body, &w); err != nil {
		return "", nil, fail(ErrParse, "wham/usage answer is not JSON")
	}
	plan := chatgptPlans[strings.ToLower(w.PlanType)]
	if w.RateLimit == nil {
		return plan, nil, fail(ErrParse, "wham/usage has no rate_limit")
	}
	type placed struct {
		seconds float64
		limit   Limit
	}
	var list []placed
	seen := map[string]bool{}
	for _, win := range []*whamWindow{w.RateLimit.Primary, w.RateLimit.Secondary} {
		if win == nil {
			continue
		}
		// A window that can't be placed might be the 5-hour one: then no
		// other window may become the big number.
		if win.LimitWindowSeconds == nil || *win.LimitWindowSeconds <= 0 {
			return plan, nil, fail(ErrParse, "wham/usage window has no usable length")
		}
		window := windowOfSeconds(*win.LimitWindowSeconds)
		id := window
		if window == "other" {
			id = "w" + formatSeconds(*win.LimitWindowSeconds)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		l := Limit{ID: id, Label: id, Window: window}
		if win.UsedPercent != nil {
			l.RemainingPct = pct(100 - *win.UsedPercent)
		}
		switch {
		case win.ResetAt != nil:
			l.ResetsAt = isoOrEmpty(time.Unix(int64(*win.ResetAt), 0), now)
		case win.ResetAfterSeconds != nil:
			l.ResetsAt = isoOrEmpty(now.Add(time.Duration(*win.ResetAfterSeconds)*time.Second), now)
		}
		list = append(list, placed{*win.LimitWindowSeconds, l})
	}
	if len(list) == 0 {
		return plan, nil, fail(ErrParse, "wham/usage has no rate_limit window")
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].seconds < list[j].seconds })
	limits := make([]Limit, len(list))
	for i, p := range list {
		limits[i] = p.limit
	}
	if limits[0].RemainingPct == nil {
		return plan, nil, fail(ErrParse, "wham/usage primary window has no used_percent")
	}
	return plan, limits, nil
}

// formatSeconds: 86400 → "1d", 7200 → "2h", 90 → "2m" (rounded).
func formatSeconds(s float64) string {
	n := int64(s)
	switch {
	case n > 0 && n%86400 == 0:
		return strconv.FormatInt(n/86400, 10) + "d"
	case n > 0 && n%3600 == 0:
		return strconv.FormatInt(n/3600, 10) + "h"
	}
	return strconv.FormatInt((n+30)/60, 10) + "m"
}
