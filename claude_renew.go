package main

// Claude Code's sign-in token lasts about 8 hours and only Claude Code renews
// it, when it runs. When Gauge finds it expired, it runs `claude mcp list`
// hidden: that command talks to claude.ai, so Claude Code renews and saves its
// own token first, without calling a model. Gauge then reads the file again.
// Gauge never touches the refresh token itself, so it can never leave Claude
// Code with a token that no longer works.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// renewGap: after one attempt, wait this long before trying again, so a
// sign-in that really needs /login does not start claude every refresh.
const renewGap = 10 * time.Minute

type claudeRenewer struct {
	run func(ctx context.Context) error // asks Claude Code to renew its token

	mu      sync.Mutex
	lastTry time.Time
}

// collect reads once; when the sign-in has expired it asks Claude Code to
// renew it and reads again.
func (r *claudeRenewer) collect(ctx context.Context, now time.Time, read func() (Provider, error)) (Provider, error) {
	p, err := read()
	var ce *CollectError
	if !errors.As(err, &ce) || ce.Code != ErrTokenExpired || !r.mayTry(now) {
		return p, err
	}
	if rerr := r.run(ctx); rerr != nil {
		return p, fail(ErrTokenExpired, ce.Detail+"; automatic renewal failed: "+rerr.Error())
	}
	return read()
}

func (r *claudeRenewer) mayTry(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.lastTry.IsZero() && now.Sub(r.lastTry) < renewGap {
		return false
	}
	r.lastTry = now
	return true
}

// findClaude: claude on PATH, else where the Claude Code installer puts it.
func findClaude() (string, error) {
	if p, err := exec.LookPath("claude"); err == nil {
		return p, nil
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "bin", "claude.exe")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("claude not found")
}

// renewClaudeSignIn runs `claude mcp list` without a window and waits for it.
func renewClaudeSignIn(ctx context.Context) error {
	exe, err := findClaude()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "mcp", "list")
	cmd.SysProcAttr = hiddenProcess()
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("claude did not finish in time")
		}
		return errors.New("claude mcp list failed")
	}
	return nil
}
