# ControlTower127

**Remote command & monitoring bridge for local AI coding agents (Claude Code, Codex, Antigravity, Gemini CLI)**

ControlTower127 turns the AI coding agents running on your own machine into something you can watch and
direct from your phone. It is a small local bridge on your PC plus a mobile remote. Nothing leaves your
network unless you open a tunnel yourself — or switch on the optional Telegram bot, and then only a redacted
summary crosses, through Telegram's own servers, with your acknowledgement first.

The `127` in the name is `127.0.0.1`: this is a tool built to stay on localhost first.

> **Status: M0 implemented (v0.3.2, 2026-12-07).** The bridge now runs: three read-only adapters (Claude Code,
> Codex, `agy`), the `ct127/v1` frame schema, a loopback HTTP/WebSocket API, the transport registry with its
> disclosures, and a gate you can run yourself.
>
> ```
> $ scripts/verify_m0.sh
> GATE m0 PASS 24/24  (discovery=3 tail=3 restart=ok loopback=ok readonly=ok schema=ok disclosure=3 redaction=ok)
> ```
>
> Evidence, environment and limits: [`docs/EVIDENCE.md`](docs/EVIDENCE.md). `PRD.md` is the source of truth for
> scope; `docs/REFERENCE_ANALYSIS.md` records what existing tools actually do (read from their source);
> `docs/IMPLEMENTATION_PLAN.md` is the architecture, stack and milestone plan. M1 is the Telegram remote.

## Documentation

| Document | What it answers |
| --- | --- |
| [`PRD.md`](PRD.md) | What the product is, requirement IDs, threats, milestones, evidence grades |
| [`docs/REFERENCE_ANALYSIS.md`](docs/REFERENCE_ANALYSIS.md) | Where each agent keeps its state, how it is read, where input can and cannot go, and what a fork of the leading reference would really cost |
| [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) | Technology choice, event schema, adapter contract, guard and security design, skin system, gates, first PRs |

---

## The problem

People already leave long-running agent sessions (Claude Code, Codex, Antigravity, Gemini CLI) working on a
home or office machine. Today the only way to check on them is to walk back to the keyboard:

- You cannot see whether an agent is still working, waiting for approval, or stuck in a loop.
- You cannot answer a permission prompt from outside the desk.
- You cannot type a follow-up instruction into an app that has no API — only a chat box on screen.

## What ControlTower127 does

**1. Watch — read-only observation.**
The bridge reads local agent sessions, their logs and their state (working / waiting for input / done / stuck)
and exposes them to the mobile remote. Read-only. No writes to the agent, no code execution.

**2. Talk — two input channels, used where each one is reliable.**

| Channel | How it works | Use when |
| --- | --- | --- |
| **Terminal** | Write to the session's stdin and mirror its PTY output. | CLI agents — the reliable path to *instruct* a running session. Requires the session to be launched by the bridge. |
| **Radio** | A supported hook / IPC inside the agent. Today the proven use is **answering a permission request** (the hook blocks and returns the decision); prompt injection through a hook is not offered by the agents we studied. | An agent supports an answer-capable hook. |
| **Robot hand** | Screen-level UI automation: find the app window, focus its chat box, type the instruction as a user would. | The app only offers a GUI chat box and no hook (e.g. Antigravity). |

Radio is preferred where it exists. Robot hand is the fallback for GUI-only apps, and it is inherently
brittle: if the window is hidden, moved, or restyled, it can click the wrong place. The bridge therefore
never sends a robot-hand action blind — it verifies the target window and input field before typing, and
reports failure instead of guessing.

**The ownership rule.** A session the bridge launched can be instructed and stopped. A session it merely
discovered — one the user started in their own terminal — is **watch-only**, and the UI says so
(`PRD.md` F-106/F-107). See `docs/REFERENCE_ANALYSIS.md §5`.

**Antigravity: the CLI first.** Your daily driver is `agy`, the official terminal build. It is a TUI, so the
tower treats it like any other CLI agent — watch its transcript, and (from M1) type into a session the tower
launched. The GUI-only window keeps the robot hand as a **fallback** in M3, with target verification and
abort-not-guess. No code path types blind.

**Dangerous commands are refused, not just reported.** `rm -rf` outside a session's temp dir, `sudo`, writes to
`~/.ssh/**`, reading `.env`/keys into a tail, `chmod 777`, `curl … | sh`, force-push to a default branch, package
publish and `DROP` are a **default block / reconfirm** list. A block is published with the pattern id, never the
command text, so the guard cannot leak what it refused.

**3. Guard — turn limits and loop breaks.**
Agent sessions burn tokens in circles. The bridge enforces a per-session turn budget and per-task token
budget, detects repeated identical actions (loop signature), and stops the session — or asks you — instead
of letting it run all night.

**4. Approve — push to your phone.**
When an agent asks for permission or a budget threshold is hit, the remote gets a notification with the exact
command and you approve or deny: biometric (Face ID / fingerprint) confirmation, no plaintext token sitting in a
notification. The Telegram remote (M1) announces the request; the decision itself needs the app's biometric (M2).

## Three ways to connect — and what each one tells you first

You choose how the remote reaches the bridge. Nothing is enabled silently, and the choice is reversible.

| Transport | Default | Where your data goes | What is on screen before you can turn it on |
| --- | --- | --- | --- |
| **Local web** — this PC's browser | **on** | Nowhere. Served on `127.0.0.1`; no packet leaves the machine. | "이 PC(127.0.0.1)에서만 접속할 수 있습니다. 외부 네트워크로 데이터가 나가지 않습니다." |
| **LAN / Tailscale** — the phone app | off until paired | Same Wi-Fi (the host's local IP) or your own private Tailscale/WireGuard tunnel. No port opened to the public internet. | "같은 와이파이(로컬 IP) 또는 개인 Tailscale 터널 안에서만 연결됩니다. 공용 인터넷에 포트를 열지 않습니다." |
| **Telegram bot** — optional | off | Through **Telegram's own servers** (`api.telegram.org`), outbound long-poll only. Summaries and masking, never full code or logs. Rooms: one topic per project, `@claude`/`@codex`/`@agy`/`@gemini` mentions, baton-pass summary. | "알림과 명령이 Telegram 공식 서버를 거쳐 전달됩니다. 민감한 코드·로그 본문은 요약/마스킹하며, 설정 시 본인 Telegram User ID 허용 목록(allowlist)을 필수로 등록해야 합니다." |

Every transport follows the same three steps — **disclosure → numbered guide → explicit confirmation** — and the
confirmation is recorded. If a later version changes the wording, it asks again.

What the Telegram bot deliberately does **not** do: it does not approve anything. Approvals need a biometric on a
paired device (Face ID / fingerprint), so the bot announces the exact command and links you back to the app
(`PRD.md` F-708). It also refuses to start without a numeric User ID allowlist, and it opens no inbound port — the
bridge only calls out to Telegram.

## Architecture

```
┌────────────────────────────── PC (your machine) ──────────────────────────────┐
│                                                                               │
│  Claude Code / Codex / Antigravity / Gemini CLI / terminal sessions           │
│         │  radio (hook / IPC)      │  PTY (stdin→, ←stdout)   │  screen (UI)  │
│         ▼                          ▼                          ▼               │
│  ┌──────────────────────── ControlTower127 bridge (this repo) ─────────────┐  │
│  │  session reader · command router · turn/loop guard · approval gate      │  │
│  │  transports — one schema (`ct127/v1`), three doors:                     │  │
│  │    local_web  127.0.0.1 + token          (on by default)                │  │
│  │    lan_app    LAN / Tailscale + token    (after pairing)                │  │
│  │    telegram   outbound long-poll only    (optional, off)                │  │
│  └─────────────────────────────────────────────────────────────────────────┘  │
└───────────────────────────────────┬───────────────────────────────────────────┘
                                    │  same LAN, or your own tunnel (e.g. Tailscale)
                                    ▼
                    ┌───────────────────────────────┐
                    │  Mobile remote (Flutter app)  │
                    │  live sessions · command box  │
                    │  push approval · Face ID lock │
                    │  demo mode                    │
                    └───────────────────────────────┘

   optional third door:  PC bridge ──outbound HTTPS long-poll──▶ api.telegram.org ──▶ Telegram app
                         (notifications and instructions; no approvals, no inbound port)
```

- **PC bridge — open source (this repository).** Runs where the agents run. Anyone can read the code and run
  it. Ships with the radio hook examples, the terminal driver, the guard, and the local API.
- **Mobile remote — separate app.** Flutter, distributed through the app stores. Covers the phone side that a
  browser tab cannot do well: push notifications, biometrics, offline session cache, demo mode.

The split is deliberate: the part that touches your machine is auditable, and the part that needs store
distribution is a thin client over a documented local API.

## Security posture (v0.3)

- Binds to `127.0.0.1` by default. Nothing is reachable from the network unless you explicitly change it.
- Remote access is meant to go through a private tunnel you control (Tailscale, WireGuard, SSH port-forward),
  never a public port forward.
- **Three transports, each off until you turn it on and acknowledge its disclosure.** `local_web` stays on as the
  recovery path; `lan_app` and `telegram` are off by default.
- **Telegram, if you enable it:** outbound long-poll only (no inbound port, no webhook), a mandatory numeric User
  ID allowlist that fails closed, the bot token in an owner-only file outside `config.toml`, summaries and masking
  before anything is sent, and no approval decisions in the chat. Revoking it is @BotFather `/revoke` plus deleting
  the token file.
- Token-based pairing between bridge and phone; the token can be revoked from the bridge.
- No telemetry, no analytics, no outbound calls except the ones you configure.
- Read-only by default: observation and approval work without granting any input capability. Radio, terminal
  and robot-hand input are each enabled per session, explicitly.
- Robot hand asks the OS for accessibility / input-synthesis permission once, in your own session.
- Destructive commands are gated: the bridge shows the exact command text on the phone before it is sent.

## Roadmap

Order set on 2026-12-07: **the Telegram bot comes first as a full remote; the Flutter app follows.** The bridge
work the bot needs (launching sessions itself, turn/loop stop) ships with it.

| Milestone | Scope |
| --- | --- |
| **M0 — Observation** ✅ | Session discovery + log tail for Claude, Codex and `agy`; local web view; read-only API; transport registry with the three disclosures. Gate: 24/24. |
| **M1 — Telegram remote (first)** | The bot as a working remote: disclosure + guide, allowlist fail-closed, notifications, watch, instruct owned sessions, turn/loop stop. Approvals stay in the app. |
| **M1.5 — Radio & stop ladder** | Hook-based input (permission answers), escalation interrupt → pause → kill, guard opt-out. |
| **M2 — Mobile remote** | Flutter app: session list, live output, command box, push approval, biometric lock, demo mode. |
| **M3 — Robot hand (fallback)** | Verified GUI automation for the Antigravity IDE window, with dry-run preview and failure reporting. |
| **M4 — Multi-agent room** | Turn-limited, budget-limited rooms where several agents hand work to each other without runaway loops. |

## Skins: the skin is not the instrument panel

The bridge serves `ct127/v1` and never knows a skin exists. A skin decides how it looks — tokens, layout, assets —
and nothing else. The default skin is **`mini-3d-office`**: an angular low-poly 3D diorama office in the
DS~3DS-era Pokémon / miniature-toy spirit, with a desk per session, a `!` speech bubble when an approval is
waiting, and a looping sweat animation when a session is quiet for too long. It is a data-only pack plus one
builtin renderer.

`web/` in this repo is **cockpit-lite**, the plain bootstrap page M0 uses to prove the seam. The real skin lands in
`app/lib/skins/**` and is allowed to touch nothing under `internal/` or `cmd/` — that single diff rule is the test
that the separation is real.

## Prior art and license

ControlTower127 is an independent implementation. Its direction is informed by open-source projects in this
space — notably [`pixel-agents-hq/pixel-agents`](https://github.com/pixel-agents-hq/pixel-agents) (MIT), whose
approach to visualizing agent sessions is worth studying, and its community forks that added browser-side
remote terminals. Where code is adapted from an MIT project, its copyright notice is kept.

Released under the [MIT License](LICENSE).

## 한국어 요약

**ControlTower127**은 집(PC)에서 돌아가는 AI 코딩 에이전트(Claude Code·Codex·Antigravity·Gemini CLI)를
폰에서 **지켜보고 지시하는** 로컬 브리지 + 모바일 리모컨입니다.

- **보기**: 로컬 세션·로그·상태(작업 중 / 입력 대기 / 완료 / 멈춤)를 읽기 전용으로 확인
- **말 걸기**: ① 터미널 stdin(가장 확실 — 단, 브릿지가 띄운 세션만) ② 무전기(에이전트 훅 — 지금은 승인 응답이 확실한 용도) ③ GUI만 있는 앱은 로봇 손(보조, 대상 확인 실패 시 중단). **Antigravity는 `agy` CLI가 1순위**라 ①로 지시합니다
- **리모컨 연결 선택**: ① 이 PC 브라우저(기본, 밖으로 안 나감) ② 같은 와이파이·개인 Tailscale의 폰 앱(공용 포트 안 엶) ③ **선택형 텔레그램 봇**(Telegram 공식 서버 경유·요약/마스킹·User ID 허용목록 필수). 켜기 전에 **고지 → 가이드 → 명시적 확인**, 승인은 앱에서만. **1차 구현은 텔레그램 봇(M1), 폰 앱은 그 다음(M2)**. 텔레그램은 **프로젝트별 토픽 + `@AI` 멘션 + 바통터치 요약**의 방 구조
- **말리지 않게**: 턴·토큰 예산과 무한루프 감지로 자동 중단
- **승인**: 권한 요청·예산 초과를 푸시로 받아 생체인증으로 승인
- **안전**: 기본 `127.0.0.1` 바인딩, 원격은 본인이 만든 사설 터널(Tailscale 등) 경유, 텔레메트리 없음
- **스킨**: 화면(스킨)과 계기판(이벤트)을 분리해 벽지만 갈아끼우는 구조. 기본 스킨은 **`mini-3d-office`**(각진 로우폴리 3D 디오라마 사무실, `!` 승인 말풍선, 무한루프 땀 연출)
- **라이선스**: MIT

현재는 **M0 구현·검증 완료(v0.3.2, E3)** 이며 `scripts/verify_m0.sh`가 `GATE m0 PASS 24/24`를 출력합니다. 범위는 [PRD.md](PRD.md),
레퍼런스 실사는 [docs/REFERENCE_ANALYSIS.md](docs/REFERENCE_ANALYSIS.md),
구현 계획은 [docs/IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md)를 보세요.
