package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

var (
	procGetDpiForWindow = user32.NewProc("GetDpiForWindow")
	procGetClientRect   = user32.NewProc("GetClientRect")
)

const (
	normalW, normalH = 300, 300 // logical px; the height then follows the content
	compactW         = 220
	minW             = 240
)

// windowUI ties the WebView2 window to the app: bindings, size, position.
// Bound functions run on the window's thread, so they only touch state and
// the window; reading usage happens in App.Loop.
type windowUI struct {
	w        webview2.WebView
	hwnd     uintptr
	app      *App
	settings *SettingsStore
}

func newWindowUI(w webview2.WebView, hwnd uintptr, app *App, settings *SettingsStore) *windowUI {
	return &windowUI{w: w, hwnd: hwnd, app: app, settings: settings}
}

func (u *windowUI) scale() float64 {
	if procGetDpiForWindow.Find() != nil {
		return 1
	}
	dpi, _, _ := procGetDpiForWindow.Call(u.hwnd)
	if dpi == 0 {
		return 1
	}
	return float64(dpi) / 96
}

func (u *windowUI) px(v int) int32 { return int32(float64(v)*u.scale() + 0.5) }

func (u *windowUI) restore(s Settings) {
	if s.Window != nil {
		moveWindow(u.hwnd, *s.Window)
	} else {
		w, h := u.px(normalW), u.px(normalH)
		sw, _, _ := procGetSystemMetrics.Call(0)
		sh, _, _ := procGetSystemMetrics.Call(1)
		moveWindow(u.hwnd, WindowRect{X: (int32(sw) - w) / 2, Y: (int32(sh) - h) / 2, W: w, H: h})
	}
	if s.Compact {
		resizeWindow(u.hwnd, u.px(compactW), u.px(160))
	}
	setTopmost(u.hwnd, s.Topmost)
}

func (u *windowUI) bind() {
	u.w.Bind("lwState", func() State {
		st := u.app.State()
		st.Autostart = autostartEnabled()
		return st
	})
	u.w.Bind("lwRefresh", func() { u.app.Kick() })
	u.w.Bind("lwSet", u.set)
	u.w.Bind("lwAutostart", func(on bool) (bool, error) {
		if err := setAutostart(on); err != nil {
			return autostartEnabled(), errors.New("could not change Windows startup")
		}
		return autostartEnabled(), nil
	})
	// The page reports how tall its content is (CSS px); the window takes that
	// height, so nothing scrolls and there is no empty space. The width stays
	// what the user made it (mini view: fixed).
	u.w.Bind("lwFit", func(cssHeight int) {
		if cssHeight < 30 || cssHeight > 1600 {
			return
		}
		r, ok := windowRect(u.hwnd)
		if !ok {
			return
		}
		var c rect
		procGetClientRect.Call(u.hwnd, uintptr(unsafe.Pointer(&c)))
		frameH := r.H - (c.Bottom - c.Top)
		width := r.W
		if u.settings.Get().Compact {
			width = u.px(compactW)
		} else if width < u.px(minW) {
			width = u.px(minW)
		}
		height := u.px(cssHeight) + frameH
		if width != r.W || height != r.H {
			resizeWindow(u.hwnd, width, height)
		}
	})
	u.w.Bind("lwQuit", func() { u.savePosition(); u.w.Terminate() })
	// The page draws the title bar; these hand the mouse to Windows.
	u.w.Bind("lwDrag", func() { startMove(u.hwnd) })
	u.w.Bind("lwResize", func(edge string) {
		if !u.settings.Get().Compact { // the mini view has a fixed width
			startResize(u.hwnd, edge)
		}
	})
	u.w.Bind("lwMinimize", func() { minimizeWindow(u.hwnd) })
}

// set changes one setting from the window. Unknown keys are refused.
func (u *windowUI) set(key string, raw json.RawMessage) (State, error) {
	var err error
	str := func() string { var v string; err = json.Unmarshal(raw, &v); return v }
	boolean := func() bool { var v bool; err = json.Unmarshal(raw, &v); return v }
	num := func() int { var v int; err = json.Unmarshal(raw, &v); return v }

	before := u.settings.Get()
	var apply func(*Settings)
	switch key {
	case "mode":
		v := str()
		apply = func(s *Settings) { s.Mode = v }
	case "theme":
		v := str()
		apply = func(s *Settings) { s.Theme = v }
	case "lang":
		v := str()
		apply = func(s *Settings) { s.Lang = v }
	case "agy_path":
		v := str()
		if err == nil && !validAgyPath(v) {
			return u.app.State(), errors.New("agy path must be a full path to agy.exe")
		}
		apply = func(s *Settings) { s.AgyPath = v }
	case "interval_sec":
		v := num()
		apply = func(s *Settings) { s.IntervalSec = v }
	case "topmost":
		v := boolean()
		apply = func(s *Settings) { s.Topmost = v }
	case "compact":
		v := boolean()
		apply = func(s *Settings) { s.Compact = v }
	case "provider:claude", "provider:chatgpt", "provider:gemini", "provider:antigravity":
		v := boolean()
		id := key[len("provider:"):]
		apply = func(s *Settings) { s.Providers[id] = v }
	default:
		return u.app.State(), errors.New("unknown setting")
	}
	if err != nil {
		return u.app.State(), errors.New("bad value")
	}
	// Where the window is now, before a size change moves it.
	u.savePosition()
	after, err := u.app.UpdateSettings(apply)
	if err != nil {
		return u.app.State(), errors.New("settings not saved")
	}
	if after.Topmost != before.Topmost {
		setTopmost(u.hwnd, after.Topmost)
	}
	if after.Compact != before.Compact {
		if after.Compact {
			resizeWindow(u.hwnd, u.px(compactW), u.px(160))
			if !after.Topmost {
				// A mini view is meant to float.
				after, _ = u.app.UpdateSettings(func(s *Settings) { s.Topmost = true })
				setTopmost(u.hwnd, true)
			}
		} else if after.Window != nil {
			resizeWindow(u.hwnd, after.Window.W, after.Window.H)
		} else {
			resizeWindow(u.hwnd, u.px(normalW), u.px(normalH))
		}
	}
	st := u.app.State()
	st.Autostart = autostartEnabled()
	return st, nil
}

// savePosition keeps where the window is. In compact view only its position
// is kept; the normal size stays what it was.
func (u *windowUI) savePosition() {
	r, ok := windowRect(u.hwnd)
	if !ok {
		return
	}
	s := u.settings.Get()
	next := r
	if s.Compact {
		if s.Window != nil {
			next.W, next.H = s.Window.W, s.Window.H
		} else {
			next.W, next.H = u.px(normalW), u.px(normalH)
		}
	}
	if s.Window != nil && *s.Window == next {
		return
	}
	u.settings.Update(func(s *Settings) { s.Window = &next })
}

func (u *windowUI) trackPosition(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			u.w.Dispatch(u.savePosition)
		}
	}
}
