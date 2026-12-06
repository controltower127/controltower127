# Reference Analysis — how existing "watch and steer local AI agents" tools are built

| | |
| --- | --- |
| **Purpose** | Decide what `ControlTower127` builds from scratch, what it adapts as *knowledge* (file formats, protocols), and what it must not inherit (code, coupling, blind spots). |
| **Date** | 2026-12-06 |
| **Primary reference** | `osencan/PixelAgents` v2.3.1 (fork of `pixel-agents-hq/pixel-agents` v1.6.0), cloned locally at `audit/PixelAgents`; upstream clone at `audit/upstream` |
| **Secondary references** | Upstream `pixel-agents-hq/pixel-agents` v1.6.0; ClawPort / OpenClaw; TeamCTL; ReevesAgents; team-agent (URLs in §10) |
| **Method** | Full read of the source files named below, `grep` over the whole `server/src` tree, plus `package.json`/docs. No execution: this workspace has no Node.js, and the reference has no built artifacts to run. |
| **Evidence grade** | **E1** for everything in §2–§9 (read from source, not executed). §10 items are **E1** where the README was fetched, and are marked otherwise. |

> Paths in this document are relative to the reference repository root (`audit/PixelAgents`) unless stated.

---

## 1. What the reference actually is

| Fact | Value | Source |
| --- | --- | --- |
| Image | TypeScript monorepo, 4 workspaces | `package.json`, directory layout |
| Size | **110,084 lines** of `.ts`/`.tsx`; **149** `*.test.ts` files | `wc -l` over the tree |
| Split | `server/src` 21,099 · `webview-ui/src` 40,306 · `core/src` 3,362 · `adapters` 2,107 | `wc -l` |
| Runtime deps (server) | `fastify`, `@fastify/websocket`, `@fastify/static`, `@fastify/cors` | `package.json` |
| Native dep | `@lydell/node-pty` as an **optionalDependency** | `package.json`, `server/src/terminal/ptyModule.ts` |
| License | MIT (upstream copyright retained) | `LICENSE` |
| What the fork added over v1.6.0 | `sessionObservers/`, `controlPolicy.ts`, `permissionBroker.ts`, `viewerRedaction.ts`, `hooks/serverRegistry.ts` | diff of `server/src` against `audit/upstream` |
| What both share | `terminal/` (PTY), `wsAuth.ts`, hook provider for Claude only | same diff |

The fork's shape is already telling: **one first-class agent (Claude Code) with a rich control path, and four read-only observers bolted on top.** That asymmetry is the central fact of this analysis (§5).

---

## 2. Process map and data flow

```
 ┌────────────────────────── user's PC ──────────────────────────┐
 │                                                               │
 │  Claude Code ──hook(HTTP POST)──┐                             │
 │      │ writes                   │                             │
 │      ▼                          ▼                             │
 │  ~/.claude/projects/**.jsonl   ┌──────────────────────────┐   │
 │                                │  Node server (Fastify)   │   │
 │  Codex  → ~/.codex/sessions/** │  ├ HookEventHandler      │   │
 │  Gemini → ~/.gemini/tmp/**     │  ├ SessionObservers (4)  │   │
 │  Anti.  → ~/.gemini/antigrav** │  ├ AgentStateStore       │   │
 │  Grok   → ~/.grok/sessions/**  │  ├ PermissionBroker      │   │
 │      ▲                         │  └ Terminal (PTY host)   │   │
 │      │ PTY stdin/stdout        └───────┬──────────────────┘   │
 │      └────────── launched sessions ────┘  │ HTTP + WS        │
 └───────────────────────────────────────────┼──────────────────┘
                                             ▼
                              browser SPA (React + canvas office)
                              127.0.0.1:<port>/?token=<secret>
```

Two independent observation paths feed one state store:

1. **Hooks** (Claude only): the CLI itself tells the server what happened, in real time.
2. **Log tailing** (everything): a 1 s poller reads each CLI's own session log and reduces it to a coarse state (`observer.ts` → `ObservedSession`).

Everything the browser renders comes out of `AgentStateStore` over one WebSocket (`/ws`), which is the closest thing in the reference to a **skin seam** (§8).

---

## 3. Where each agent keeps its state, and how it is read

All four observers implement the same two-method interface (`server/src/sessionObservers/observer.ts:57-72`):

```ts
listFiles(): Promise<string[]>          // every session file worth following
createReader(file): SessionReader       // SessionReader.read(file) consumes the delta
```

The contract is explicitly **read-only and metadata-only** (`observer.ts:1-8`): ids, cwd, phase, and *the kind of tool*, never prompts, arguments, or results.

### 3.1 Claude Code — hooks first, transcript second

| Item | Value | Source |
| --- | --- | --- |
| Transcript location | `~/.claude/projects/<normalized workspace path>/*.jsonl` | `providers/hook/claude/claude.ts:88-121` |
| Path normalization | workspace path with separators replaced; case-insensitive fallback for Windows drive letters | same |
| Global scan | `~/.claude/projects` (the "Watch All Sessions" root) | `claude.ts:138-140` |
| Launch command | `claude --session-id <uuid>` (+ `--resume`, + `--dangerously-skip-permissions` when enabled) | `claude.ts:125-134` |
| Hook events installed | 12: `SessionStart`, `SessionEnd`, `Stop`, `PermissionRequest`, `Notification`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `TeammateIdle`, `TaskCompleted` | `providers/hook/claude/constants.ts:35-48` |
| Hook delivery | `node ~/.pixel-agents/hooks/claude-hook.js` reads stdin JSON, POSTs to every live server with `Authorization: Bearer <token>` | `hooks/claude-hook.ts`, `hooks/serverRegistry.ts` |
| Config mutation | guarded read-modify-write of `~/.claude/settings.json`, with a one-time backup `settings.json.pixel-agents.backup` | `claudeSettingsFile.ts:1-20`, `constants.ts:54` |

Three engineering details worth copying as *principles*:

- **Hook identity is anchored at both ends.** `isOurHookCommand` (`claudeHookEntries.ts:85-89`) matches only commands whose *first token* ends in `/.pixel-agents/hooks/claude-hook.js`, after lowercase folding. The comment records the real bugs that taught them: an uninstall that deleted a stranger's `.backup` file, a comment line, and an `--note=` argument. Any product that edits another tool's config needs this class of rule, or it will eventually delete user data.
- **Refuse rather than repair.** If `hooks.PreToolUse` is not an array, install fails with a message instead of replacing it (`claudeHookInstaller.ts:20-33`).
- **A permission hook may block.** `PermissionRequest` gets a longer hook timeout than the others (`claudeHookEntries.ts:110-120`), because the server may hold it (§5.3).

### 3.2 Codex — one append-only rollout per session

| Item | Value |
| --- | --- |
| Location | `${CODEX_HOME:-~/.codex}/sessions/**/*.jsonl` (recursive) — `sessionObservers/codex.ts:92-113` |
| Records used | `session_meta` (id, cwd, `parent_thread_id`), `turn_context` (cwd), `event_msg` (`task_started`/`turn_started` → active, `task_complete`/`turn_*_aborted` → idle), `response_item` (`function_call`/`custom_tool_call` and their outputs) |
| State derivation | active tool set keyed by `call_id`; parallel calls finish in any order; category = last in-flight tool (`codex.ts:26-84`) |
| Privacy | only event types and tool **names** are read; arguments and results are dropped before use (`codex.ts:23`) |

### 3.3 Gemini CLI — two file shapes, one reduced model

| Item | Value |
| --- | --- |
| Location | `~/.gemini/tmp/<project>/chats/session-*.json` **or** `session-*.jsonl` — `sessionObservers/gemini.ts:191-216` |
| `.json` files | rewritten whole on every update → re-read only when `size:mtime` changes, 20 MB cap (`gemini.ts:143-166, 30`) |
| `.jsonl` files | header line, whole messages, and `{"$set": …}` patches (`gemini.ts:106-130`) |
| cwd discovery | `<project>/.project_root`, else lookup in `~/.gemini/projects.json` by slug or `sha256(path)` (`gemini.ts:170-190`) |
| Known bias | Gemini logs a tool call only **after** it finishes, so a running tool shows as the previous step; a turn silent for 10 min is shown as idle (`staleActiveMs`, `gemini.ts:244-249`) |
| Session identity | the *file*, not the logged `sessionId` — a resumed session keeps writing the same file, and some writers reuse one id (`gemini.ts:219-227`) |

### 3.4 Antigravity — transcript JSONL + SQLite sidecar, strictly read-only

| Item | Value |
| --- | --- |
| Products | `~/.gemini/antigravity-ide/`, `~/.gemini/antigravity/`, `~/.gemini/antigravity-cli/` (`antigravity.ts:34`) |
| Transcript | `<product>/brain/<conversation>/.system_generated/logs/transcript.jsonl`, one step per line |
| Steps used | `USER_INPUT` → active; `PLANNER_RESPONSE` with `tool_calls` → category of the last non-planning tool; `PLANNER_RESPONSE` with content and no tools → turn ends (`antigravity.ts:66-101`) |
| cwd | `conversations/<id>.db`, SQLite, `trajectory_metadata_blob` holding a protobuf with a `file://` URI — needs `node:sqlite`, i.e. **Node ≥ 22.5** (`antigravity.ts:115-165`) |
| Without SQLite | conversation is skipped and one warning is printed (`sqliteMissingWarning`) |
| Capability in the reference | **observe only** — no input path anywhere in the codebase |
| Note (v0.3.2) | Antigravity's official terminal build is `agy` (a TUI, installed from `antigravity.google/cli`). It stores `brain/<conversation>/.system_generated/logs/transcript.jsonl` and a root `history.jsonl` of `{display, timestamp, workspace, conversationId}`. Our `agy` adapter reads the transcript and takes `cwd` from `history.jsonl`, so **no SQLite dependency** is needed (E1: public CLI docs and third-party adapter documentation, checked 2026-12-07). |

### 3.5 Grok Build — ACP session updates

| Item | Value |
| --- | --- |
| Location | `~/.grok/sessions/<url-encoded cwd>/<session id>/updates.jsonl`, subagents up to 4 levels below (`sessionObservers/grok.ts:177-183`) |
| Format | append-only ACP `session/update` notifications; `tool_call` / `tool_call_update` with `kind` and `status`, `agent_message_chunk`, `turn_completed` (`grok.ts:68-110`) |
| cwd | `summary.json`, else the project folder's `.cwd`, else the decoded folder name (`grok.ts:118-136`) |
| Caveat, stated by the author | written from xAI's documentation and the ACP schema, **not from real logs** (`grok.ts:1-20`) — so this adapter is E0 in practice and must be validated against a real installation before we promise it |

### 3.6 The polling loop they all share

`sessionObservers/index.ts`:

- one `setInterval` per observer at **1 s** (`POLL_MS`), folder rescan every **5 s** (`RESCAN_MS`);
- a file is followed only if it was touched in the last **5 min**, and a session leaves the office after **30 min** of silence (`officeBridge.ts:10-12`);
- `jsonlTail.ts` reads fixed-size snapshots from a byte offset, keeps a partial line across reads, drops malformed lines, and restarts on inode change or truncation — the correct semantics for a log that is being appended to by another process.

---

## 4. State model — precise about what it knows, and does not know

The reference has **two** state vocabularies, and they are not the same thing:

| Layer | Values | Meaning |
| --- | --- | --- |
| `ObservedSession` (log-only agents) | `phase: active \| idle` × `category: thinking \| reading \| editing \| running \| tool` | A guess from the last log record. Displayed as e.g. "Gemini: editing". |
| `AgentState` (Claude, hook-driven) | `turnActive`, `isWaiting`, `permissionSent` + tool ids/statuses | Events, not guesses. |

Consequences we must design around:

1. **There is no `waiting_for_approval` for non-Claude agents.** Approval in the reference exists only where a hook can block (§5.3). The PRD's F-103 state set is therefore *ahead of* the reference, not borrowed from it.
2. **"Done" is not observable for the log-only agents** — only "idle", which is also what a paused session looks like.
3. The 10-minute `staleActiveMs` rule and the 5/30-minute windows are honest heuristics; the reference treats "quiet" as a *question*, not a verdict, in `webview-ui/src/office/stuckAgents.ts:1-11`.
4. `observedStatus` maps every category into the **pixel renderer's** existing tool taxonomy (`Read` → reading animation, everything else → typing) — a visible sign of skin coupling (§8).

---

## 5. Instruction delivery — the single most important finding

### 5.1 Hooks are one-way (with one exception)

The hook script posts events to the server and exits; Claude never receives text back. The one exception is `PermissionRequest`, whose **stdout is a decision** (§5.3). There is no "send a prompt into a running Claude session" hook.

### 5.2 Input goes into a PTY the bridge itself owns

- `terminal/standaloneAgentLauncher.ts` spawns `claude` in a PTY owned by the server, registering the agent with the runtime.
- The browser's keystrokes reach it over `/terminal/:agentId` (WebSocket, `terminal/terminalRoutes.ts`), which is the most sensitive surface in the codebase by its own documentation (`terminalRoutes.ts:1-14`).
- A session discovered from hooks/logs is marked **`isExternal: true`** and gets **no terminal** (`clientMessageHandler.ts:1036-1038` sends `externalAgents`; `terminalRoutes` is keyed by launched agent id).
- Detaching the browser does **not** kill the PTY; a headless xterm mirror replays the screen on reconnect (`ptySessionManager.ts:1-16`).

**So: the reference can instruct only the agents it launched.** Everything it discovered on its own is view-only. Any product that promises "instruct the session I already have open in Windows Terminal" must add something the reference does not have.

### 5.3 Permission approval — the design worth stealing

`permissionBroker.ts` + `hooks/claude-hook.ts`:

1. `PermissionRequest` hook fires; the script POSTs the request and **waits** for a decision.
2. The server holds it up to `PERMISSION_DECISION_WAIT_MS = 300_000` (`constants.ts:263`), only while a **control-capable** client is connected and only for projects **opted in** to browser approvals.
3. An answer is printed as Claude's documented hook output `{hookSpecificOutput:{hookEventName:"PermissionRequest",decision:{behavior:"allow"|"deny"}}}` (`claude-hook.ts:104-118`); **deny wins** any race.
4. No answer → print nothing → the terminal prompt stays in charge. Also withdraws if the session moves on (`PreToolUse`/`PostToolUse`/`Stop`/`SessionEnd`, `permissionBroker.ts:29-40, 182`).
5. Long requests (>8,192 chars) cannot be approved remotely (`PERMISSION_DETAIL_MAX_CHARS`).

That is a genuinely good safety posture: **the terminal remains the source of truth; the phone is an accelerator, never a replacement.**

### 5.4 No robot hand

There is **no** screen capture, no synthetic input, no accessibility API use anywhere in the reference. `grep -ril "robot|screenshot|screen capture|accessibility|UIAutomation|AXUIElement|SendInput|nut.js|robotjs"` over `server/src`, `core/src`, `webview-ui/src` returns a single unrelated hit (a tune name in `webview-ui/src/music/tuneNames.ts`). The PRD's F-203 has no precedent here; it is new work with new risk.

---

## 6. Transport, authentication, and what a viewer may see

| Control | Implementation | Source |
| --- | --- | --- |
| Default bind | `host = '127.0.0.1'` unless `--host` given | `server.ts:90` |
| Server token | minted at startup, printed inside the local URL, carried as `?token=` on privileged sockets; "the Jupyter model" | `serverToken.ts`, `wsAuth.ts:30-52` |
| Why a token, not "loopback is enough" | documented reproduction: a LAN TCP forwarder to 127.0.0.1 presents `remoteAddress = 127.0.0.1` | `wsAuth.ts:33-45` |
| Control vs watch | a tokenless client still connects and **watches**; it cannot act | `wsAuth.ts:46-49` |
| Control PIN | 6–12 digits, scrypt hash in `~/.pixel-agents/control.json`; 5 failures → 15 min lockout per address, 20 globally; 30 min idle re-lock | `controlPolicy.ts:24-32, 183-260` |
| Audit | every control action appended to `control-audit.jsonl` — what, when, from where; **never** PINs, commands, prompts, keystrokes | `controlPolicy.ts:1-14, 425-445` |
| Read-only redaction | tokenless viewers get "Running a command" / "Editing a file" instead of the command line; permission detail is redacted | `viewerRedaction.ts:1-40` |
| Origin/Host gate | allowlist of hostnames; `origin:false` CORS | `wsAuth.ts`, `httpServer.ts:148` |
| Accepted risk, stated | over plain HTTP the token and PIN cross the LAN unencrypted; use a TLS reverse proxy | `controlPolicy.ts:15-18` |

This is the model to keep: **one privilege gate, unit-testable, with the token carried out-of-band from the transport.**

---

## 7. Guard / runaway prevention — absent

- `grep -n "budget|loop|runaway"` over `server/src` returns only unrelated matches (event loop, for-loops). **There is no turn budget, no token budget, and no loop detector.**
- What exists that a guard can *measure*:
  - `contextUsage.ts` — per-turn context fill, summing input + cache-read + cache-create tokens, explicitly "a snapshot of the newest turn, never a running total".
  - `usageLimits.ts` — plan usage windows reported by the CLI's usage bridge, persisted to `~/.pixel-agents/usage-limits.json`.
  - `stuckAgents.ts` — a UI heuristic ("working but quiet for N minutes"), framed as a question.
- What is missing for a guard: a **turn counter the bridge owns**, a **budget with an enforcement point**, a **loop signature**, and a **stop ladder**. All of §M1 in our plan is new work.

---

## 8. Skin coupling — why "fork it and re-skin" is the expensive road

Evidence that the UI is one bespoke pixel engine, not a themeable shell:

- 40,306 lines of `webview-ui/src`, of which `office/engine` (game loop, renderer, characters, seats, blink, matrix effect), `office/sprites`, `office/layout` are the bulk.
- Colour comes from one hard-coded `:root` block of CSS variables (`index.css:11-33`); a `grep` for `theme` finds only a page-background hook and a terminal pane.
- Server→client messages are named after the office metaphor: `agentToolStart`, `agentToolPermission`, `subagentToolStart`, `characterSpritesLoaded`, `floorTilesLoaded`, … (`core/src/messages.ts:125-560`).
- `observedStatus()` maps agent activity into the renderer's `Read`/`Edit` animation taxonomy (`sessionObservers/observer.ts:47-54`).

So the seam that exists is a **socket carrying office-shaped events**, not a product-neutral state stream. Re-skinning means either (a) rendering in the office's terms forever, or (b) carving a neutral schema out of a 40k-line renderer. We choose (b), at design time, in a new codebase (§9→plan §4, §9).

---

## 9. Verdict: steal the knowledge, not the code

| Reuse as knowledge (E1, verified by reading) | Build ourselves |
| --- | --- |
| Exact on-disk formats and locations for Claude, Codex, Gemini CLI, Antigravity (+ Grok as unverified) | A neutral event schema and a skin-free core |
| The JSONL tail semantics (offset, partial lines, inode/truncate reset) | Turn budget, token budget, loop detector, stop ladder |
| The permission-request hold design (single-use, deny-wins, terminal stays authoritative) | Capability matrix per agent (observe / instruct / approve / stop) surfaced honestly |
| Token-first privilege gate + control PIN + audit + viewer redaction | Skin pack format and a Flutter skin host |
| The "never touch watched files" observer contract | Robot hand (M3) with target verification, or refuse |
| Hook identity rules for editing another tool's config | A single ~6–8k-line codebase instead of inheriting 110k lines and 149 test files |

**Do not inherit:** the 40k-line pixel renderer, office-shaped message names, the Node/`node-pty` native-module packaging problem (`ptyModule.ts:1-18` documents two real failure modes, including npm ≥ 11.16 blocking `node-pty`'s post-install chmod), or the assumption that observation implies control.

---

## 10. Outside comparison (verified URLs)

| Project | What it is | What we take | What we leave |
| --- | --- | --- | --- |
| `pixel-agents-hq/pixel-agents` v1.6.0 (upstream) | Same server/webview, Claude-only, no observers/approval/control policy (`audit/upstream` diff) | Hook + transcript two-path model | Single-agent scope |
| `JohnRiceML/clawport-ui` (README fetched) | Next.js dashboard over an **OpenClaw gateway** (`localhost:18789`), org chart, kanban, costs, memory browser, "Five Themes … all CSS custom properties" | The theme-as-tokens idea; cost/usage panels | A gateway dependency and an account/agent framework we do not have |
| `Alireza29675/teamctl` (README fetched) | Teams defined in `.team/*.yaml` + role markdown; real CLI processes supervised in **tmux**; **SQLite mailbox over MCP** as the agent-to-agent channel; `teamctl ui` dashboard; Telegram bot for phone | Mailbox concept for agent↔agent turns; "closing the dashboard leaves agents running" | tmux as the substrate (Windows-hostile), YAML org design |
| `mertkayacs/reevesagents` (README fetched) | 26 CLIs, each in its own tmux window; `peek` / `send` / `key enter` / `interrupt` / `wait` / `stop`; Web UI; **MCP** so one agent can drive the others; state in `~/.reeves` JSON; "answers on 127.0.0.1 only and rejects foreign Host and Origin headers" | The primitive set (`peek/send/key/interrupt/wait`) as our bridge's *internal* API; loopback + Host/Origin guards | tmux dependency; "workers act without asking you first" model |
| `Florious95/team-agent` | Multi-CLI teams (`claude`/`codex`/`copilot`) in one window, lead orchestrates | Cross-vendor team framing | In-session orchestration, not remote control |
| `pixel-agents` + ClawPort/teamctl/reeves convergence | All four converge on: read the agent's own state, keep a local store, expose a thin UI, gate control | Confidence that the architecture in our plan is the conventional one | — |

Not verified: any behaviour of these projects beyond their README text (E1). OpenClaw itself (the gateway) was not installed or inspected.

---

## 11. Risks this analysis exposes

| # | Risk | Evidence | Mitigation in plan |
| --- | --- | --- | --- |
| R1 | Log formats drift between CLI versions | Gemini already has two shapes; Grok adapter is doc-only (`grok.ts:1-20`) | Adapter contract + version probe + "degrade to raw tail", per-adapter fixtures |
| R2 | "Instruct any session" is not achievable without owning its terminal | `isExternal` sessions have no terminal (§5.2) | Make ownership explicit: `observe` vs `own`; guard and stop only where we own |
| R3 | Antigravity input may have no supported path | no input code in reference; PRD Q1 | Observe first; robot hand or IDE extension later, behind verification gate |
| R4 | Editing `~/.claude/settings.json` breaks user config | the fork's own bug list (`claudeHookEntries.ts:34-52`) | Both-ends identity rule, refusal over repair, one-time backup, dry-run diff |
| R5 | Native PTY packaging kills installs | `ptyModule.ts:1-18` | Single static binary (plan §4) |
| R6 | Approval becomes a foot-gun | `permissionBroker` holds requests | Single-use, expiry-to-deny, destructive-command always asks |

---

## 12. Korean summary (요약)

- **레퍼런스는 "관찰"은 잘 되어 있고 "지시"는 절반만 되어 있습니다.** Claude Code는 훅 12종으로 실시간 상태를 받고, 나머지 Codex·Gemini·Antigravity·Grok은 각자의 로그 파일을 1초마다 읽어 상태를 추정합니다. 파일 위치와 형식은 실제 코드로 확인해 표로 정리했습니다(§3).
- **가장 중요한 발견:** 브릿지가 **직접 띄운 세션(PTY 소유)** 에만 명령을 넣을 수 있고, 그냥 발견한 세션은 **보기만** 됩니다(`isExternal`). "이미 켜둔 터미널에 지시하기"는 레퍼런스에 없는 새 기능입니다.
- **승인 게이트는 그대로 배울 만합니다.** 권한 요청을 붙잡아 두고, 폰에서 허용/거절을 받아 Claude의 훅 출력으로 돌려주며, 답이 없으면 터미널이 원래대로 진행합니다(거절 우선, 5분 대기, 옵트인 프로젝트만).
- **무한루프 방지는 없습니다.** 턴/토큰 예산, 반복 감지, 정지 단계 모두 새로 만들어야 합니다. 다만 토큰 사용량은 이미 읽을 수 있는 데이터가 있습니다(§7).
- **UI는 스킨이 아니라 픽셀 오피스 그 자체**입니다. 4만 줄 렌더러, 하드코딩된 색 변수, 오피스 용어로 된 이벤트 이름 — 그래서 "포크해서 벽지 갈기"는 비쌉니다. 이벤트 스키마를 새로 정의하고 스킨을 갈아끼우는 구조로 갑니다.
- **가져올 것:** 파일 형식·위치, 로그 테일 의미론, 승인 대기 설계, 토큰 권한 게이트, 관찰 전용 규칙. **가져오지 않을 것:** 코드, 픽셀 렌더러, Node 네이티브 PTY 패키징 문제, "관찰=제어"라는 착각.
