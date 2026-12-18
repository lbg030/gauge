package main

// Gemini (and Antigravity's other model group) from the Antigravity CLI:
//
//	agy usage --json
//
// This is the same number `/usage` shows inside agy, read from the account's
// quota service, so it does not depend on an open gemini.google.com tab.
// Shape seen with agy 1.5.32 (2026-12-17):
//
//	{"status":"SUCCESS","response":"Gemini Models\tWeekly Limit Remaining\t97%\t2026-12-24T02:02:01Z\n...",
//	 "command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[
//	   {"id":"gemini-weekly","window":"weekly","remaining_fraction":0.97,"reset_time":"2026-12-24T02:02:01Z"},
//	   {"id":"gemini-5h","window":"5h","remaining_fraction":0.92,"reset_time":"2026-12-17T07:02:01Z"}]},
//	  {"name":"Claude and GPT models","buckets":[{"id":"3p-weekly","window":"weekly","remaining_fraction":1}, ...]}]}}}

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const agyTimeout = 45 * time.Second

type agyBucket struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
}

type agyGroup struct {
	Name    string      `json:"name"`
	Buckets []agyBucket `json:"buckets"`
}

type agyOutput struct {
	Status   string `json:"status"`
	Response string `json:"response"`
	Command  struct {
		Name string `json:"name"`
		Data struct {
			Groups []agyGroup `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

// AgyRunner runs `agy usage --json` and returns its stdout.
type AgyRunner func(ctx context.Context, exe string) ([]byte, error)

func runAgy(ctx context.Context, exe string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, exe, "usage", "--json")
	cmd.SysProcAttr = hiddenProcess()
	cmd.Stdin = nil
	// If agy leaves a child holding stdout, stop waiting shortly after the
	// timeout instead of hanging the refresh loop.
	cmd.WaitDelay = 3 * time.Second
	return cmd.Output()
}

// findAgy: the path from settings, else agy on PATH, else the default
// install location (%LOCALAPPDATA%\agy\bin\agy.exe).
func findAgy(configured string) (string, error) {
	if configured != "" {
		if st, err := os.Stat(configured); err == nil && !st.IsDir() {
			return configured, nil
		}
		return "", fail(ErrNotInstalled, "agy path in settings not found")
	}
	if p, err := exec.LookPath("agy"); err == nil {
		return p, nil
	}
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		p := filepath.Join(base, "agy", "bin", "agy.exe")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fail(ErrNotInstalled, "agy not found")
}

// collectAgy returns the Gemini card and, when agy reports it, one card per
// other model group (e.g. "Claude and GPT models" inside Antigravity).
func collectAgy(ctx context.Context, run AgyRunner, configured string, now time.Time) ([]Provider, error) {
	exe, err := findAgy(configured)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, agyTimeout)
	defer cancel()
	out, err := run(ctx, exe)
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fail(ErrTimeout, "agy usage did not answer in time")
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			text := strings.ToLower(string(exitErr.Stderr) + string(out))
			if strings.Contains(text, "login") || strings.Contains(text, "sign in") || strings.Contains(text, "unauthenticated") {
				return nil, fail(ErrNotLoggedIn, "agy is not signed in")
			}
			return nil, fail(ErrCommand, "agy usage exited with code "+strconv.Itoa(exitErr.ExitCode()))
		}
		return nil, fail(ErrCommand, "agy usage could not run")
	}
	return parseAgy(out, now)
}

func parseAgy(out []byte, now time.Time) ([]Provider, error) {
	var parsed agyOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fail(ErrParse, "agy usage output is not JSON")
	}
	if parsed.Status != "" && !strings.EqualFold(parsed.Status, "SUCCESS") {
		return nil, fail(ErrCommand, "agy usage status "+truncate(parsed.Status, 32))
	}
	groups := parsed.Command.Data.Groups
	if len(groups) == 0 {
		groups = groupsFromText(parsed.Response)
	}
	if len(groups) == 0 {
		return nil, fail(ErrParse, "agy usage reported no quota groups")
	}
	var gemini *Provider
	var others []Provider
	for _, g := range groups {
		limits := agyLimits(g, now)
		if len(limits) == 0 {
			continue
		}
		if isGeminiGroup(g) && gemini == nil {
			gemini = &Provider{ID: "gemini", Name: "Gemini", Plan: "", Source: "src_agy", Limits: limits}
			continue
		}
		id := "antigravity"
		if len(others) > 0 {
			id = "antigravity_" + strconv.Itoa(len(others)+1)
		}
		others = append(others, Provider{ID: id, Name: groupName(g.Name), Source: "src_agy", Limits: limits})
	}
	if gemini == nil {
		return nil, fail(ErrParse, "agy usage has no Gemini group")
	}
	return append([]Provider{*gemini}, others...), nil
}

func isGeminiGroup(g agyGroup) bool {
	if strings.Contains(strings.ToLower(g.Name), "gemini") {
		return true
	}
	for _, b := range g.Buckets {
		if strings.HasPrefix(strings.ToLower(b.ID), "gemini") {
			return true
		}
	}
	return false
}

// groupName: "Claude and GPT models" → "Antigravity · Claude/GPT". Only a
// short, cleaned form of agy's own label is shown.
func groupName(name string) string {
	n := strings.ToLower(name)
	if strings.Contains(n, "claude") || strings.Contains(n, "gpt") {
		return "Antigravity · Claude/GPT"
	}
	return "Antigravity · " + truncate(strings.TrimSpace(name), 28)
}

func agyLimits(g agyGroup, now time.Time) []Limit {
	var limits []Limit
	seen := map[string]bool{}
	for _, b := range g.Buckets {
		window := normalizeWindow(b.Window, b.ID, b.Name)
		if window == "" || seen[window] {
			continue
		}
		seen[window] = true
		l := Limit{ID: window, Label: window, Window: window}
		if b.RemainingFraction != nil {
			l.RemainingPct = pct(*b.RemainingFraction * 100)
		}
		if t, err := time.Parse(time.RFC3339, b.ResetTime); err == nil {
			l.ResetsAt = isoOrEmpty(t, now)
		}
		limits = append(limits, l)
	}
	// 5-hour first: it is the one that runs out first and is the big number.
	sort.SliceStable(limits, func(i, j int) bool { return windowRank(limits[i].Window) < windowRank(limits[j].Window) })
	return limits
}

func windowRank(w string) int {
	switch w {
	case "5h":
		return 0
	case "weekly":
		return 1
	case "monthly":
		return 2
	}
	return 3
}

func normalizeWindow(window, id, name string) string {
	all := strings.ToLower(window + " " + id + " " + name)
	switch {
	case strings.Contains(all, "5h") || strings.Contains(all, "five hour") || strings.Contains(all, "5-hour"):
		return "5h"
	case strings.Contains(all, "weekly") || strings.Contains(all, "week"):
		return "weekly"
	case strings.Contains(all, "month"):
		return "monthly"
	}
	return ""
}

// groupsFromText reads the tab-separated table agy prints without --json:
// "Gemini Models\tFive Hour Limit Remaining\t92%\t2026-12-17T07:02:01Z".
func groupsFromText(text string) []agyGroup {
	var order []string
	byName := map[string]*agyGroup{}
	for _, line := range strings.Split(text, "\n") {
		cols := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(cols) < 3 {
			continue
		}
		p, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(cols[2]), "%"), 64)
		if err != nil {
			continue
		}
		frac := p / 100
		b := agyBucket{Name: cols[1], RemainingFraction: &frac}
		if len(cols) > 3 {
			b.ResetTime = strings.TrimSpace(cols[3])
		}
		g, ok := byName[cols[0]]
		if !ok {
			g = &agyGroup{Name: cols[0]}
			byName[cols[0]] = g
			order = append(order, cols[0])
		}
		g.Buckets = append(g.Buckets, b)
	}
	groups := make([]agyGroup, 0, len(order))
	for _, n := range order {
		groups = append(groups, *byName[n])
	}
	return groups
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
