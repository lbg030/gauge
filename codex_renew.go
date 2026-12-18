package main

// Codex keeps its ChatGPT sign-in in auth.json; the access token lasts about
// 10 days and Codex renews it when it is used (after 8 days, or when it is
// about to expire). Codex has no command that renews it without asking a
// model, so when the token is about to expire (or the usage request answers
// 401) Gauge renews it the way Codex does and saves it back in Codex's format:
//
//   - the same request (openai/codex codex-rs/login: POST auth.openai.com/oauth/token,
//     JSON {client_id, grant_type, refresh_token, refresh_reason});
//   - the same lock (auth.lock next to auth.json, exclusive, held only while
//     reading and writing the file, never during the request);
//   - the same write (a temp file renamed over auth.json, so a reader sees the
//     old or the new file, never half of one); every other field is kept.
//
// Codex reloads auth.json from disk before it renews and after a 401, so it
// picks up what Gauge saved. Tokens are never logged or shown.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

const (
	codexTokenURL = "https://auth.openai.com/oauth/token"
	codexClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
	// codexRenewBefore: renew when the access token has less than this left.
	// Codex itself renews after 8 of its 10 days whenever it runs, so Gauge
	// only steps in when Codex has not been used for a while.
	codexRenewBefore = time.Hour
)

type codexRenewer struct {
	client   *http.Client
	authPath func() string
	tokenURL string

	mu        sync.Mutex
	lastTry   time.Time
	deadToken [32]byte // hash of a refresh token the server refused for good
}

// collect renews first when the token is about to expire, reads, and renews
// and reads again when the read was refused (401/403).
func (r *codexRenewer) collect(ctx context.Context, now time.Time, read func() (Provider, error)) (Provider, error) {
	var renewErr error
	if exp, ok := codexAccessExpiry(r.authPath()); ok && exp.Sub(now) < codexRenewBefore {
		renewErr = r.renew(ctx, now, "proactive_expiry")
	}
	p, err := read()
	var ce *CollectError
	if errors.As(err, &ce) && ce.Code == ErrTokenExpired {
		if renewErr == nil {
			renewErr = r.renew(ctx, now, "unauthorized_recovery")
			if renewErr == nil {
				return read()
			}
		}
		return p, fail(ErrTokenExpired, ce.Detail+"; automatic renewal failed: "+renewErr.Error())
	}
	return p, err
}

// renew exchanges the refresh token for new tokens and saves them.
func (r *codexRenewer) renew(ctx context.Context, now time.Time, reason string) error {
	r.mu.Lock()
	if !r.lastTry.IsZero() && now.Sub(r.lastTry) < renewGap {
		r.mu.Unlock()
		return errors.New("tried less than 10 minutes ago")
	}
	r.lastTry = now
	r.mu.Unlock()

	path := r.authPath()
	doc, err := readCodexAuth(path)
	if err != nil {
		return err
	}
	refresh, clientID := codexRefreshInputs(doc)
	if refresh == "" {
		return errors.New("no refresh token in the Codex sign-in")
	}
	if r.isDead(refresh) {
		return errors.New("the sign-in was refused; run codex login")
	}

	body, _ := json.Marshal(map[string]string{
		"client_id":      clientID,
		"grant_type":     "refresh_token",
		"refresh_token":  refresh,
		"refresh_reason": reason,
	})
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, r.tokenURL, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "gauge/"+version)
	resp, err := r.client.Do(req)
	if err != nil {
		return errors.New("could not reach " + req.URL.Host)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if codexRefusalIsFinal(resp.StatusCode, raw) {
			r.markDead(refresh)
			return errors.New("the sign-in was refused (" + resp.Status + "); run codex login")
		}
		return errors.New(req.URL.Host + " answered " + resp.Status)
	}
	var got struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if json.Unmarshal(raw, &got) != nil || got.AccessToken == "" {
		return errors.New("the renewal answer had no access token")
	}
	return saveCodexTokens(path, refresh, got.IDToken, got.AccessToken, got.RefreshToken, now)
}

func (r *codexRenewer) isDead(refresh string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.deadToken == sha256.Sum256([]byte(refresh))
}

func (r *codexRenewer) markDead(refresh string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deadToken = sha256.Sum256([]byte(refresh))
}

// codexRefusalIsFinal follows Codex: 401, a known refresh_token_* code, or
// 400 invalid_grant mean the sign-in is gone; anything else may pass.
func codexRefusalIsFinal(status int, body []byte) bool {
	var e struct {
		Error any    `json:"error"`
		Code  string `json:"code"`
	}
	json.Unmarshal(body, &e)
	code := strings.ToLower(e.Code)
	switch v := e.Error.(type) {
	case string:
		code = strings.ToLower(v)
	case map[string]any:
		if c, ok := v["code"].(string); ok {
			code = strings.ToLower(c)
		}
	}
	switch {
	case status == http.StatusUnauthorized:
		return true
	case code == "refresh_token_expired", code == "refresh_token_reused", code == "refresh_token_invalidated":
		return true
	case status == http.StatusBadRequest && code == "invalid_grant":
		return true
	}
	return false
}

func readCodexAuth(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("Codex sign-in file unreadable")
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return nil, errors.New("Codex sign-in file is not JSON")
	}
	return doc, nil
}

func codexRefreshInputs(doc map[string]any) (refresh, clientID string) {
	clientID = codexClientID
	tokens, _ := doc["tokens"].(map[string]any)
	refresh, _ = tokens["refresh_token"].(string)
	if prov, ok := tokens["oauth_provenance"].(map[string]any); ok {
		if c, ok := prov["client_id"].(string); ok && c != "" {
			clientID = c
		}
	}
	return refresh, clientID
}

// codexAccessExpiry reads the exp claim of the access token (no signature
// check: it only decides when to renew).
func codexAccessExpiry(path string) (time.Time, bool) {
	doc, err := readCodexAuth(path)
	if err != nil {
		return time.Time{}, false
	}
	tokens, _ := doc["tokens"].(map[string]any)
	access, _ := tokens["access_token"].(string)
	parts := strings.Split(access, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}, false
	}
	var claims struct {
		Exp float64 `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Exp <= 0 || math.IsInf(claims.Exp, 0) {
		return time.Time{}, false
	}
	return time.Unix(int64(claims.Exp), 0), true
}

// saveCodexTokens writes the new tokens under Codex's lock. If the file's
// refresh token is no longer the one Gauge used, someone else renewed first;
// their file is left as it is.
func saveCodexTokens(path, usedRefresh, idToken, access, refresh string, now time.Time) error {
	unlock, err := lockCodexAuth(filepath.Join(filepath.Dir(path), "auth.lock"))
	if err != nil {
		return err
	}
	defer unlock()

	doc, err := readCodexAuth(path)
	if err != nil {
		return err
	}
	tokens, _ := doc["tokens"].(map[string]any)
	if tokens == nil {
		return errors.New("Codex sign-in changed while renewing")
	}
	if cur, _ := tokens["refresh_token"].(string); cur != usedRefresh {
		return nil // renewed by Codex meanwhile; its tokens are newer
	}
	if idToken != "" {
		tokens["id_token"] = idToken
	}
	tokens["access_token"] = access
	if refresh != "" {
		tokens["refresh_token"] = refresh
	}
	doc["last_refresh"] = now.UTC().Format(time.RFC3339Nano)

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".auth-*.json")
	if err != nil {
		return errors.New("could not write the Codex sign-in file")
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		return errors.New("could not write the Codex sign-in file")
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return errors.New("could not write the Codex sign-in file")
	}
	tmp.Close()
	if err := os.Rename(tmp.Name(), path); err != nil {
		return errors.New("could not replace the Codex sign-in file")
	}
	return nil
}

// lockCodexAuth takes the exclusive lock Codex takes on auth.lock (whole
// file range, as Rust's File::lock does on Windows), waiting up to 10 s.
func lockCodexAuth(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, errors.New("could not open the Codex lock file")
	}
	h := windows.Handle(f.Fd())
	deadline := time.Now().Add(10 * time.Second)
	for {
		err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, math.MaxUint32, math.MaxUint32, new(windows.Overlapped))
		if err == nil {
			return func() {
				windows.UnlockFileEx(h, 0, math.MaxUint32, math.MaxUint32, new(windows.Overlapped))
				f.Close()
			}, nil
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, errors.New("Codex is busy with its sign-in file")
		}
		time.Sleep(200 * time.Millisecond)
	}
}
