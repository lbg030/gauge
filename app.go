package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Collectors bundles the data sources so tests can swap them.
type Collectors struct {
	Claude  func(ctx context.Context, now time.Time) (Provider, error)
	ChatGPT func(ctx context.Context, now time.Time) (Provider, error)
	Agy     func(ctx context.Context, agyPath string, now time.Time) ([]Provider, error)
}

func defaultCollectors() Collectors {
	client := &http.Client{Timeout: 20 * time.Second}
	renewer := &claudeRenewer{run: renewClaudeSignIn}
	codex := &codexRenewer{client: client, authPath: codexAuthPath, tokenURL: codexTokenURL}
	return Collectors{
		Claude: func(ctx context.Context, now time.Time) (Provider, error) {
			return renewer.collect(ctx, now, func() (Provider, error) {
				return collectClaude(ctx, client, claudeCredsPath(), claudeUsageURL, time.Now())
			})
		},
		ChatGPT: func(ctx context.Context, now time.Time) (Provider, error) {
			return codex.collect(ctx, now, func() (Provider, error) {
				return collectChatGPT(ctx, client, codexAuthPath(), chatgptUsageURL, time.Now())
			})
		},
		Agy: func(ctx context.Context, agyPath string, now time.Time) ([]Provider, error) {
			return collectAgy(ctx, runAgy, agyPath, now)
		},
	}
}

// State is everything the window shows.
type State struct {
	Version     string     `json:"version"`
	Providers   []Provider `json:"providers"`
	Settings    Settings   `json:"settings"`
	Autostart   bool       `json:"autostart"`
	Refreshing  bool       `json:"refreshing"`
	LastRefresh string     `json:"last_refresh,omitempty"`
	NextRefresh string     `json:"next_refresh,omitempty"`
}

type App struct {
	collectors Collectors
	settings   *SettingsStore
	now        func() time.Time
	push       func() // called after every change; may be nil

	mu          sync.Mutex
	providers   map[string]Provider
	refreshing  bool
	lastRefresh time.Time
	nextRefresh time.Time
	kick        chan struct{}
	// Sources that answered 429: no request before holdUntil; holdStep picks
	// the next wait when the service does not say how long.
	holdUntil map[string]time.Time
	holdStep  map[string]int
}

// rateLimitWaits: how long to leave a source alone after a 429 without a
// Retry-After header, growing each time it happens again in a row.
var rateLimitWaits = []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 30 * time.Minute}

// held: true when id answered 429 and its wait is not over.
func (a *App) held(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now().Before(a.holdUntil[id])
}

func NewApp(c Collectors, settings *SettingsStore, now func() time.Time) *App {
	return &App{collectors: c, settings: settings, now: now, providers: map[string]Provider{}, kick: make(chan struct{}, 1),
		holdUntil: map[string]time.Time{}, holdStep: map[string]int{}}
}

var providerOrder = []string{"claude", "chatgpt", "gemini", "antigravity"}

func settingKey(id string) string {
	if strings.HasPrefix(id, "antigravity") {
		return "antigravity"
	}
	return id
}

func (a *App) State() State {
	s := a.settings.Get()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := State{Version: version, Settings: s, Refreshing: a.refreshing}
	if !a.lastRefresh.IsZero() {
		st.LastRefresh = a.lastRefresh.UTC().Format(time.RFC3339)
	}
	if !a.nextRefresh.IsZero() {
		st.NextRefresh = a.nextRefresh.UTC().Format(time.RFC3339)
	}
	for _, base := range providerOrder {
		if !s.Providers[base] {
			continue
		}
		var ids []string
		for id := range a.providers {
			if settingKey(id) == base {
				ids = append(ids, id)
			}
		}
		sortStrings(ids)
		if len(ids) == 0 && base != "antigravity" {
			st.Providers = append(st.Providers, Provider{ID: base, Name: displayName(base), Status: StatusLoading, Limits: []Limit{}})
		}
		for _, id := range ids {
			st.Providers = append(st.Providers, a.providers[id])
		}
	}
	if st.Providers == nil {
		st.Providers = []Provider{}
	}
	return st
}

func displayName(id string) string {
	switch id {
	case "claude":
		return "Claude"
	case "chatgpt":
		return "ChatGPT"
	case "gemini":
		return "Gemini"
	}
	return "Antigravity"
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// Refresh reads every enabled source once. Only Loop calls it; a refresh
// asked for while one runs (Kick) waits in the kick channel and runs next.
func (a *App) Refresh(ctx context.Context) {
	a.mu.Lock()
	a.refreshing = true
	a.mu.Unlock()
	a.notify()

	a.refreshOnce(ctx)

	interval := time.Duration(a.settings.Get().IntervalSec) * time.Second
	a.mu.Lock()
	a.refreshing = false
	a.lastRefresh = a.now()
	a.nextRefresh = a.lastRefresh.Add(interval)
	a.mu.Unlock()
	a.notify()
}

func (a *App) refreshOnce(ctx context.Context) {
	s := a.settings.Get()
	var wg sync.WaitGroup
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	if s.Providers["claude"] && !a.held("claude") {
		run(func() { p, err := a.collectors.Claude(ctx, a.now()); a.record([]Provider{p}, err, "claude") })
	}
	if s.Providers["chatgpt"] && !a.held("chatgpt") {
		run(func() { p, err := a.collectors.ChatGPT(ctx, a.now()); a.record([]Provider{p}, err, "chatgpt") })
	}
	if s.Providers["gemini"] || s.Providers["antigravity"] {
		run(func() { ps, err := a.collectors.Agy(ctx, s.AgyPath, a.now()); a.record(ps, err, "gemini") })
	}
	wg.Wait()
}

// record merges a collector result. On failure the last good values stay,
// marked stale, so a passing hiccup does not blank the window.
func (a *App) record(got []Provider, err error, primaryID string) {
	nowT := a.now()
	now := nowT.UTC().Format(time.RFC3339)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil {
		delete(a.holdUntil, primaryID)
		delete(a.holdStep, primaryID)
		if primaryID == "gemini" {
			// Groups agy stopped reporting go away.
			for id := range a.providers {
				if strings.HasPrefix(id, "antigravity") {
					delete(a.providers, id)
				}
			}
		}
		for _, p := range got {
			p.Status, p.Error, p.Detail, p.Stale = StatusOK, "", "", false
			p.UpdatedAt, p.CheckedAt = now, now
			if p.Limits == nil {
				p.Limits = []Limit{}
			}
			a.providers[p.ID] = p
		}
		return
	}
	code, detail := ErrCommand, err.Error()
	var ce *CollectError
	if errors.As(err, &ce) {
		code, detail = ce.Code, ce.Detail
	}
	retryAt := ""
	if code == ErrRateLimited {
		step := a.holdStep[primaryID]
		wait := rateLimitWaits[min(step, len(rateLimitWaits)-1)]
		if ce.RetryAfter > wait {
			wait = ce.RetryAfter
		}
		a.holdStep[primaryID] = step + 1
		a.holdUntil[primaryID] = nowT.Add(wait)
		retryAt = nowT.Add(wait).UTC().Format(time.RFC3339)
	}
	ids := []string{primaryID}
	if primaryID == "gemini" {
		for id := range a.providers {
			if strings.HasPrefix(id, "antigravity") {
				ids = append(ids, id)
			}
		}
	}
	for _, id := range ids {
		p, had := a.providers[id]
		if !had {
			p = Provider{ID: id, Name: displayName(id), Limits: []Limit{}}
			if len(got) > 0 && got[0].ID == id {
				p.Name, p.Plan, p.Source = got[0].Name, got[0].Plan, got[0].Source
			}
		}
		if p.Source == "" {
			p.Source = map[string]string{"claude": "src_claude_code", "chatgpt": "src_codex"}[id]
			if p.Source == "" {
				p.Source = "src_agy"
			}
		}
		p.Status, p.Error, p.Detail, p.CheckedAt, p.RetryAt = StatusError, code, detail, now, retryAt
		p.Stale = p.UpdatedAt != "" && len(p.Limits) > 0
		if !p.Stale {
			p.Limits = []Limit{}
		}
		a.providers[id] = p
	}
}

func (a *App) notify() {
	if a.push != nil {
		a.push()
	}
}

// Kick asks the loop for a refresh now.
func (a *App) Kick() {
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

// Loop refreshes on start, every IntervalSec, and on Kick.
func (a *App) Loop(ctx context.Context) {
	for {
		a.Refresh(ctx)
		wait := time.Duration(a.settings.Get().IntervalSec) * time.Second
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-a.kick:
			timer.Stop()
		}
	}
}

// UpdateSettings applies a change from the window.
func (a *App) UpdateSettings(fn func(*Settings)) (Settings, error) {
	before := a.settings.Get()
	after, err := a.settings.Update(fn)
	if err != nil {
		return after, err
	}
	// Turning a source on, or a new agy path, reads it right away.
	changed := before.AgyPath != after.AgyPath || before.IntervalSec != after.IntervalSec
	for k, on := range after.Providers {
		if on && !before.Providers[k] {
			changed = true
		}
	}
	if changed {
		a.Kick()
	}
	a.notify()
	return after, nil
}
