# ControlTower127 — Product Requirements Document (v0.1)

| | |
| --- | --- |
| **Product** | ControlTower127 |
| **Repo** | `controltower127/controltower127` |
| **Version** | v0.2 — planning baseline, 2026-12-06 (reference analysis + implementation plan added; see §14) |
| **Owner** | `susudragon` (controltower127 org) |
| **License** | MIT |
| **Status** | Draft. No implementation yet. Every claim about feasibility below carries an evidence grade; unproven items are marked as assumptions, not facts. |

---

## §0 Working instructions for an implementation agent (Antigravity / Claude Code / Codex)

Read this section first. It defines how to turn this PRD into work.

1. **Scope rule.** Build only what is in the current milestone (see §9). Do not add a feature because it is easy; add it because a milestone line asks for it. If a milestone line is ambiguous, record the ambiguity in `OPEN-QUESTIONS.md` and implement the narrowest reading.
2. **Prove it empirically.** For every requirement, write down how it will be *observed* to work before you code it. A requirement without an observable check is not done. Use the evidence grades in §10 in your own reports.
3. **Verification gate.** A milestone is complete only when its gate script (`scripts/verify_<milestone>.sh` once it exists) runs from a clean checkout and exits 0. A green gate is a floor, not proof: attach the command, its output, and one screenshot or log excerpt per acceptance line.
4. **Local-first invariant.** The bridge must not accept a connection from a non-loopback address unless the user explicitly enabled remote mode; the default config must be unreachable from the LAN. Treat any violation as a P0 defect.
5. **No blind input.** Any code path that synthesizes keyboard or mouse input must first verify the target window and target field, and must abort with a reported error when verification fails. Never "try anyway".
6. **Small surface.** Prefer the platform's existing mechanisms (hooks, PTY, accessibility APIs) over new abstractions. Delete code before adding code.
7. **Report honestly.** A session that was not observed completing is "not verified", not "done".

---

## §1 Summary

ControlTower127 is a local bridge on the user's PC that (a) reads the state and output of AI coding agent
sessions running on that machine, and (b) accepts instructions for those sessions from a mobile remote, while
(c) enforcing turn and token budgets so a session cannot loop unattended.

Two deliverables:

- **Bridge** (this repository, MIT, open source): runs next to the agents.
- **Mobile remote** (separate Flutter app, store distribution): watch, instruct, approve.

## §2 Goals

| # | Goal | Success looks like |
| --- | --- | --- |
| G1 | See an unattended session from the phone | Open the app on the sofa, see "Claude Code — working, 12 min, 3 files changed" within 2 s of opening. |
| G2 | Answer a pending permission prompt without walking to the desk | Push arrives → approve with Face ID → agent continues, and the bridge log shows the approval with timestamp. |
| G3 | Instruct an agent that only exposes a GUI | Type one line on the phone → it appears in the target app's chat box, and the bridge reports "typed into Antigravity / main window" or refuses. |
| G4 | No runaway session | A session that repeats the same action N times, or exceeds its token budget, is stopped and reported without human presence. |
| G5 | Nothing leaks off the machine | With default config, an external port scan finds no service; no request leaves the host except configured tunnel traffic. |

## §3 Non-goals (v0.1)

- Not a hosted cloud service. No accounts, no sync server, no vendor-side data.
- Not a general remote desktop. Screen streaming is out of scope; screen *state* checks for verification only.
- Not an agent framework. It wraps existing agents; it does not orchestrate model calls itself.
- Not a multi-user product. One owner, one or more personal devices.
- Not an app-store-approved client yet; the store app is M2.

## §4 Users and jobs

**Primary user ("the operator").** One developer running agents on a home/work machine (e.g. a laptop with a
4060 GPU), often away from the desk. Job: keep work moving without being chained to the keyboard, and without
coming back to a session that burned the month's quota in a loop.

**Secondary user ("the tinkerer").** Someone who finds this repo, wants a local agent dashboard, and may
contribute. Job: clone, run, understand, extend. This is why the bridge is open source and has no cloud
dependency.

## §5 Functional requirements

IDs are stable; reference them in commits and issues.

### 5.1 Session observation (read-only)

| ID | Requirement | Acceptance |
| --- | --- | --- |
| F-101 | Discover running agent sessions on the host: CLI processes (Claude Code, Codex, Gemini CLI) and their working directories. | On a host with two agent CLIs running, `GET /api/sessions` lists both with pid, cwd, agent kind, start time. |
| F-102 | Read each session's recent output without consuming it — following the log/PTY copy, not the terminal's only stream. | A session's output is visible in the bridge *and* still visible in its terminal. |
| F-103 | Classify session state: `starting`, `working`, `waiting_for_input`, `waiting_for_approval`, `done`, `stalled`, `stopped`. | State transitions are logged with timestamps and shown in the UI; at least the 5 observable states are exercised in tests. |
| F-104 | Persist a bounded history (configurable, default last 5 MB per session) so a reconnect does not lose the session view. | Killing and reopening the phone app shows prior output up to the retained bound. |
| F-105 | Never modify agent repositories or session files while observing. | Observation-only mode runs with the workspace mounted read-only in the test harness. |
| F-106 | State honestly what each agent supports (observe / instruct / approve / stop) and why. | The session list disables an unavailable action and shows its reason; the capability table is served in the `hello` frame, never inferred by the UI. |
| F-107 | A session the bridge did not launch must never be presented as stoppable or instructable. | Sending a command to an observed session returns `target_not_verified`; a guard stop on it emits `cannot_stop` with a reason. |

### 5.2 Instruction channels

| ID | Requirement | Acceptance |
| --- | --- | --- |
| F-201 | **Radio**: deliver an instruction into an agent through a supported hook (extension / IPC / stdin), tagged with sender and timestamp. | With the window minimized and the screen locked, the instruction is received by the agent and appears in its own log. |
| F-202 | **Terminal**: write to a PTY-backed session's stdin, with a confirmation step for multi-line input. | A one-line command sent from the phone executes and its output returns to the phone. |
| F-203 | **Robot hand**: focus the target app's window, place the caret in its input field, type the instruction, press send. | With the target window partially covered, the instruction lands in the correct field; with the window hidden, the bridge refuses and reports `target_not_verified` rather than typing elsewhere. |
| F-204 | Per-session channel selection: each channel is off by default and enabled explicitly per session. | A freshly discovered session shows `radio: off, terminal: off, robot_hand: off`. |
| F-205 | Every instruction is recorded: text, channel, session, time, result. | `GET /api/sessions/{id}/commands` returns the record; a refused instruction is recorded as refused with its reason. |

### 5.3 Guard: turn limits and loop break

| ID | Requirement | Acceptance |
| --- | --- | --- |
| F-301 | Per-session turn budget (default: 40 turns) and per-task token budget (default: configurable, e.g. 200k). | Reaching the turn budget stops the session and raises `budget_exhausted`. |
| F-302 | Loop detection on a signature over (tool name, normalized arguments, repeated identical output), window of last 6 actions. | A scripted session that repeats the same edit 6 times is stopped within one action of the threshold. |
| F-303 | Stop is graceful first: send the agent's own interrupt (Ctrl-C / stop hook); escalate to process pause after a timeout; never kill without recording the transcript tail first. | Stop sequence is visible in the log with each step and its outcome. |
| F-304 | Guard is opt-out per session, and the default is on. | Turning the guard off requires a deliberate per-session toggle and is recorded. |
| F-305 | Notifications: budget threshold (80%) and loop stop both raise a push to paired devices. | Notification received on the phone; the same event appears in the bridge event log. |

### 5.4 Approval gate

| ID | Requirement | Acceptance |
| --- | --- | --- |
| F-401 | When an agent asks for permission, the bridge surfaces the *exact* request text and the command to be run. | The phone shows the command string verbatim, not a paraphrase. |
| F-402 | Approve/deny from the phone with biometric confirmation; approval is single-use. | A replayed approval token is rejected with `approval_consumed`. |
| F-403 | Approval requests expire (default 10 min) and expire to **deny**, never to allow. | An unanswered request after expiry leaves the session in `waiting_for_approval` with the request marked expired. |
| F-404 | Destructive-pattern commands (force push, `rm -rf`, credential file writes, package publish) always require approval, even if the session had auto-approve enabled. | Test with a destructive command and auto-approve on: approval is still requested. |

### 5.5 Mobile remote (M2 scope, defined now)

| ID | Requirement |
| --- | --- |
| F-501 | Session list with state, elapsed time, last output line. |
| F-502 | Session detail with live output tail and a command box. |
| F-503 | Push notifications for approval, budget, loop stop, and session done. |
| F-504 | Biometric lock (Face ID / fingerprint) on open and on approval. |
| F-505 | Demo mode: a fully simulated bridge so the app can be reviewed without a PC (also required for store review). |
| F-506 | Pairing: QR/manual token pairing with the bridge; revocable from either side. |

### 5.6 Configuration

| ID | Requirement | Acceptance |
| --- | --- | --- |
| F-601 | Single config file (`~/.controltower127/config.toml`), no secrets in the repo. | Default config binds `127.0.0.1:8787`, no remote access. |
| F-602 | Remote mode is explicit (`bind = "0.0.0.0"`), warns at startup, and documents tunnel use. | Starting with remote mode logs a warning naming the bound interfaces. |

## §6 Non-functional requirements

| ID | Requirement |
| --- | --- |
| N-101 | Idle CPU < 1% and RSS < 150 MB with 4 sessions observed. |
| N-102 | Phone → bridge action latency < 300 ms on the same LAN, p95. |
| N-103 | Bridge survives an agent crash, a session file rotation, and a phone disconnect without restarting. |
| N-104 | Single static binary per platform (Windows x64 first, then macOS arm64, Linux x64) with no runtime dependency beyond the agent CLIs themselves. (Stack choice and its reasons: `docs/IMPLEMENTATION_PLAN.md §3`.) |
| N-105 | Logs are local, rotated, and never contain full command output of secrets-bearing files by default (redaction list). |

## §7 Security and privacy

**Threat model (v0.1).** Assume: a home/office LAN shared with devices the user does not fully trust; a person
who finds an exposed port; a malicious agent output (prompt injection inside a log) that the bridge renders.

- **T-1 Unauthorized access.** Mitigation: loopback-only default, token pairing, per-device token revocation, no unauthenticated read endpoints.
- **T-2 Exposed tunnel.** Mitigation: remote mode off by default; documentation requires a private tunnel; startup warning.
- **T-3 Blind input to the wrong window.** Mitigation: F-203 verification, dry-run preview, abort-not-guess.
- **T-4 Approval spoofing / replay.** Mitigation: single-use approval, expiry-to-deny, biometric confirmation on device.
- **T-5 Prompt injection from observed output.** Mitigation: the bridge never executes instructions found in agent output; output is rendered as text; only the paired phone can submit instructions.
- **T-6 Credential exposure.** Mitigation: token stored hashed on the bridge, in the OS keychain on the phone; no logging of tokens or of file contents matching the redaction list.

## §8 Data model (draft)

```
Session   { id, agent_kind, pid, cwd, started_at, state, channels{radio,terminal,robot_hand},
            budget{turns_used, turns_max, tokens_used, tokens_max}, last_output_at }
Command   { id, session_id, channel, text, created_at, result, reason? }
Approval  { id, session_id, request_text, command_text, created_at, expires_at, decision, device_id }
Event     { id, session_id?, type, payload, created_at }   // budget_exhausted, loop_detected, stopped, ...
Device    { id, name, token_hash, paired_at, last_seen_at }
```

## §9 Milestones and gates

| Milestone | Scope | Gate |
| --- | --- | --- |
| **M0 Observation** | F-101…F-105, F-601, local web view | `verify_m0`: discovers 2 sessions, tails both, classifies states, survives restart, `ss -ltn` shows only 127.0.0.1 |
| **M1 Radio & terminal + guard** | F-201, F-202, F-204, F-205, F-301…F-304 | `verify_m1`: instruction delivered with window hidden; loop fixture stopped; budget fixture stopped; command log complete |
| **M2 Mobile remote** | F-501…F-506, push, F-305 | `verify_m2`: demo-mode flows on device; push received; approval replay rejected |
| **M3 Robot hand** | F-203 + verification harness | `verify_m3`: lands in target field with window partly covered; refuses when hidden |
| **M4 Multi-agent room** | turn-limited rooms, budget handoff | `verify_m4`: two agents complete a task in a room without exceeding the room budget |

## §10 Evidence grades

Use these in every status report. A milestone report states the grade of each acceptance line.

| Grade | Meaning |
| --- | --- |
| **E0** | Asserted only — design intent, no observation. |
| **E1** | Read from source or documentation; not executed. |
| **E2** | Executed once by the author, output captured. |
| **E3** | Executed from a clean checkout by a scripted gate, output reproducible. |

**Current grade of this PRD as a whole: E0.** Nothing here has been run. The next cheapest evidence is the
M0 spike (§11).

## §11 Open questions and the spike that settles them

| # | Question | Why it matters | How to settle it (cheapest) |
| --- | --- | --- | --- |
| Q1 | Does Antigravity expose any hook/IPC for injecting a message, or is robot hand the only path? | Decides whether "radio" is available for the primary GUI app. | **v0.2: partly answered (E1)** — observation is proven (transcript + SQLite sidecar); no input path exists in the reference. Remaining: probe its CLI/IPC on a test conversation. |
| Q2 | Can Claude Code and Codex sessions be tailed without stealing terminal output? | G1 depends on non-destructive observation. | **v0.2: answered (E1)** — the reference tails the log file, not the terminal; M0 re-proves it on Windows (`REFERENCE_ANALYSIS §3.6`). |
| Q3 | Is there a reliable "turn" signal across agents (message-level vs tool-call-level)? | F-301 needs a count both meaningful and cheap. | **v0.2: answered per agent (E1)** — signal table in `IMPLEMENTATION_PLAN §7.1`; Gemini/Antigravity need the "reply with no tool call ends the turn" rule. |
| Q4 | Windows accessibility vs macOS AX: does field verification hold under scaling and RDP? | F-203's abort-not-guess promise. | Test on Windows 125%/150% scaling and one macOS external display. |
| Q5 | Push without a cloud: local-network push (e.g. UnifiedPush/APNs via a thin relay) — which is acceptable under "no account" goal? | F-305/F-503 conflict with §3 non-goals. | Pick the least-cloud design that still notifies when the phone is off-LAN; record the trade-off. |

**Spike (0.5–1 day):** a single script that (a) starts one agent under a PTY, (b) tails it to a local page,
(c) injects one line via stdin, (d) counts and logs turns, (e) prints `ss -ltn` to prove loopback-only.
Its output is the first real evidence for M0 and the first thing to publish in this repo.

## §12 Risks

| Risk | Impact | Mitigation |
| --- | --- | --- |
| OS blocks synthetic input (UAC, accessibility, MDM) | Robot hand unusable on some machines | Radio-first design; document the permission step; fail with a clear message |
| Agents change their log/hook format | Observation breaks | Per-agent adapter modules, version-detection, degrade to raw tail |
| Store review rejects a "remote control" app | M2 blocked | Demo mode, no remote-code-execution framing, describe as monitoring + approval |
| Push requires cloud infrastructure | Conflicts with local-first promise | Local network notifications + optional relay; user-supplied credentials only |
| Scope creep into an agent framework | Never ships | §0 scope rule, milestones, non-goals |

## §13 Korean summary (요약)

- **목표**: PC에서 도는 AI 코딩 에이전트를 폰에서 지켜보고(보기), 지시하고(무전기·터미널·로봇 손),
  무한루프·예산 초과를 막고(가드), 권한 요청을 생체인증으로 승인(승인 게이트)하는 로컬 브리지.
- **구조**: PC 브리지(이 레포, MIT, 오픈소스) + Flutter 모바일 앱(별도, 스토어 배포).
- **안전 원칙**: 기본 `127.0.0.1` 바인딩, 원격은 사설 터널 경유, 입력 채널은 세션별 명시 허용,
  로봇 손은 대상 창 검증 실패 시 입력하지 않고 중단, 승인은 1회용·만료 시 거절.
- **현재 상태**: v0.2 기획(E0). 레퍼런스 분석(`docs/REFERENCE_ANALYSIS.md`)과 구현 계획(`docs/IMPLEMENTATION_PLAN.md`)을 마쳤고,
  구현 전이며, 가장 먼저 할 일은 M0 스파이크(Claude 관찰 → 상태 판별 → 루프백 확인)를 돌려 첫 E2 증거를 만드는 것.
- **다음 단계**: 구현 계획 §3(Go 단일 바이너리)·§9(스킨 분리)·§10(M0 게이트)을 확인하고, 첫 PR 3개(§14)를 올리는 것.

---

## §14 Changelog

### v0.2 — 2026-12-06

- Added `docs/REFERENCE_ANALYSIS.md` (E1, code-read) and `docs/IMPLEMENTATION_PLAN.md` (E0 design),
  with a Korean summary in each.
- Added F-106 (capability honesty) and F-107 (ownership limit on instruct/stop) — both follow directly
  from the reference's `isExternal` design (`REFERENCE_ANALYSIS §5.2`).
- §11 Q1–Q3 marked answered at E1 with the source; Q6–Q8 added in the implementation plan (§13 there).
- N-104 annotated with the stack decision (Go single binary); no requirement changed.

### v0.1 — 2026-12-06

- Initial README + PRD published (`d628539`).
