package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Settings are kept in %APPDATA%\Gauge\settings.json. Nothing secret goes in.
type Settings struct {
	Mode        string          `json:"mode"`         // "left" or "used"
	Topmost     bool            `json:"topmost"`      // always on top
	Compact     bool            `json:"compact"`      // mini view
	IntervalSec int             `json:"interval_sec"` // refresh period
	Theme       string          `json:"theme"`        // "system", "light", "dark"
	Lang        string          `json:"lang"`         // "", "ko", "en" ("" = system)
	Providers   map[string]bool `json:"providers"`    // claude, chatgpt, gemini, antigravity
	AgyPath     string          `json:"agy_path"`     // optional override
	Window      *WindowRect     `json:"window,omitempty"`
}

type WindowRect struct {
	X, Y, W, H int32
}

var allowedIntervals = map[int]bool{30: true, 60: true, 120: true, 300: true, 600: true}

func defaultSettings() Settings {
	return Settings{
		Mode:        "left",
		IntervalSec: 120,
		Theme:       "system",
		Providers:   map[string]bool{"claude": true, "chatgpt": true, "gemini": true, "antigravity": true},
	}
}

// normalize keeps every field inside what the UI offers.
func (s Settings) normalize() Settings {
	d := defaultSettings()
	if s.Mode != "used" {
		s.Mode = "left"
	}
	if !allowedIntervals[s.IntervalSec] {
		s.IntervalSec = d.IntervalSec
	}
	switch s.Theme {
	case "light", "dark", "system":
	default:
		s.Theme = "system"
	}
	switch s.Lang {
	case "", "ko", "en":
	default:
		s.Lang = ""
	}
	providers := map[string]bool{}
	for k, v := range d.Providers {
		providers[k] = v
		if on, ok := s.Providers[k]; ok {
			providers[k] = on
		}
	}
	s.Providers = providers
	if !validAgyPath(s.AgyPath) {
		s.AgyPath = ""
	}
	if s.Window != nil && (s.Window.W < 200 || s.Window.H < 100 || s.Window.W > 4000 || s.Window.H > 4000) {
		s.Window = nil
	}
	return s
}

// validAgyPath: empty (search), or an absolute path to a file named agy.exe.
// Gauge runs this file on every refresh, so nothing else is accepted.
func validAgyPath(p string) bool {
	if p == "" {
		return true
	}
	return len(p) <= 400 && filepath.IsAbs(p) && strings.EqualFold(filepath.Base(p), "agy.exe")
}

type SettingsStore struct {
	mu   sync.Mutex
	path string
	cur  Settings
}

func settingsPath() string {
	if dir := os.Getenv("GAUGE_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "Gauge", "settings.json")
}

func loadSettings(path string) *SettingsStore {
	s := defaultSettings()
	if raw, err := os.ReadFile(path); err == nil {
		var read Settings
		if json.Unmarshal(raw, &read) == nil {
			s = read
		}
	}
	return &SettingsStore{path: path, cur: s.normalize()}
}

func (st *SettingsStore) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.cur.clone()
}

// Update applies fn to a copy, normalizes and saves it.
func (st *SettingsStore) Update(fn func(*Settings)) (Settings, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.cur.clone()
	fn(&next)
	next = next.normalize()
	// Applied only once it is saved: a failed save changes nothing.
	if err := st.save(next); err != nil {
		return st.cur.clone(), err
	}
	st.cur = next
	return next.clone(), nil
}

func (st *SettingsStore) save(s Settings) error {
	if err := os.MkdirAll(filepath.Dir(st.path), 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}

func (s Settings) clone() Settings {
	c := s
	c.Providers = map[string]bool{}
	for k, v := range s.Providers {
		c.Providers[k] = v
	}
	if s.Window != nil {
		w := *s.Window
		c.Window = &w
	}
	return c
}
