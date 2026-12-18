// Gauge: Claude, ChatGPT and Gemini usage in a small Windows window.
//
//	gauge.exe                 open the window
//	gauge.exe --probe gemini  print what one source reads, as JSON, and exit
//	                                   (gemini | claude | chatgpt | all)
//
// Sources (no browser needed):
//   - Gemini (+ Antigravity's Claude/GPT group): `agy usage --json`
//   - Claude: the account Claude Code is signed in with
//   - ChatGPT: the account the Codex CLI is signed in with
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

// version is set by the release build (-ldflags "-X main.version=1.0.0").
var version = "dev"

const windowTitle = "Gauge"

//go:embed ui/index.html
var indexHTML string

func main() {
	if len(os.Args) >= 3 && os.Args[1] == "--probe" {
		os.Exit(probe(os.Args[2]))
	}
	setDPIAware()
	release, first := singleInstance(settingsPath())
	if !first {
		return
	}
	defer release()
	repairAutostart()

	settings := loadSettings(settingsPath())
	app := NewApp(defaultCollectors(), settings, time.Now)

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Gauge", "WebView2")
	s := settings.Get()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  dataDir,
		Debug:     os.Getenv("GAUGE_DEBUG") == "1",
		WindowOptions: webview2.WindowOptions{
			Title:  windowTitle,
			Width:  300,
			Height: 300,
			Center: true,
			IconId: iconID, // rsrc_windows_amd64.syso, made by tools/icongen
		},
	})
	if w == nil {
		messageBox("Gauge", "Microsoft Edge WebView2 Runtime could not start.\nInstall it from https://developer.microsoft.com/microsoft-edge/webview2/ and try again.")
		os.Exit(1)
	}
	defer w.Destroy()
	hwnd := uintptr(w.Window())
	setWindowIcons(hwnd)
	frameless(hwnd)
	ui := newWindowUI(w, hwnd, app, settings)
	ui.restore(s)

	// The state is read on the window's thread, in queue order, so an older
	// snapshot can never land after a newer settings change.
	app.push = func() {
		w.Dispatch(func() {
			st := app.State()
			st.Autostart = autostartEnabled()
			body, err := json.Marshal(st)
			if err == nil {
				w.Eval("window.gauge && window.gauge.update(" + string(body) + ")")
			}
		})
	}
	ui.bind()
	w.SetHtml(indexHTML)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go app.Loop(ctx)
	go ui.trackPosition(ctx)
	w.Run()
	ui.savePosition()
}

// probe prints one source's reading. Used for troubleshooting from a terminal.
func probe(which string) int {
	c := defaultCollectors()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	now := time.Now()
	var out []any
	add := func(v any, err error) {
		if err != nil {
			out = append(out, map[string]any{"error": err.Error()})
			return
		}
		out = append(out, v)
	}
	s := loadSettings(settingsPath()).Get()
	switch which {
	case "gemini":
		add(c.Agy(ctx, s.AgyPath, now))
	case "claude":
		add(c.Claude(ctx, now))
	case "chatgpt":
		add(c.ChatGPT(ctx, now))
	case "all":
		add(c.Claude(ctx, now))
		add(c.ChatGPT(ctx, now))
		add(c.Agy(ctx, s.AgyPath, now))
	default:
		fmt.Fprintln(os.Stderr, "usage: gauge --probe gemini|claude|chatgpt|all")
		return 2
	}
	body, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(body))
	return 0
}
