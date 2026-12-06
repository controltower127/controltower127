# ControlTower127

**Remote command & monitoring bridge for local AI coding agents (Claude Code, Codex, Antigravity, Gemini CLI)**

ControlTower127 turns the AI coding agents running on your own machine into something you can watch and
direct from your phone. It is a small local bridge on your PC plus a mobile remote — nothing leaves your
network unless you open a tunnel yourself.

The `127` in the name is `127.0.0.1`: this is a tool built to stay on localhost first.

> **Status: planning (v0.2).** This repository holds the product definition and will carry the open-source
> PC bridge. No runnable code has been published yet. `PRD.md` is the source of truth for scope;
> `docs/REFERENCE_ANALYSIS.md` records what existing tools actually do (read from their source), and
> `docs/IMPLEMENTATION_PLAN.md` is the architecture, stack and milestone plan.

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

**3. Guard — turn limits and loop breaks.**
Agent sessions burn tokens in circles. The bridge enforces a per-session turn budget and per-task token
budget, detects repeated identical actions (loop signature), and stops the session — or asks you — instead
of letting it run all night.

**4. Approve — push to your phone.**
When an agent asks for permission or a budget threshold is hit, the mobile remote gets a push notification and
you approve or deny from the lock screen: biometric (Face ID / fingerprint) confirmation, no plaintext token
sitting in a notification.

## Architecture

```
┌────────────────────────────── PC (your machine) ──────────────────────────────┐
│                                                                               │
│  Claude Code / Codex / Antigravity / Gemini CLI / terminal sessions           │
│         │  radio (hook / IPC)      │  PTY (stdin→, ←stdout)   │  screen (UI)  │
│         ▼                          ▼                          ▼               │
│  ┌──────────────────────── ControlTower127 bridge (this repo) ─────────────┐  │
│  │  session reader · command router · turn/loop guard · approval gate      │  │
│  │  transport: HTTP + WebSocket on 127.0.0.1 only (token required)         │  │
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
```

- **PC bridge — open source (this repository).** Runs where the agents run. Anyone can read the code and run
  it. Ships with the radio hook examples, the terminal driver, the guard, and the local API.
- **Mobile remote — separate app.** Flutter, distributed through the app stores. Covers the phone side that a
  browser tab cannot do well: push notifications, biometrics, offline session cache, demo mode.

The split is deliberate: the part that touches your machine is auditable, and the part that needs store
distribution is a thin client over a documented local API.

## Security posture (v0.1)

- Binds to `127.0.0.1` by default. Nothing is reachable from the network unless you explicitly change it.
- Remote access is meant to go through a private tunnel you control (Tailscale, WireGuard, SSH port-forward),
  never a public port forward.
- Token-based pairing between bridge and phone; the token can be revoked from the bridge.
- No telemetry, no analytics, no outbound calls except the ones you configure.
- Read-only by default: observation and approval work without granting any input capability. Radio, terminal
  and robot-hand input are each enabled per session, explicitly.
- Robot hand asks the OS for accessibility / input-synthesis permission once, in your own session.
- Destructive commands are gated: the bridge shows the exact command text on the phone before it is sent.

## Roadmap

| Milestone | Scope |
| --- | --- |
| **M0 — Observation** | Session discovery + log tail for CLI agents; local web view; read-only API. |
| **M1 — Radio & terminal** | Hook-based command injection for at least one agent; PTY driver; turn budget and loop break. |
| **M2 — Mobile remote** | Flutter app: session list, live output, command box, push approval, biometric lock, demo mode. |
| **M3 — Robot hand** | Verified GUI automation for hook-less apps, with dry-run preview and failure reporting. |
| **M4 — Multi-agent room** | Turn-limited, budget-limited rooms where several agents hand work to each other without runaway loops. |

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
- **말 걸기**: ① 터미널 stdin(가장 확실 — 단, 브릿지가 띄운 세션만) ② 무전기(에이전트 훅 — 지금은 승인 응답이 확실한 용도) ③ GUI만 있는 앱은 로봇 손(화면 UI 자동 입력, 대상 확인 실패 시 중단)
- **말리지 않게**: 턴·토큰 예산과 무한루프 감지로 자동 중단
- **승인**: 권한 요청·예산 초과를 푸시로 받아 생체인증으로 승인
- **안전**: 기본 `127.0.0.1` 바인딩, 원격은 본인이 만든 사설 터널(Tailscale 등) 경유, 텔레메트리 없음
- **스킨**: 화면(스킨)과 계기판(이벤트)을 분리해 벽지만 갈아끼우는 구조
- **라이선스**: MIT

현재는 **v0.2 기획 단계**이며, 실행 코드는 아직 없습니다. 범위는 [PRD.md](PRD.md),
레퍼런스 실사는 [docs/REFERENCE_ANALYSIS.md](docs/REFERENCE_ANALYSIS.md),
구현 계획은 [docs/IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md)를 보세요.
