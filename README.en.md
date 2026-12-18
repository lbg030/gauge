<div align="center">

# Gauge

**A Windows widget that shows your Claude · ChatGPT · Gemini usage limits at a glance**

See how much of the 5-hour and weekly limits is left, and when they reset, in a small window on your desktop.

[한국어](README.md) | **English**

<img src="docs/screenshot.jpg" width="300" alt="Gauge window (sample values)">

</div>

---

## Features

- **No browser needed** — reads with the account the official CLIs (Claude Code · Codex · agy) are signed in with.
- **Uses no tokens** — calls only the usage endpoints, never a model.
- **Keeps you signed in** — renews the Claude and ChatGPT sign-ins before they expire.
- **Pace warning** — when you use a limit even slightly faster than time passes, a chip next to the service name says so, e.g. `5-hour +7`, without opening the card. Cards keep their size.
- **Clean window** — Gauge draws its own title bar instead of the Windows one, and the window height follows its content.
- **Lightweight** — one 8 MB executable. No installer, no server, no API keys.

## Quick start

1. **Prepare** — install the CLI for each service you want to see and sign in once.

   | Service | You need | Sign in |
   |---|---|---|
   | Claude | [Claude Code](https://docs.claude.com/en/docs/claude-code) (subscription account) | run `claude`, then `/login` |
   | ChatGPT | [Codex CLI](https://github.com/openai/codex) (ChatGPT account) | `codex login` |
   | Gemini · Agy Claude/GPT | Antigravity CLI `agy` | `agy login` |

   > One service is enough. Turn off the others in Settings.

2. **Download** — get `gauge.exe` from [Releases](../../releases/latest) and put it in any folder.

3. **Run** — double-click `gauge.exe`.
   If SmartScreen warns on first launch, choose **More info → Run anyway** (the file is not code-signed).

> 🤖 **Set it up with an AI agent** — paste the instructions in [Prompt.md](Prompt.md) into Claude Code or Codex, and it will install and check everything for you.

## Reading the window

| Element | Meaning |
|---|---|
| Big number | 5-hour limit left (press `U` to show used instead) |
| Thick bar / thin bar | 5-hour limit / weekly limit |
| Color | 🟢 50% or more · 🟠 20% or more · 🔴 below 20% |
| Thin tick on a bar | Where you would be if usage kept pace with time |
| Hatched band | How far usage is past the tick (ahead of time) |
| Chip by the name, e.g. `5-hour +7` | That window is 7 points ahead of time. ⚪ under 10 · 🟠 10 or more · 🔴 20 or more. Hover to see when it would run out at this pace |
| `Agy Claude/GPT` | The Claude and GPT model limits inside Antigravity (separate from Gemini) |
| Click a card | Every limit with its exact reset time |
| `조회 대기` (waiting) | The service throttled lookups; Gauge retries at the shown time |

**Title bar** from the left: `12s ago` (click to refresh) · left/used switch · always on top · mini view · settings · minimize · quit. The thin green line under it fills up until the next automatic refresh.

**Moving and sizing** drag an empty spot of the title bar to move the window, drag its left or right edge to change the width (at least 265 px; the height is automatic). In the mini view, drag a row to move it and hover to see the buttons. Position and size are kept for the next start.

**Keys** `R` refresh · `U` left/used · `T` always on top · `M` mini view

**Settings** (the settings button in the title bar) services on/off · refresh interval (default 2 min) · language (Korean/English) · `agy.exe` path · start with Windows

## How it works

| Service | Reads from | When the sign-in expires |
|---|---|---|
| Claude | `~/.claude/.credentials.json` → Anthropic usage API | runs `claude mcp list` hidden, so Claude Code renews it |
| ChatGPT | `~/.codex/auth.json` → ChatGPT usage API | renews it the way Codex does, under Codex's own lock file |
| Gemini · Agy Claude/GPT | `agy usage --json` (same values as `/usage` in agy) | agy renews its own sign-in on every run |

- Sign-in tokens are used only for the request to their own service. They are never logged, shown or sent anywhere else.
- These are not public, stable APIs; a change on the service side may break a reading.
- Data: settings in `%APPDATA%\Gauge\settings.json` · WebView2 data in `%LOCALAPPDATA%\Gauge`

## Troubleshooting

| Message | Fix |
|---|---|
| sign-in not found | Install that CLI and sign in |
| automatic renewal failed | Sign in again: `claude` then `/login`, or `codex login` |
| agy not found | Set the full path to `agy.exe` in Settings |
| No window appears | Install the [WebView2 runtime](https://developer.microsoft.com/microsoft-edge/webview2/) (built into Windows 11) |

To see exactly what one source reads:

```powershell
.\gauge.exe --probe all    # or claude, chatgpt, gemini
```

## Build from source

Go 1.24 or later, Windows 10/11.

```powershell
go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=1.1.0" -o gauge.exe .
```

`-X main.version=…` sets the version shown in the refresh button's tooltip (`dev` without it).

The icon is in `rsrc_windows_amd64.syso`, which `go build` links in automatically. To change it, edit `tools/icongen/main.go` and run `go run ./tools/icongen`.

## Credits · License

Rebuilt as a standalone Windows app from the ideas and code of [donasman/leeway](https://github.com/donasman/leeway) (MIT). [MIT License](LICENSE).

Claude, ChatGPT and Gemini are trademarks of their respective owners. This project is not affiliated with them.
