# Implementation Plan — ControlTower127 v0.3.1

| | |
| --- | --- |
| **Version** | v0.3.1 — 2026-12-07 (milestone order set: the Telegram remote is M1 and ships first; radio & stop ladder becomes M1.5) |
| **Status** | Planning baseline. No implementation yet. Every claim carries an evidence grade (§2.3); nothing here is E2+ until a gate runs. |
| **Companion** | `docs/REFERENCE_ANALYSIS.md` (what the references do, verified by reading their code) and `PRD.md` (requirements IDs F-101…F-602). |
| **Scope of this document** | Architecture, technology choice, module contracts, guard and security design, skin system, milestones and gates, test strategy, code budget, first PRs. |

> **쉬운 말로 먼저 (plain language first).**
> 우리 집 PC 마당에 **작은 관제탑**을 세웁니다. AI 일꾼들(Claude Code, Codex, Antigravity…)은 각자 **일기장**에 무슨 일을 했는지 적어 두는데, 관제탑은 그 일기장을 **읽기만** 해서 "지금 누가 뭘 하는지"를 압니다.
> 폰에서는 그 관제탑을 보면서 **무전기**로 말을 걸 수 있어요. 단, **관제탑이 직접 부른 일꾼에게만** 무전이 됩니다(남이 부른 일꾼은 창밖으로 구경만). 말이 안 통하는 앱(Antigravity)은 나중에 **로봇 손**으로 화면을 콕콕 찍는 방법을 쓰되, "진짜 그 창이 맞는지" 확인되면 손을 움직이고 아니면 **손을 대지 않고 멈춥니다**.
> 같은 일을 6번 반복하거나 돈(토큰)을 너무 많이 쓰면 **자동으로 전원을 내리는 안전장치**가 있고, 관제탑 **벽지(스킨)**는 계기판을 뜯지 않고 갈아끼울 수 있게 만듭니다.
>
> 폰에서 관제탑에 닿는 길은 **세 갈래**입니다 — ① 이 PC 브라우저(기본, 밖으로 안 나감) ② 같은 와이파이·개인 Tailscale의 앱 ③ **선택형 텔레그램 봇**(Telegram 서버를 거침). 어느 길이든 켜기 전에 "이 길은 데이터가 어디로 가는지" 한 문장으로 보여 주고, 확인을 받은 뒤에야 열립니다.

---

## 1. What we are building (one page)

Three boxes, one wire:

```
 Agents (user's PC)        Bridge (user's PC, this repo)          Remotes (all ct127/v1)
 ─────────────────         ─────────────────────────────          ──────────────────────
 Claude Code ─┐            ┌──────────────────────────┐
 Codex        ├─ logs ───▶ │  adapters  (read-only)   │
 Gemini CLI   │            │        │                 │          ┌──────────────────────┐
 Antigravity  │            │   session registry       │          │ local_web (embedded) │
 Grok Build ──┘            │   ├ bus (ring + seq)     │  frames  │ lan_app   (app)      │
                           │   ├ guard (turns/tokens) │ ───────▶ │ telegram  (optional) │
 owned PTY ── stdin/stdout │   ├ approve (single-use) │          └──────────────────────┘
      ▲                    │   └ command router ◀─────┼─────────── commands · approval answers
      └────────────────────┤  httpapi (127.0.0.1)     │
                           └──────────────────────────┘
```

Non-goals stay as in `PRD.md §3`: no hosted service, no accounts, no screen streaming, no agent framework, no multi-user.

**The one structural promise:** the bridge speaks a **product-neutral event schema** (`ct127/v1`, §5). Skins consume it and nothing else. Adding, replacing, or deleting a skin never touches the bridge.

The same promise governs remotes. A **transport** is a client of `ct127/v1` — the local web page, the paired
Flutter app, and the optional Telegram bot are three doors onto the same bus, not three implementations of the
product. Adding Telegram touches `internal/transport/telegram` and the disclosure catalog; it does not touch an
adapter, the guard, the approval gate, or the schema (§8.1).

**Two axes that must not be confused.** PRD §5.2's *channel* (radio / terminal / robot hand) is how an instruction
enters an agent. A *transport* is how the operator reached the bridge. Every command carries both, and the code
names them `transport` and `channel` respectively — no variable called `channel` may ever mean a transport.

---

## 2. Engineering rules this plan is held to

### 2.1 The four principles, made concrete

| # | Principle | What it means in this repo | How it is checked |
| --- | --- | --- | --- |
| P1 | **속도 100배 (speed)** | Budgets, not slogans: cold start ≤ 150 ms; event → phone ≤ 100 ms p95 on LAN; 4 observed sessions ≤ 0.5 % CPU; idle RSS ≤ 40 MB; 90 % of sessions discovered ≤ 1 s after start. | `bench/` scripts print a table; any PR touching adapters/bus must paste the table in the description. |
| P2 | **코드 절반 삭제 (halve the code)** | A hard LOC budget (§12) and a dependency cap (≤ 7 direct). One binary does server, hook shim, and CLI. "No feature without deleting something." | `scripts/loc_budget.sh` fails CI when a module exceeds its budget. |
| P3 | **버그 속성 테스트화 (property tests)** | Every parser and state machine has properties (§11) run against generated and real-fixture inputs, including malformed ones. | `go test -run Property ./...` in the gate; shrinking enabled (`pgregory.net/rapid`). |
| P4 | **불변조건 증명 / 반례 탐색** | Ten invariants (§7.5) each have a test that actively tries to break them; a violated invariant is a P0 defect, not a warning. | `scripts/verify_invariants.sh`; a failing property prints the shrunk counterexample into the gate report. |

### 2.2 Gates

A milestone is done when `scripts/verify_<milestone>.sh` runs from a clean checkout, on **Windows and Linux**, and exits 0. The script prints one machine-readable summary line per acceptance line:

```
GATE m0 PASS 24/24  (discovery=2 tail=2 restart=ok loopback=ok readonly=ok)  7.4s
```

### 2.3 Evidence grades (unchanged from PRD §10)

`E0` asserted · `E1` read from source/docs, not executed · `E2` executed once by the author with output captured · `E3` re-executed by a scripted gate from a clean checkout.

This document: **E0** for design, **E1** for every "the reference does X" claim. First E2 evidence will be the M0 spike (§10).

---

## 3. Technology choice

### 3.1 Recommendation: **Go, single static binary**

| Criterion | Go | Node/TypeScript (reference stack) | Rust |
| --- | --- | --- | --- |
| Distribution | one `ct127.exe`, no runtime | npm + **native `node-pty`**; two documented install failure modes incl. npm ≥ 11.16 blocking its post-install chmod (`REFERENCE_ANALYSIS §9`) | one binary |
| Idle memory (est.) | 25–40 MB | 80–150 MB (Node + Fastify + xterm mirror) | 15–30 MB |
| Cold start | ~20 ms | ~200–400 ms | ~5 ms |
| Windows PTY | ConPTY (`UserExistsError/conpty`) | node-pty (native) | ConPTY crates, fewer maintained |
| Hook shim | **same binary** (`ct127 hook claude`) → zero extra runtime | needs `node` on PATH forever | same binary |
| Reading Antigravity's SQLite | `modernc.org/sqlite` (pure Go, build-tagged, optional) | `node:sqlite` (Node ≥ 22.5) | `rusqlite` (bundled C) |
| Iteration speed for JSON/log plumbing | fast | fastest | slowest |
| Property testing | `rapid` (shrinking) | fast-check | proptest |
| Robot hand (M3, Windows UIA) | helper process (C#/PowerShell) either way | same | same |

**Decision: Go (current stable, ≥ 1.23).** Reasons, in order: (1) the product's riskiest install surface is a native PTY module, and Go removes it; (2) one binary can be server *and* the hook command that edits `~/.claude/settings.json` points at — that is the single biggest code deletion available to us; (3) memory and start-time headroom for P1; (4) cross-compilation for Windows/macOS/Linux from one machine.

**What we give up:** we cannot copy the reference's TypeScript line-for-line. We do not want to (see `REFERENCE_ANALYSIS §9`); we copy the *formats*, which are data, not code.

**Fallback rule:** if an adapter's format turns out to be undocumented and painful, a throwaway Node/Python probe may live in `spikes/` to learn the format, and is deleted once the Go adapter passes its fixtures. `spikes/` never ships and never gets a CI gate.

### 3.2 Direct dependencies (cap: 7)

| Purpose | Module | Why |
| --- | --- | --- |
| WebSocket | `github.com/coder/websocket` | small, context-aware, no reflect-heavy framing |
| PTY (unix) | `github.com/creack/pty` | the de-facto choice |
| PTY (windows) | `github.com/UserExistsError/conpty` | ConPTY wrapper, `windows` build tag |
| Config | `github.com/BurntSushi/toml` | `config.toml` per F-601 |
| Property tests | `pgregory.net/rapid` | shrinking; test-only |
| Antigravity cwd (optional) | `modernc.org/sqlite` | behind `-tags sqlite`; without the tag Antigravity is observed with `cwd=""` and shown as "unknown folder" |
| — | stdlib for everything else | `net/http`, `embed`, `crypto/*`, `encoding/json`, `log/slog` |

### 3.3 PRD change this implies

`PRD.md N-104` already says "single static binary per platform (Windows x64 first…)". The Node option would have contradicted it; Go keeps it. **No requirement change**, but §9 gets a cross-reference to this section so the stack is not re-litigated per milestone.

---

## 4. Repository layout

```
cmd/ct127/main.go              # subcommands: up | hook <agent> | pair | doctor | tail
internal/adapter/              # one package per agent, no shared mutable state
  adapter.go                   #   Observer + Reducer contracts, Capability
  claude/                      #   hooks (server side) + transcript tail
  codex/  gemini/  antigravity/  grok/
internal/session/              # registry: id, ownership, capabilities, state machine
internal/bus/                  # ring buffer, monotonic seq, fan-out, JSONL persistence
internal/command/              # channel router: pty | approval | robot(disabled)
internal/guard/                # turn & token budget, loop signature, stop ladder
internal/approve/              # pending approvals, single-use tokens, expiry
internal/httpapi/              # REST + /ws + auth + pairing + audit
internal/transport/            # remotes: three doors, one schema
  transport.go                 #   Transport contract, registry, state machine
  disclosure/                  #   canonical disclosure strings + guides (versioned, embedded)
  localweb/                    #   embedded cockpit-lite over 127.0.0.1
  wsapp/                       #   paired-app WS (token, pairing, replay)
  telegram/                    #   OPTIONAL: outbound long-poll, allowlist, summary renderer
internal/pty/                  # spawn, mirror, replay, ownership record
internal/hookinstall/          # guarded edit of ~/.claude/settings.json (+ backup)
web/                           # cockpit-lite skin (embedded)
docs/  scripts/  bench/  fixtures/  spikes/
```

**Ownership is a first-class field.** `Session.Ownership ∈ {owned, observed}` and `Session.Capabilities` is derived from adapter + ownership, never guessed by the UI (`PRD F-106`, new).

---

## 5. The seam: event schema `ct127/v1`

Bridge → client (WS text frames, one JSON object per frame):

```json
{"v":1,"seq":4127,"ts":"2026-12-06T07:12:03.441Z","type":"session.state","sid":"claude:8f3c2a",
 "data":{"agent":"claude","state":"working","detail":"editing","cwd":"C:\\work\\shop","title":"fix login","since":"2026-12-06T07:04:10Z"}}
```

| `type` | Payload (abridged) |
| --- | --- |
| `hello` | `{bridge:"0.3.0", schema:1, agents:[…capabilities…], transports:[{id, state, capabilities, disclosure_version}], device:{name}, demo:false}` |
| `session.upsert` | full session record (new or changed identity) |
| `session.state` | `{state, detail, since}` |
| `session.output` | `{chunk, eof}` — bounded tail, redacted |
| `session.tool` | `{tool, phase:"start"|"end", ok, sig}` (`sig` = 8-byte loop signature, never arguments) |
| `approval.requested` | `{id, tool, command_text, cwd, expires_at}` |
| `approval.resolved` | `{id, decision, by}` |
| `guard.event` | `{kind:"budget_warn"|"budget_exhausted"|"loop_detected"|"stopped", detail}` |
| `usage` | `{tokens_in, tokens_out, cache_read, source:"measured"|"estimated"}` |
| `error` | `{code, message}` |

Client → bridge: `subscribe{since_seq}`, `command.send{sid, channel, text, client_msg_id}`, `approval.answer{id, decision, proof}`, `guard.set{sid, turns_max, tokens_max}`, `transport.enable{id, ack_version}`, `transport.disable{id}`, `ping`.

Rules:

- **`state` vocabulary** is the PRD's, not the renderer's: `starting | working | waiting_input | waiting_approval | done | stalled | stopped | unknown`.
- **`hello.transports` is the whole truth about remotes.** A transport absent from that list is never offered; its
  `state` (`off | on | needs_ack | blocked | error`) and `capabilities` come from the bridge, and `enable`
  requires the `disclosure_version` the UI just displayed (§8.1).
- `done` requires an adapter **completion signal** (Claude `Stop`, Codex `task_complete`, Gemini model reply with no tool calls, Antigravity `PLANNER_RESPONSE` with content and no tools, Grok `turn_completed`). No signal → `waiting_input` or `unknown`, never `done`.
- `stalled` is a **question**: `working` + no event for `adapter.StallAfter` (default 10 min) → `stalled`, and the UI words it as "quiet for 10 min", not "failed".
- Every frame carries `seq`; a reconnecting client sends `since_seq` and gets a replay from the ring buffer, or `resync` with a fresh snapshot.

---

## 6. Adapter contract and capability matrix

```go
type Observer interface {
    Agent() string                                   // "claude"
    Capabilities(o Ownership) Capability             // observe / instruct / approve / stop
    Roots() []string                                 // folders this adapter reads
    Discover(ctx context.Context) ([]Candidate, error)   // cheap: paths + mtime
    Open(c Candidate) (Reader, error)                // read-only handle
}

type Reader interface {
    Next(ctx context.Context) ([]Event, error)       // deltas since last call
    Snapshot() SessionSnapshot                       // current reduced state
}
```

| Agent | Observe | Instruct (owned PTY) | Instruct (radio) | Approve | Stop | Notes |
| --- | --- | --- | --- | --- | --- | --- |
| Claude Code | hook + `~/.claude/projects/**/*.jsonl` | ✅ | ⚠️ hook answers only (no prompt injection) | ✅ `PermissionRequest` | ✅ owned | richest signal; approval path proven |
| Codex | `~/.codex/sessions/**/*.jsonl` | ✅ | ❌ | ❌ | ✅ owned | clean turn events |
| Gemini CLI | `~/.gemini/tmp/*/chats/session-*.json{,l}` | ✅ | ❌ | ❌ | ✅ owned | two file shapes; tool logged on completion |
| Antigravity | `~/.gemini/antigravity*/brain/*/…/transcript.jsonl` (+ `.db` for cwd) | ❌ (M3 robot hand) | ❌ | ❌ | ❌ | read-only in every reference we read |
| Grok Build | `~/.grok/sessions/**/updates.jsonl` | ✅ | ❌ | ❌ | ✅ owned | format from docs only — **must be validated (E1→E2) before release** |

The UI reads this table from `hello.agents` and **disables** what is not available, with the reason shown (e.g. "Antigravity: 관찰만 가능 — 입력은 M3"). Honest limits are a feature (`PRD F-106`).

---

## 7. Guard: budgets, loops, and stopping

### 7.1 What is measured, and from where

| Signal | Claude | Codex | Gemini | Antigravity | Grok |
| --- | --- | --- | --- | --- | --- |
| Turn boundary | `Stop` / next `PreToolUse` | `turn_started` / `task_complete` | user→model message pair | `USER_INPUT` → planner reply | `turn_completed` |
| Tools in flight | `PreToolUse`/`PostToolUse` | `function_call`/`_output` | `toolCalls` on message | `tool_calls` per step | `tool_call(_update)` |
| Tokens | transcript `usage` (input + cache_read + cache_create + output) | ❌ | ❌ | ❌ | ❌ |
| Output text | transcript | rollout | session file | transcript | updates |

Token accounting exists only for Claude. For the others the budget is **turns + wall clock + output bytes**, labelled `source:"estimated"` in `usage`. We never present an estimate as a measurement.

### 7.2 Budgets

- `turns_max` default **40** per session (PRD F-301), warn at 80 %.
- `tokens_max` default **200k** where measured; `estimated` budgets use `turns` + `minutes` instead and say so.
- Budgets are **opt-out per session**, default on, and turning them off is recorded as a control action (audit).

### 7.3 Loop detection

- Signature: `sha256(tool_name ‖ 0x00 ‖ normalized_args_digest)[0:8]`. **Arguments are hashed, never stored** — the guard cannot leak a prompt or a path.
- Window: last 6 signatures. Same signature **6 times consecutively** (or same signature 6 of last 6 with no successful tool result between) → `loop_detected` → stop ladder.
- Secondary signal: identical output-tail hash across 5 completed turns → `loop_suspected` (warn only). Thresholds are config, defaults as above, and each has a fixture.

### 7.4 The stop ladder (and its honest limit)

```
1. owned PTY  → write interrupt (ESC / Ctrl-C per adapter profile)
2. wait 5 s   → still active? capture transcript tail to events log
3. owned      → terminate the child process (record exit code)
   observed   → CANNOT stop: emit guard.event{cannot_stop} + push, name the reason
```

`cannot_stop` is a first-class event, not a silent failure. This is the direct consequence of `REFERENCE_ANALYSIS §5.2`: a session we did not launch has no interrupt channel. The product therefore recommends the bridge as the launcher ("the tower owns the runway"), and says so in the UI on any observed session.

### 7.5 Invariants (P4)

| # | Invariant | Test that tries to break it |
| --- | --- | --- |
| I1 | Default config listens on loopback only. | enumerate sockets after `up`; assert set == {127.0.0.1:8787, [::1]:8787} |
| I2 | No command is written to a PTY whose `(sid, pid, start_time, cwd)` does not match the record. | kill/restart the child between record and send; expect `target_not_verified` |
| I3 | An approval token is accepted at most once. | replay the same `approval.answer` 3×; second → `approval_consumed` |
| I4 | An approval expires to **deny**, never allow. | freeze the clock past `expires_at`, then answer allow → `expired` |
| I5 | Budget counters are monotonic; the guard stops a session at most once per budget. | feed duplicate turn events + out-of-order seq; assert single stop |
| I6 | Observation never opens a watched file for writing. | run M0 against a read-only mount / `chmod -w` tree; assert success |
| I7 | A transport in `off`, `needs_ack`, `blocked` or `error` sends nothing and accepts nothing. | enable Telegram by editing `config.toml` only (no acknowledgement); assert zero `getUpdates` calls and `state == needs_ack` |
| I8 | The Telegram transport opens no listening socket and talks to `api.telegram.org` only. | enumerate sockets before/after; mock server records only `getUpdates`/`sendMessage`/`deleteWebhook`; resolve every outbound host against a fixture and assert the set is exactly `{api.telegram.org}` |
| I9 | An empty, malformed or missing `allowed_user_ids` means no polling at all (fail-closed). | start with `allowed_user_ids = []` and with `["abc"]`; assert `blocked` and zero requests in both cases |
| I10 | No byte of a registered secret reaches a non-loopback transport, its logs, or its command echoes. | a property test (P3) injects generated secrets into session output, sends the frame through every transport, and asserts none of the secret bytes appear in the outbound bodies or the audit log |

---

## 8. Security design (and the transport layer it has to protect)

| Concern | Decision | Basis |
| --- | --- | --- |
| Bind | `127.0.0.1:8787` default; `--bind` refuses non-loopback unless `--i-know` is passed, then logs every interface | PRD F-601/602, reference default |
| Pairing | per-device token, 256-bit, stored hashed (`scrypt`) on the bridge, in Keychain/Keystore on the phone; revoke from either side | F-506 |
| Privilege | one predicate, unit-tested: token + (loopback OR PIN unlock); tokenless = watch only, redacted | `REFERENCE_ANALYSIS §6` |
| Remote | **only** through the user's own tunnel (Tailscale/WireGuard/Cloudflare Tunnel); the bridge never opens a port | G5 |
| TLS on the wire | HTTPS/WSS required for any non-loopback host; refuse plain HTTP off-host | reference's stated accepted risk, refused here |
| Approval | exact command text, single-use, 10 min expiry, deny-by-default, biometric on device, destructive patterns always ask | F-401…F-404 |
| Redaction | output tail passes a redaction list (tokens, `*_KEY=`, cookies, private-key blocks) before it leaves the process; hashes only for args | N-105, T-6 |
| Prompt injection | agent output is **data**: rendered as text, never parsed for instructions; only a paired device can submit commands | T-5 |
| Audit | `events/audit.jsonl`: control actions only (what/when/from where), never payloads | reference model |
| Hook install | both-ends identity rule, refuse-over-repair, one-time backup, `doctor` shows a diff before writing | R4 |

### 8.1 Transports: three doors, one seam

```
                    ┌────────────── bus (ct127/v1) ──────────────┐
   frames  ───────▶ │  fan-out → redaction gate → subscriber      │
                    └───────┬──────────────┬──────────────┬──────┘
                            │              │              │
                      local_web          lan_app          telegram
                     (embedded)      (paired app)    (optional)
                            │              │              │
                            ▼              ▼              ▼
                     127.0.0.1 web    LAN / tailnet   api.telegram.org
                            │              │              │
                     commands ─────▶ command router ◀──── commands
                     approve  ─────▶ approval gate          (never approve)
```

| Transport | Runs as | Bytes leave the host? | Auth | May do |
| --- | --- | --- | --- | --- |
| `local_web` (pkg `transport/localweb`) | in-process, `go:embed` assets | **no** | token + loopback | watch · instruct · approve |
| `lan_app` (pkg `transport/wsapp`) | in-process | only inside the LAN / tailnet | per-device token (scrypt hash on the bridge) | watch · instruct · approve (biometric on device) |
| `telegram` (pkg `transport/telegram`) | in-process goroutine | **yes**, to `api.telegram.org` | bot token + numeric allowlist | watch · instruct · notify — **no approve** |

```go
type Transport interface {
    ID() string                                  // "local_web" | "lan_app" | "telegram"
    State() TransportState                       // off | on | needs_ack | blocked | error
    Disclosure() Disclosure                      // canonical text + disclosure_version
    Guide() []GuideStep                          // numbered, versioned
    Enable(ack Acknowledgement) error            // ack must match the current version
    Disable(ctx context.Context) error
    Capabilities() Capability                    // intersected with the transport's ceiling
}
```

Rules:

1. **Enable is the only door.** A transport counts as enabled only when the config flag *and* an acknowledgement
   for the current `disclosure_version` both exist. `ct127 setup <transport>` writes both; hand-editing
   `config.toml` leaves `needs_ack` and the transport stays silent (I7). This is deliberate: the acknowledgement
   is a promise, and a text file can't make one.
2. **Capabilities are ceilings, not defaults.** The interface above lets a transport ask for a capability, but the
   registry intersects it with a hard ceiling (`telegram = {watch, instruct}`), so a config typo cannot grant
   approvals over a chat (F-708).
3. **Redaction lives in the bus fan-out, before the subscriber.** A transport therefore cannot forget it (I10),
   and a future transport inherits it.
4. **Transports render, they do not decide.** What a message says (which session, which state word) comes from the
   ViewModel; the transport only formats it for its medium.

### Telegram transport, concretely

- **Loop:** `getUpdates{offset: last+1, timeout: 25, allowed_updates: ["message","callback_query"]}`, one
  goroutine per bridge, exponential backoff 1 s → 60 s. `409 Conflict` (another poller with the same token) stops
  the transport with a named error instead of fighting for updates; `429` honours `retry_after`. `deleteWebhook`
  runs once at enable, to clear a stale webhook left by an earlier tool — the bridge itself never sets one.
- **Commands the bot understands:** `/start` (prints the guide's next step), `/whoami` (returns the numeric user
  id — the only way the operator can learn it), `/status` (sessions as one line each), `/s <sid> <text>` (instruct
  an owned session), `/off` (stop all notifications). `/approve` is answered with
  `approval_not_available_on_transport` (F-708).
- **Output discipline:** one message per event, ≤ 4096 characters, HTML-escaped, status lines edited in place
  rather than appended, and only the redacted one-line tail (F-707). No file contents, no diffs, no prompts.
- **Token handling:** `~/.controltower127/secrets/telegram.token`, owner-only file, read once at start, never
  logged, redacted if it ever appears in agent output. `doctor` reports the file's permission and the bot's
  `getMe` identity so the operator can see which bot the token belongs to.
- **The platform constraint that shapes the UX:** a bot cannot start a conversation — the operator must message it
  first — so the guide's step ③ cannot be skipped, and a freshly created bot is silent until it happens. The UI
  says exactly that instead of showing a spinner.

Prior art: `Alireza29675/teamctl` ships a Telegram bot for the phone (`REFERENCE_ANALYSIS` prior-art table), which
is evidence the shape is common, not evidence that its security model fits; ours differs by allowlist-first,
outbound-only and no approvals.

---

## 9. Skins: separated by construction

### 9.1 Three layers

```
ct127/v1 events ──▶ ViewModel (derived) ──▶ Skin (visual)
   bridge owned        app owned            app owned / pack data
```

- **ViewModel** is where "what to show" is decided (list ordering, grouping, labels, urgency).
- A **Skin** only decides "how it looks": tokens, layout presets, assets, and one of the built-in renderers.
- The bridge never knows a skin exists. If a skin needs a field the schema lacks, that is a schema change with a version bump — not a bridge hack.

### 9.2 Skin pack v0 (data only, no code)

```json
{ "schema": 1, "id": "atc", "name": "관제탑", "name_en": "Cockpit",
  "renderer": "builtin:cockpit", "min_app": "0.2.0",
  "tokens": { "bg":"#0B1020", "surface":"#141B2E", "accent":"#37E0B0",
              "text":"#E8EEF7", "muted":"#7C8BA6", "danger":"#FF6B6B",
              "radius": 14, "font": "mono" },
  "layout": { "sessionList":"rows", "card":"compact", "output":"mono-tail",
              "approval":"banner" },
  "assets": { "avatars":"avatars.json", "sounds":"sounds.json" } }
```

- v0 packs are **data only** — no scripts, no remote URLs loaded at runtime. A pack cannot execute code, so a shared skin is not a malware vector.
- Code-level skins (custom painters) are `builtin:` ids that ship inside the app; third-party code skins are explicitly out of scope until a review process exists.

### 9.3 The four starter skins (ship 2, design 4)

| id | Feel | Why it exists |
| --- | --- | --- |
| `cockpit` | dark, big state word, one-line output, approval banner | default; fastest to read from the sofa |
| `cards` | light, card list, friendlier type | the "family can glance at it" mode |
| `pixel` | pixel-art office homage (characters as desks) | honouring the reference's charm, as an **optional** skin |
| `terminal` | monospace, no chrome | peak density for the tinkerer |

**Acceptance for the skin system:** adding the `pixel` skin touches **no file under `internal/` or `cmd/`** — `git diff --name-only` must show only `app/lib/skins/**`. That single test is the proof that separation is real.

### 9.4 Flutter app shape

`app/` (separate private repo, or `apps/mobile` once the bridge stabilises):

```
lib/core/      ct127 client (WS + REST), generated schema models, reconnect/backoff
lib/state/     session store, approval store, view-model selectors
lib/skins/     cockpit/ cards/ pixel/ terminal/ + skin_pack.dart + registry
lib/ui/        pair (QR), sessions, detail (tail + command + guard), approvals, settings
lib/demo/      DemoBridge: same schema, scripted fixtures — required for store review (F-505)
```

- State: `flutter_riverpod` or plain `ChangeNotifier` — pick one, keep the dependency count low; the schema models are generated (`json_serializable`) so a schema change is a codegen diff, not hand edits.
- Biometrics: `local_auth`, required for app open and every approval (F-504).
- Storage of device token: `flutter_secure_storage`.
- **Push (M2, open):** v0.2 ships foreground notifications over the WS. Background delivery options are compared in §13 Q6; none is chosen yet, because each has a privacy trade-off and no option should be presented as settled.

---

## 10. Milestones and gates

| Milestone | Scope | Gate script | Acceptance (machine-checked) |
| --- | --- | --- | --- |
| **M0 Observe** | Claude + Codex adapters, session registry, bus, `/api/sessions`, `/ws`, embedded cockpit-lite, config, plus the `Transport` registry and disclosure catalog with all three disclosures (`local_web` on, F-701/F-702) | `verify_m0.sh` | 2 fixture sessions discovered with correct `state`/`detail`; tail survives bridge restart; `netstat` == loopback only; fixture tree checksum unchanged; schema frames validate against `schema/ct127-v1.json`; the three disclosure strings are served and rendered verbatim; enabling without an acknowledgement returns `disclosure_required` |
| **M1 Telegram remote (first)** | `internal/transport/telegram` plus what the remote needs to be real: `Transport` registry + disclosure catalog (F-701…F-703), owned PTY launch and command channel (F-202/F-204/F-205), guard detection + notification (F-301/F-302/F-305) with interrupt-only stop, `/whoami` guide flow; no approvals (F-708) | `verify_m1.sh` | empty/malformed allowlist blocks before any request (I9); socket set unchanged and only `api.telegram.org` contacted (I8); a fake secret in session output never appears in an outbound body (I10); `/whoami`→allowlist→test message reaches `connected` against a fake Bot API; one instruction from the bot lands in an owned PTY session; 6-repeat and 3-turn fixtures stopped and announced; `disable` ends polling within `timeout+2 s` |
| **M1.5 Radio & stop ladder** | Hook-based radio (F-201), escalation interrupt → 5 s → pause/kill with the transcript tail captured first (F-303), guard opt-out (F-304), audit | `verify_m1_5.sh` | radio answer unblocks a stubbed agent with the window hidden; escalation reaches pause then kill, each step logged with its outcome; opt-out recorded as a control action |
| **M2 Phone** | Flutter app: pair, list, detail, approvals, guard; demo mode | `verify_m2.sh` + Flutter integration tests | demo flows green on device; approval replay rejected; biometric gate mocked in tests; reconnect replays from `since_seq` |
| **M3 Robot hand** | Windows UIA helper, target verification, abort-not-guess | `verify_m3.sh` | types into the right field with the window 50 % covered; refuses (`target_not_verified`) when hidden; 125 %/150 % DPI tested |
| **M4 Rooms** | two agents, shared turn budget, handoff | `verify_m4.sh` | room task completes; room budget respected; handoff recorded |

Each gate also prints an **evidence block** (command, duration, OS, versions) that gets pasted into the milestone report — a green line alone is not a report.

---

## 11. Test strategy

### 11.1 Fixtures from reality, not fiction

`fixtures/` holds **anonymised, byte-faithful** samples of each format (Claude transcript, Codex rollout, Gemini `.json` + `.jsonl`, Antigravity transcript + a tiny `.db`, Grok updates). Anonymisation replaces prompts, paths, and tool arguments with sentinels; the *shape* stays. Adding a fixture requires a note on where it came from and its CLI version.

### 11.2 Property tests (P3)

| Unit | Property |
| --- | --- |
| JSONL tail | For any split of a valid log into arbitrary chunk boundaries, the sequence of reduced events equals the sequence from whole-line parsing. |
| Tail + rotation | Truncation or inode change resets to a fresh session; no event from the old file appears after the reset. |
| Tail + garbage | Injecting NUL bytes, invalid UTF-8, 40 MB lines, and non-JSON lines never panics and never loses a later valid record. |
| State machine | Monotonicity: no transition from `stopped` without a new `starting`; `done` only with a completion signal. |
| Guard | For any event stream with ≤ threshold repeats, no stop; with > threshold consecutive repeats, exactly one stop. |
| Approval | For any interleaving of answers, at most one decision per request; expiry always yields deny. |
| Redaction | For any string containing a registered secret pattern, its redacted form contains none of the secret's bytes. |

### 11.3 End-to-end

A **stub agent** binary (`testdata/stubagent`) speaks a scripted transcript: prints ANSI UI, writes a plausible log, emits hook JSON, and can be told to loop, stall, or exit. Every M0–M1 gate runs against it, so gates are deterministic on CI (windows-latest + ubuntu-latest).

---

## 12. Code budget (P2)

| Area | Budget (non-test LOC) | Notes |
| --- | --- | --- |
| `internal/adapter/*` (5 agents) | ≤ 1,500 | ~300 each; shared reducer helpers in `adapter/` |
| `internal/bus` + `httpapi` + auth | ≤ 1,800 | stdlib http, one WS lib |
| `internal/guard` + `approve` | ≤ 1,200 | invariants live here |
| `internal/pty` + `command` + `hookinstall` | ≤ 1,300 | |
| `internal/transport/*` | ≤ 900 | localweb 250 · wsapp 250 · telegram 400 · disclosure + registry 150 |
| `cmd/` + config + doctor | ≤ 700 | |
| `web/` (cockpit-lite) | ≤ 1,200 | HTML/CSS/JS, no framework |
| **Total** | **≤ 8,600** | vs. 110,084 lines inherited by forking the reference |

Rules: a PR that adds a module must delete or shrink another; generated files are excluded; `scripts/loc_budget.sh` is the referee.

The **+900** over v0.2 is the only budget increase and it is meant to *replace* a separate push relay (Q6): a
self-hosted ntfy/Gotify relay plus its deployment docs and failure modes would cost more, and this transport is
optional and deletable the day the app's own push route lands. The dependency cap (≤ 7) is unchanged — the
Telegram transport is stdlib `net/http` + `encoding/json`, nothing new.

---

## 13. Open questions (updated from PRD §11)

| # | Question | Status after this analysis | Cheapest settling action |
| --- | --- | --- | --- |
| Q1 | Does Antigravity expose any hook/IPC for injecting a message? | **Partially answered, E1:** observation is proven (transcript + SQLite); no input path exists in the reference. | Try its CLI/IPC surface on a test conversation; record E1/E2. |
| Q2 | Can sessions be tailed without stealing terminal output? | **Answered, E1:** the reference tails the log file, never the terminal, and its tail semantics are sound (`REFERENCE_ANALYSIS §3.6`). | M0 gate re-proves it on Windows. |
| Q3 | Is there a reliable "turn" signal across agents? | **Answered per agent, E1** (§7.1); Gemini and Antigravity need the "no tool call ends the turn" rule. | Fixture-based E2 in M0. |
| Q4 | Windows UIA vs macOS AX for field verification | Open | M3 harness; test 125 %/150 % DPI |
| Q5 | Push without a cloud | **Still open** | §13 Q6 below |
| Q6 | Which background-push route? (a) WS-only foreground; (b) self-hosted relay (ntfy/Gotify); (c) direct APNs with our own key; (d) Telegram bot as a stopgap | **Settled in v0.3.1 for the first release:** the operator chose (d) — the bot is **M1** and the phone app moves behind it. It still moves metadata to Telegram and needs the operator to message the bot first, so it remains the first *transport*, not the permanent answer for the app's own push. | Ship (d) as M1, then revisit (a)–(c) with the app in M2 |
| Q7 | Do we ship the "pixel" skin in v1? | Open (product taste) | Design it, ship after `cockpit`; it must land only in `app/lib/skins/**` |
| Q8 | Do we support attaching to a terminal the user already opened? | **Open and expensive** — the reference does not, and OS-level attach is platform-specific | Defer past M4; the product route is "launch through the tower" |
| Q9 | Should approvals ever be answerable over Telegram? | It would break F-402 (biometric on the paired device) and put a decision on a chat the operator may open in a café. | v0.3: no (F-708). Revisit only with a second factor the operator physically holds (e.g. a one-time code shown on the host). |

---

## 14. Roadmap

| Phase | Duration (est.) | Output | Gate |
| --- | --- | --- | --- |
| **P0 Spike** | 0.5–1 day | `cmd/ct127 up` + one adapter (Claude) + a JSON dump; first E2 evidence | manual, written into `docs/EVIDENCE.md` |
| **P1 M0** | 3–4 days | observe Claude + Codex, bus, cockpit-lite, `/api/sessions`, config | `verify_m0.sh` |
| **P2 M1** | 5–7 days | **Telegram remote first:** transport registry + disclosure, owned PTY + command channel, guard detect/notify, interrupt-only stop, telegram adapter | `verify_m1.sh` |
| **P2.5 M1.5** | 2–3 days | radio hook, stop-ladder escalation, guard opt-out | `verify_m1_5.sh` |
| **P3 M2** | 1–2 weeks | Flutter app + demo mode + approvals | `verify_m2.sh` + device tests |
| **P4 M3** | 1 week, risk-gated | robot hand (Windows first) | `verify_m3.sh` |
| **P5 M4** | open | rooms | `verify_m4.sh` |

Antigravity and Grok adapters slot into M0's structure right after Claude + Codex; Antigravity first if the user wants his daily driver sooner (`REFERENCE_ANALYSIS §3.4` gives the formats).

### First PRs, in order (M1 = Telegram remote)

1. **`feat(m0): bridge skeleton + claude adapter + schema`** — `cmd/ct127`, `internal/session`, `internal/bus`, `internal/adapter/claude` (transcript tail only), `schema/ct127-v1.json`, `/api/sessions`, `/ws` hello+state, `verify_m0.sh` with the stub agent (1 session). Deletes nothing, adds ~1,900 lines; budget table updated in the same PR.
2. **`feat(m0): codex adapter + restart replay + cockpit-lite + transport registry`** — second adapter, ring-buffer replay on `since_seq`, embedded web skin, the `Transport` registry and disclosure catalog with all three strings and their acknowledgement gate (F-701/F-702), `bench/` table.
3. **`feat(m1): owned PTY + command channel`** — `internal/pty`, `internal/command`, `ct127 up --launch claude`, `target_not_verified` path, audit log. This is the Telegram remote's hands; it is a prerequisite, not a detour.
4. **`feat(m1): telegram transport`** — `internal/transport/telegram` (long-poll, allowlist fail-closed, summary renderer, `/whoami` guide flow, guard notifications), `verify_m1.sh`.

If the operator wants the bot in hand sooner, PRs 3 and 4 may land as one ~2,300-line PR; the risk does not grow,
because the transport stays `enabled=false` until the allowlist step of its guide is completed in the running bridge.

Each PR description must include: the budget table, bench numbers if the hot path changed, the evidence grade of new claims, and which invariant tests were added.

---

## 15. Korean summary (요약)

- **기술 스택:** PC 브릿지는 **Go 단일 실행파일**을 추천합니다. 이유는 ① Node의 `node-pty` 네이티브 모듈 설치 문제(레퍼런스 코드 주석에 실제 실패 사례 2건)를 없애고, ② **같은 실행파일이 서버이자 Claude 훅 명령**이 되어 코드를 크게 줄이며, ③ 메모리 25~40MB·시작 20ms로 "속도" 원칙을 지키고, ④ Windows/macOS/Linux를 한 번에 빌드할 수 있기 때문입니다. 직접 의존성은 7개 이하로 제한합니다.
- **구조:** 에이전트(일기장) → 어댑터(읽기 전용) → 세션 저장소/이벤트 버스 → **중립 이벤트 스키마 `ct127/v1`** → (폰 Flutter 앱 · PC 웹 스킨). 스킨은 데이터(토큰·레이아웃·에셋)만으로 갈아끼우고, 코드 스킨은 앱 안에만 둡니다. **"피부와 계기판 분리"의 증명은 `git diff --name-only`가 `app/lib/skins/**`만 건드리는지로 확인**합니다.
- **정직한 한계:** 브릿지가 직접 띄운 세션만 지시·정지할 수 있습니다. 관찰만 하는 세션은 `cannot_stop`으로 표시하고 푸시로 알립니다. Antigravity는 관찰만(M3에서 로봇 손), Grok은 형식이 문서 기반이라 실측 전까지 "미검증"으로 표기합니다.
- **가드:** 턴 예산 40, 토큰 예산 20만(측정 가능한 Claude만), 6회 반복 시그니처 감지 → 정지 사다리(중단 신호 → 5초 → 프로세스 종료, 관찰 세션은 알림만). 인자 대신 해시만 저장해 프롬프트 유출을 막습니다.
- **게이트:** M0~M4마다 `scripts/verify_<m>.sh`가 Windows·Linux에서 0으로 끝나야 완료이고, 요약 한 줄과 증거 블록을 남깁니다. 증거 등급 E0~E3을 그대로 씁니다.
- **리모컨 연결(transport, v0.3):** 세 갈래 문은 모두 같은 버스(`ct127/v1`)의 **클라이언트**입니다 — ① `local_web`(기본, `127.0.0.1`, 프로세스 밖으로 나가지 않음) ② `lan_app`(LAN/Tailscale + 기기 토큰) ③ `telegram`(선택, `api.telegram.org`로 **아웃바운드 롱폴링만**). 켜는 유일한 문은 **고지 확인**(`Enable(ack)`)이고, 설정 파일만 고쳐서는 `needs_ack`으로 멈춥니다. 텔레그램은 **허용목록 없으면 폴링 0회**, **승인 불가**(F-402 생체인증 유지), 예산 +900줄은 별도 푸시 릴레이(Q6)를 대신하는 것으로 봅니다.
- **순서(2026-12-07 확정):** M0 스파이크 → **M1 텔레그램 봇 리모컨(1차)** → M1.5 무전기·정지 사다리 → M2 폰 앱(승인·푸시) → M3 로봇 손 → M4 방. 텔레그램이 쓸 수 있도록 **브릿지가 직접 띄우는 PTY 명령 통로와 가드 알림**을 M1에 묶었고, 승인은 텔레그램에 열지 않고 M2 앱에 남깁니다(F-708).
- **지금 결정이 필요한 것:** ① 첫 화면 스킨(관제탑/카드/픽셀/터미널), ② M0에 먼저 붙일 에이전트 순서(Claude→Antigravity→Codex→Gemini→Grok 추천), ③ Go vs Node 최종 확인, ④ 텔레그램을 승인까지 확장할지(Q9, 추천: 아니오).
