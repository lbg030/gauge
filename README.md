<div align="center">

# Gauge

**Claude · ChatGPT · Gemini 구독 사용량을 한눈에 보는 Windows 위젯**

5시간 한도와 주간 한도가 얼마나 남았는지, 언제 초기화되는지 바탕화면 구석에 띄워 둡니다.

**한국어** | [English](README.en.md)

<img src="docs/screenshot.jpg" width="300" alt="Gauge 화면 (예시 값)">

</div>

---

## 특징

- **브라우저 불필요** — 공식 CLI(Claude Code · Codex · agy)가 로그인한 계정으로 직접 읽습니다.
- **토큰 소모 없음** — 사용량 조회 API만 부르고, 모델은 호출하지 않습니다.
- **자동 로그인 갱신** — Claude · ChatGPT 로그인이 만료되기 전에 알아서 갱신합니다.
- **소비 속도 경고** — 시간보다 조금이라도 빨리 쓰고 있으면 카드를 펼치지 않아도 서비스 이름 옆에 `5시간 +7%p`처럼 바로 보입니다. 카드 크기는 그대로입니다.
- **깔끔한 창** — Windows 기본 제목 표시줄 대신 Gauge가 직접 그린 상단 바를 쓰고, 창 높이는 내용에 맞춰 저절로 바뀝니다.
- **가볍게** — 실행 파일 하나(8 MB), 설치·서버·API 키 없음.

## 빠른 시작

1. **준비** — 보고 싶은 서비스의 CLI를 설치하고 한 번 로그인합니다.

   | 서비스 | 필요한 것 | 로그인 |
   |---|---|---|
   | Claude | [Claude Code](https://docs.claude.com/en/docs/claude-code) (구독 계정) | `claude` 실행 후 `/login` |
   | ChatGPT | [Codex CLI](https://github.com/openai/codex) (ChatGPT 계정) | `codex login` |
   | Gemini · Agy Claude/GPT | Antigravity CLI `agy` | `agy login` |

   > 하나만 있어도 됩니다. 없는 서비스는 설정에서 끄면 됩니다.

2. **다운로드** — [Releases](../../releases/latest)에서 `gauge.exe`를 받아 원하는 폴더에 둡니다.

3. **실행** — `gauge.exe`를 더블클릭합니다.
   처음 실행 시 SmartScreen 경고가 뜨면 **추가 정보 → 실행**을 누르세요 (코드 서명이 없는 개인 배포 파일이라 뜨는 경고입니다).

> 🤖 **AI 에이전트로 설치하기** — [Prompt.md](Prompt.md)의 지시문을 Claude Code나 Codex에 붙여 넣으면 설치부터 확인까지 대신 진행합니다.

## 화면 읽는 법

| 요소 | 의미 |
|---|---|
| 큰 숫자 | 5시간 한도 남은 양 (`U` 키로 사용량 표시로 전환) |
| 굵은 막대 / 얇은 막대 | 5시간 한도 / 주간 한도 |
| 색 | 🟢 50% 이상 · 🟠 20% 이상 · 🔴 20% 미만 |
| 막대 위 가는 눈금 | 시간이 흐른 만큼 썼다면 있어야 할 위치 |
| 사선 무늬 | 눈금보다 많이 쓴 만큼 (시간보다 빨리 쓰는 중) |
| 이름 옆 `5시간 +7%p` | 그 기간을 시간보다 7%p 빨리 쓰는 중. ⚪ 10%p 미만 · 🟠 10%p 이상 · 🔴 20%p 이상. 마우스를 올리면 이 속도로 언제 다 쓰는지 표시 |
| `Agy Claude/GPT` | Antigravity에서 쓰는 Claude·GPT 모델 한도 (Gemini와 별도) |
| 카드 클릭 | 한도별 상세와 초기화 시각 |
| `조회 대기` | 서비스가 잦은 조회를 막음 — 정해진 시각에 자동 재시도 |

**상단 바** 왼쪽부터 `N초 전`(누르면 새로고침) · `남음/사용` 전환 · 항상 위 · 미니 보기 · 설정 · 최소화 · 종료. 아래쪽의 가는 초록 선은 다음 자동 갱신까지 남은 시간입니다.

**창 다루기** 상단 바의 빈 곳을 끌어 옮기고, 좌우 가장자리를 끌어 너비를 바꿉니다 (최소 265px, 높이는 자동). 미니 보기에서는 줄을 끌어 옮기고, 마우스를 올리면 버튼이 나타납니다. 위치와 크기는 다음 실행 때도 유지됩니다.

**단축키** `R` 새로고침 · `U` 남음/사용 · `T` 항상 위 · `M` 미니 보기

**설정** (상단 바의 설정 버튼) 서비스 켜고 끄기 · 갱신 주기(기본 2분) · 언어 · `agy.exe` 경로 · Windows 시작 시 실행

## 작동 방식

| 서비스 | 읽는 곳 | 로그인 만료 시 |
|---|---|---|
| Claude | `~/.claude/.credentials.json` → Anthropic 사용량 API | `claude mcp list`를 숨김 실행해 Claude Code가 갱신 |
| ChatGPT | `~/.codex/auth.json` → ChatGPT 사용량 API | Codex와 같은 방식·같은 잠금 파일로 직접 갱신 |
| Gemini · Agy Claude/GPT | `agy usage --json` (agy의 `/usage`와 같은 값) | agy가 실행될 때마다 스스로 갱신 |

- 로그인 토큰은 해당 서비스에 보내는 요청에만 쓰이며, 기록·출력·외부 전송하지 않습니다.
- 위 API는 공개·안정 API가 아니므로 서비스 쪽 변경으로 동작이 바뀔 수 있습니다.
- 데이터 위치: 설정 `%APPDATA%\Gauge\settings.json` · WebView2 `%LOCALAPPDATA%\Gauge`

## 문제 해결

| 증상 | 해결 |
|---|---|
| `로그인 정보를 찾지 못했습니다` | 해당 CLI를 설치하고 로그인 |
| `자동 갱신에 실패했습니다` | `claude` 실행 후 `/login`, 또는 `codex login` 으로 다시 로그인 |
| `agy를 찾지 못했습니다` | 설정에서 `agy.exe` 전체 경로 지정 |
| 창이 안 뜸 | [WebView2 런타임](https://developer.microsoft.com/microsoft-edge/webview2/) 설치 (Windows 11은 기본 포함) |

한 서비스가 무엇을 읽는지 직접 보려면:

```powershell
.\gauge.exe --probe all    # claude, chatgpt, gemini 중 하나도 가능
```

## 직접 빌드

Go 1.24 이상, Windows 10/11.

```powershell
go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=1.1.0" -o gauge.exe .
```

`-X main.version=…`은 상단 바 새로고침 버튼의 도움말에 보이는 버전입니다 (빼면 `dev`).

아이콘은 `rsrc_windows_amd64.syso`에 들어 있어 자동으로 포함됩니다. 바꾸려면 `tools/icongen/main.go`를 고친 뒤 `go run ./tools/icongen`.

## 크레딧 · 라이선스

[donasman/leeway](https://github.com/donasman/leeway) (MIT)의 아이디어와 코드를 바탕으로 독립 실행형 Windows 앱으로 다시 만들었습니다. [MIT License](LICENSE).

Claude, ChatGPT, Gemini는 각 회사의 상표이며, 이 프로젝트는 해당 회사와 관련이 없습니다.
