# Gauge 설치 지시문 (AI 에이전트용)

아래 `---` 사이의 내용을 **Claude Code**나 **Codex** 같은 AI 코딩 에이전트에게 그대로 붙여 넣으세요.
에이전트가 환경을 확인하고, 설치하고, 동작까지 확인합니다. 로그인처럼 직접 해야 하는 일만 안내합니다.

---

Windows용 사용량 위젯 **Gauge**(https://github.com/lbg030/gauge)를 이 PC에 설치하고 동작을 확인해 줘. 아래 순서를 따르고, 각 단계의 결과를 짧게 알려 줘.

## 지켜야 할 규칙

- 로그인 토큰·비밀번호·인증 코드를 읽거나, 출력하거나, 다른 곳에 저장하지 마. 로그인은 내가 직접 한다.
- `~/.claude/.credentials.json`, `~/.codex/auth.json` 파일은 **존재 여부만** 확인하고 내용은 열지 마.
- 모델을 호출해 사용량을 소모하는 명령(`claude -p`, `codex exec` 등)은 실행하지 마.
- 새 프로그램을 설치하기 전에는 무엇을 설치할지 말하고 내 허락을 받아.

## 1. 환경 확인

1. Windows 10 또는 11인지 확인해.
2. WebView2 런타임이 있는지 확인해. 레지스트리 `HKLM\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`의 `pv` 값을 보면 돼. 없으면 https://developer.microsoft.com/microsoft-edge/webview2/ 에서 받으라고 안내해.
3. 아래 CLI가 설치되어 있는지 각각 확인하고 표로 보여 줘.

   | 서비스 | 확인 방법 | 로그인 상태 확인 |
   |---|---|---|
   | Claude | `claude --version` | `~/.claude/.credentials.json` 존재 여부 |
   | ChatGPT | `codex --version` | `codex login status` |
   | Gemini | `agy --version` (없으면 `%LOCALAPPDATA%\agy\bin\agy.exe`) | `agy usage --json`의 `status`가 `SUCCESS`인지 |

4. 설치되지 않았거나 로그인되지 않은 서비스가 있으면, 내가 직접 할 일을 알려 줘.
   - Claude: Claude Code를 설치하고 `claude` 실행 후 `/login`으로 **구독 계정**에 로그인
   - ChatGPT: Codex CLI를 설치하고 `codex login`으로 **ChatGPT 계정**에 로그인 (API 키 로그인은 사용량이 보이지 않음)
   - Gemini: Antigravity CLI를 설치하고 `agy login`

   하나도 준비되지 않았다면 여기서 멈추고 알려 줘. 일부만 준비됐다면 계속 진행해.

## 2. 설치

1. 설치 폴더를 정해. 기본값은 `%LOCALAPPDATA%\Programs\Gauge`이고, 내가 다른 곳을 원하면 그곳으로 해.
2. 최신 릴리스를 받아:

   ```powershell
   $dir = "$env:LOCALAPPDATA\Programs\Gauge"
   New-Item -ItemType Directory -Force $dir | Out-Null
   Invoke-WebRequest https://github.com/lbg030/gauge/releases/latest/download/gauge.exe -OutFile "$dir\gauge.exe"
   Unblock-File "$dir\gauge.exe"
   ```

3. 받은 파일의 크기와 SHA-256을 보여 줘. 릴리스 페이지에 해시가 적혀 있으면 서로 비교해.

## 3. 동작 확인

1. 준비된 서비스마다 `& "$dir\gauge.exe" --probe <claude|chatgpt|gemini>`를 실행해.
   - 출력 JSON의 `status`, `plan`, 각 한도의 `remaining_pct`와 `resets_at`만 요약해 줘.
   - `error` 코드가 나오면 README의 "문제 해결" 표에 따라 원인과 해결 방법을 알려 줘.
2. `gauge.exe`를 실행해 창을 띄워.

## 4. 마무리 안내

내게 다음을 알려 줘.

- **설정:** 오른쪽 위 ⚙에서 준비되지 않은 서비스를 끄고, 필요하면 **Windows 시작 시 실행**을 켜면 된다.
- **단축키:** `R` 새로고침, `U` 남음/사용 전환, `T` 항상 위, `M` 미니 보기.
- **빨리 쓰고 있다는 표시:** 막대의 사선 무늬와 `N%p 빠름`은 시간보다 그만큼 빨리 쓰고 있다는 뜻이다.
- **삭제 방법:** 설치 폴더, `%APPDATA%\Gauge`, `%LOCALAPPDATA%\Gauge`를 지운다. 자동 실행을 켰다면 먼저 설정에서 끈다.

---
