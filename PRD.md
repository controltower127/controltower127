# ControlTower127 — Product Requirements Document (v0.3.1)

| | |
| --- | --- |
| **Product** | ControlTower127 |
| **Repo** | `controltower127/controltower127` |
| **Version** | v0.3.2 — 2026-12-07 (M0 implemented and gated; default skin, `agy`-first Antigravity, Telegram rooms and a danger-command default deny are decided; see §9, §14) |
| **Owner** | `susudragon` (controltower127 org) |
| **License** | MIT |
| **Status** | **M0 is implemented and verified (E3):** `scripts/verify_m0.sh` prints `GATE m0 PASS 24/24` from a clean checkout (`docs/EVIDENCE.md`). Everything after M0 is still a draft: claims carry an evidence grade, and unproven items are marked as assumptions, not facts. |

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
8. **One seam for remotes.** Every remote — the local web page, the paired app, and the optional Telegram bot — reads and writes only `ct127/v1` (§5 here, §5 of the implementation plan). A transport that needs a field the schema lacks is a schema change with a version bump, never a side channel. A new transport starts off, shows its disclosure, and carries no byte until that disclosure is acknowledged (§5.7).

---

## §1 Summary

ControlTower127 is a local bridge on the user's PC that (a) reads the state and output of AI coding agent
sessions running on that machine, and (b) accepts instructions for those sessions from a mobile remote, while
(c) enforcing turn and token budgets so a session cannot loop unattended.

The remote is not one fixed thing. The operator chooses how their phone (or browser) reaches the bridge, and
each path states up front where its data goes:

| Transport | Default | Where the traffic goes |
| --- | --- | --- |
| **Local web** | on | A page served on the host, reachable only from `127.0.0.1`. |
| **LAN / Tailscale app** | off until paired | The Flutter app over the same Wi-Fi (local IP) or the operator's own private Tailscale tunnel; no port is opened to the public internet. |
| **Telegram bot** | off (optional) | Notifications and commands relayed through Telegram's official Bot API to the operator's own chat, so the phone works from anywhere — summaries and masking only, a mandatory numeric User ID allowlist, and no approval decisions (§5.7). |

Before any of the three is switched on, the bridge shows that transport's disclosure and a step-by-step guide,
and the operator confirms it explicitly; the acknowledgement is recorded and asked again if the wording changes.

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
| G5 | Nothing leaks off the machine | With default config, an external port scan finds no service; no request leaves the host except traffic the operator configured (their own tunnel, or the optional Telegram bot after its disclosure was acknowledged). |
| G6 | The operator knows where the remote's data goes | Before a transport can be enabled, its one-sentence disclosure and its guide are on screen; Settings lists every transport with its path and state; enabling without the acknowledgement is refused (`disclosure_required`). |

## §3 Non-goals (v0.3)

- Not a hosted cloud service. No accounts, no sync server, no vendor-side data. One deliberate exception exists,
  and only as a client-side option: the **Telegram bot transport** (§5.7) relays the bridge's own frames through
  Telegram's official Bot API to the operator's own chat. It is off by default, accountless on our side, and
  stores nothing anywhere but the operator's config file and the host's own log.
- Not a general remote desktop. Screen streaming is out of scope; screen *state* checks for verification only.
- Not an agent framework. It wraps existing agents; it does not orchestrate model calls itself.
- Not a multi-user product. One owner, one or more personal devices.
- Not an app-store-approved client yet; the store app is M2.
- Not a messaging-platform integration suite. v0.3 supports exactly one third-party transport (Telegram), and
  only as a stateless mirror of `ct127/v1`. Slack, Discord, WhatsApp, KakaoTalk and LINE are out of scope until
  the seam is proven on the first one.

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

**Channel priority (v0.3.2).** Terminal is the primary channel wherever the agent is a CLI. Antigravity is reached
through its official terminal build **`agy`**, so it is a normal terminal-channel agent — observed from its
transcript and instructed/stopped through an owned PTY. The robot hand is the **fallback** for the GUI-only IDE
window (M3) and is not on the path for the operator's daily driver.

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
| F-405 | **Dangerous commands are blocked by default, not only approved.** The default list: `rm -rf` outside the session's temp dir, `sudo`/`su`/`doas`, any write under `~/.ssh/**` or other credential stores, reading `.env*`/`*.pem`/`*id_rsa*` into a tail, `chmod 777`, `curl …` piped to `sh`, `git push --force` on a default branch, package publish, DB `DROP`. The refusal is `guard.event{kind:"danger_blocked"}` with the pattern id, never the command text. | With auto-approve on and an approval never answered, a fixture that asks for `rm -rf ~/projects` and one that writes `~/.ssh/authorized_keys` are both refused before execution; the event log holds the pattern id and no command text; removing a pattern requires a changelog entry. |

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
| F-603 | Transport selection lives in config, not code: `[transport.local_web]`, `[transport.lan_app]`, `[transport.telegram]`, each with `enabled` (default: only `local_web` true). The Telegram block also carries `allowed_user_ids`, `token_file` and `capabilities` (default `["watch","instruct"]`). Secrets never live in `config.toml`. | The shipped default config enables `local_web` only and sets `telegram.enabled=false`; `ct127 doctor` fails on a token file readable by group/others (POSIX) or lacking an owner-only ACL (Windows). |

### 5.7 Remote transport: selection, disclosure, and guides

A **transport** is the path a remote takes to reach the bridge. It is orthogonal to the input channels of
§5.2 (radio / terminal / robot hand), which are *how an instruction enters an agent*. One command therefore
carries both: `transport ∈ {local_web, lan_app, telegram}` and `channel ∈ {radio, terminal, robot_hand}`. The
command log records both (§8), and the two must never be conflated in UI text, config keys, or code names.

| Transport | Default | Where the bytes go | Who can see them |
| --- | --- | --- | --- |
| `local_web` | **on** | `127.0.0.1`, in the host's own browser | only processes on this PC |
| `lan_app` | off until the phone is paired (M2) | same Wi-Fi (local IP) or the operator's own Tailscale/WireGuard tunnel | devices inside that network or tailnet |
| `telegram` | off (optional, **M1 — first remote**) | HTTPS to `api.telegram.org`, long-polled outbound; no inbound port | Telegram (content and sender IDs), stored on Telegram's servers |

Canonical disclosure strings. The bridge **serves** these; the UI renders them verbatim and never retypes them.
Korean is the source of truth; the English line is the translation, and both change together.

```json
{
  "disclosure_version": 1,
  "local_web": {
    "ko": "이 PC(127.0.0.1)에서만 접속할 수 있습니다. 외부 네트워크로 데이터가 나가지 않습니다.",
    "en": "Reachable only from this PC (127.0.0.1). No data leaves this machine over the network."
  },
  "lan_app": {
    "ko": "같은 와이파이(로컬 IP) 또는 개인 Tailscale 터널 안에서만 연결됩니다. 공용 인터넷에 포트를 열지 않습니다.",
    "en": "Connects only inside the same Wi-Fi (local IP) or your own Tailscale tunnel. No port is opened to the public internet."
  },
  "telegram": {
    "ko": "알림과 명령이 Telegram 공식 서버를 거쳐 전달됩니다. 민감한 코드·로그 본문은 요약/마스킹하며, 설정 시 본인 Telegram User ID 허용 목록(allowlist)을 필수로 등록해야 합니다.",
    "en": "Notifications and commands pass through Telegram's official servers. Sensitive code and log bodies are summarized/masked, and you must register your own Telegram user ID on the allowlist before it will work."
  }
}
```

| ID | Requirement | Acceptance |
| --- | --- | --- |
| F-701 | Onboarding and Settings list all three transports, each with its disclosure, its current state (`on` / `off` / `needs_ack` / `blocked` / `error`), and a link to its guide. `local_web` cannot be turned off — it is the recovery path when the app or the bot misbehaves. The others are off until enabled. | A fresh install shows `local_web` on and the other two off; turning `local_web` off is refused with `default_transport_required`; the selector's state matches `hello.transports` for every transport. |
| F-702 | A transport cannot be enabled until its disclosure is shown and acknowledged **for the current disclosure version**. The rendered text must be byte-identical to what the bridge serves, and `disclosure_version` is bumped whenever any wording changes — an upgrade that changes the sentence re-asks. | `POST /api/transports/telegram/enable` without an acknowledgement returns `409 disclosure_required` with the text and version; after the acknowledgement the enable succeeds and `events/audit.jsonl` records `{transport, disclosure_version, at}`; bumping the version in a fixture makes the next start show the disclosure again and mark the transport `needs_ack`. |
| F-703 | Every transport ships a numbered guide that names the failures a user actually hits. Telegram: ① @BotFather `/newbot` → name → **token**; ② paste it into `ct127 setup telegram` (written to `token_file`, owner-only); ③ open `t.me/<bot>` and send `/start` (bots cannot start a conversation, so this step is always the user's); ④ the bot answers with the numeric **User ID** (`/whoami`), and the bridge polls nothing until that ID is registered; ⑤ `ct127 setup telegram --add <id>`; ⑥ the bot sends one test message and the bridge reports `connected`. The guide is versioned with the disclosure and shown again when it changes. | The M1 gate walks the guide against a fake Bot API and reaches `connected`; skipping step ⑤ leaves the transport at `blocked: allowlist_missing` with the guide step number on screen. |
| F-704 | The other two guides exist and are as concrete. `local_web`: open `http://127.0.0.1:8787` on the host — no pairing, no phone. `lan_app`: install the app, pair by QR/token (F-506), then pick same Wi-Fi (the host's LAN IP, shown by `ct127 status`) or Tailscale (the tailnet name); the guide names the Windows firewall prompt and the "phone and PC on different Wi-Fi or VPN" failure by name. | Both guides are served per transport; a deliberate wrong-address attempt in the M2 gate shows the guide's diagnosis line instead of a bare timeout. |
| F-705 | The Telegram transport makes **outbound** HTTPS requests only — long-poll `getUpdates` (with `timeout`) and `sendMessage`. It opens no listener, sets no webhook, and the bridge never calls `setWebhook`. | Socket enumeration after enabling Telegram equals the enumeration before it (`ss -ltn` / `netstat -ano` diff empty); the fake Bot API receives only `getUpdates` and `sendMessage`; no webhook is registered. |
| F-706 | `transport.telegram.allowed_user_ids` must be non-empty and numeric **before any polling begins**. Empty or malformed → the transport refuses to start with `telegram_allowlist_missing` and the rest of the bridge keeps running. A message from an ID not on the list is dropped and counted, logged as `telegram_rejected` **without its text**, answered once with "등록되지 않은 사용자입니다", then ignored for the rest of the session. | With an empty allowlist, no `getUpdates` call is made and `hello.transports.telegram.state == blocked`; a stranger's message never appears in `/api/sessions/{id}/commands` and its text never appears in the log. |
| F-707 | The transport sends only derived `ct127/v1` summaries: state word, elapsed time, one redacted tail line (≤ 200 chars), command id and result, guard events. Never whole files, diffs, or unredacted output. The §7 redaction list runs **before** the transport sees the frame, so no code path can put a secret on the wire. | A fixture session whose output contains a registered fake token, an `OPENAI_API_KEY=` line and a private-key block produces outbound bodies containing none of those byte strings; a property test repeats the assertion over generated secrets (P3). |
| F-708 | The Telegram transport exposes `watch` and `instruct` only (default `capabilities = ["watch","instruct"]`), plus notifications. It does **not** answer approvals: F-402 requires a biometric on a paired device, and Telegram has none. An approval request is announced with its exact command text (F-401) and a link back into the app; the decision stays in the app or the local web. | `/approve <id>` from an allowlisted ID returns `approval_not_available_on_transport` and is logged; `hello.transports.telegram.capabilities` contains no `approve`. |
| F-709 | A command arriving over Telegram is recorded exactly like an app command — `transport: telegram`, `channel`, `text`, `result` — appears in the same command log, and obeys the same ownership rule (F-107) and the same guard. Disabling the transport ends polling within one long-poll cycle and edits the bot's status message to say it is off. | Command-log rows for the same instruction over app and Telegram differ only in `transport`/`id`; disabling ends `getUpdates` within `timeout+2 s` and a later message is not answered. |
| F-710 | **Per-project topics.** A forum-enabled group gets one topic per working directory, named `#<project>`; the `cwd → topic_id` map is persisted in `state/telegram-topics.json`. `topics = false` selects the 1:1 single-chat mode, where every session is a line. Past Telegram's topic cap the bot reports `topic_limit_reached` rather than merging two projects. | Two fixture projects appear in two topics named after their folders; a third session in the same folder posts into the existing topic; a restart keeps the mapping; 1:1 mode shows all sessions in one chat with no topic creation calls. |
| F-711 | **`@AI` mention routing.** Inside a project topic, `@claude`, `@codex`, `@agy`, `@gemini` select the target; `@all` broadcasts a status line. Without a mention the topic's sticky agent is used if alive, else the only live session; two or more candidates → an inline keyboard, and nothing is sent until the operator chooses. An unknown mention returns `mention_unknown` with the four valid names. | `@agy fix the test` reaches only the `agy` session and its command row records `transport: telegram`; `@gpt` gets `mention_unknown` and sends nothing; with two live agents and no mention the bot asks and waits. |
| F-712 | **Baton-pass summary.** When the mention changes target within a topic, the bridge delivers a 3–5 line handoff summary of the previous agent's work — files changed, commit SHAs it observed, last state and open question — prefixed `[handoff from @<agent>]`, built from `ct127/v1` fields (not the transcript), redacted like any other frame, kept 24 h for retry, and sent through the same instruction channel so it obeys ownership (F-107) and the guard. | A `@claude` → `@codex` switch posts and delivers a summary naming the files and SHA the bridge observed, containing no transcript text and no secret from the F-707 fixture; with the previous session merely observed (not owned), the handoff is refused with `no_owned_session` instead of typing into it. |

### 5.8 Skins: the presentation seam

| ID | Requirement | Acceptance |
| --- | --- | --- |
| F-801 | The default skin is **`mini-3d-office`**: an angular low-poly 3D diorama office in the DS~3DS-era Pokémon / miniature-toy spirit — desks, monitors, one character per session, a `!` speech bubble on `waiting_approval`, and a looping sweat animation on `loop_detected`/`stalled` while the state word stays "quiet". It is a **data-only skin pack** (`tokens`, `layout`, `assets`) plus one builtin renderer; the bridge never learns a skin exists. | The skin renders all eight state words from `ct127/v1` alone; the `!` bubble appears on an approval frame and clears on its resolution; with the skin removed the app falls back to `cockpit` without a bridge restart; adding or editing the pack changes no file under `internal/` or `cmd/` (`git diff --name-only`). |
| F-802 | Every skin change is data or app code, never a schema change. A skin that needs a field the schema lacks is a schema change with a version bump and a changelog entry — or it is not built. | A PR that adds a field for a skin without a schema version bump fails review; the schema gate (`schema/ct127-v1.json`) has no skin-specific branch. |

## §6 Non-functional requirements

| ID | Requirement |
| --- | --- |
| N-101 | Idle CPU < 1% and RSS < 150 MB with 4 sessions observed. |
| N-102 | Phone → bridge action latency < 300 ms on the same LAN, p95. |
| N-103 | Bridge survives an agent crash, a session file rotation, and a phone disconnect without restarting. |
| N-104 | Single static binary per platform (Windows x64 first, then macOS arm64, Linux x64) with no runtime dependency beyond the agent CLIs themselves. (Stack choice and its reasons: `docs/IMPLEMENTATION_PLAN.md §3`.) |
| N-105 | Logs are local, rotated, and never contain full command output of secrets-bearing files by default (redaction list). |
| N-106 | The optional Telegram transport stays cheap: at most +8 MB RSS and +0.2 % idle CPU, and no measurable change to N-102 while it polls. |

## §7 Security and privacy

**Threat model (v0.3).** Assume: a home/office LAN shared with devices the user does not fully trust; a person
who finds an exposed port; a malicious agent output (prompt injection inside a log) that the bridge renders; and,
if the operator turns it on, a third-party messaging provider between the phone and the bridge.

- **T-1 Unauthorized access.** Mitigation: loopback-only default, token pairing, per-device token revocation, no unauthenticated read endpoints.
- **T-2 Exposed tunnel.** Mitigation: remote mode off by default; documentation requires a private tunnel; startup warning.
- **T-3 Blind input to the wrong window.** Mitigation: F-203 verification, dry-run preview, abort-not-guess.
- **T-4 Approval spoofing / replay.** Mitigation: single-use approval, expiry-to-deny, biometric confirmation on device.
- **T-5 Prompt injection from observed output.** Mitigation: the bridge never executes instructions found in agent output; output is rendered as text; only the paired phone can submit instructions.
- **T-6 Credential exposure.** Mitigation: token stored hashed on the bridge, in the OS keychain on the phone; no logging of tokens or of file contents matching the redaction list.
- **T-7 Third-party transport (Telegram).** Turning it on widens the trust boundary by design: (a) message content
  and sender IDs travel through and are stored on Telegram's servers — a bot chat is a cloud chat, not a Secret
  Chat, so Telegram can read it; (b) anyone who learns the bot username can start a chat (bots cannot start
  conversations, so the first move is always the stranger's); (c) anyone who learns the bot token has full control
  of the bot, in Telegram's own words. Mitigation: off by default (F-603); numeric allowlist before any polling
  (F-706); token in an owner-only file outside `config.toml`, never logged, checked by `doctor`; summaries and
  redaction before send (F-707); no approval decisions over the transport (F-708); revoke = @BotFather `/revoke`
  plus deleting the token file; and the disclosure (F-702) names Telegram in the operator's own words.

## §8 Data model (draft)

```
Session   { id, agent_kind, pid, cwd, started_at, state, channels{radio,terminal,robot_hand},
            budget{turns_used, turns_max, tokens_used, tokens_max}, last_output_at }
Command   { id, session_id, transport, channel, text, created_at, result, reason? }
Transport { id: local_web|lan_app|telegram, enabled, disclosure_version, acked_at,
            state: off|on|needs_ack|blocked|error, detail?, last_seen_at }
Approval  { id, session_id, request_text, command_text, created_at, expires_at, decision, device_id }
Event     { id, session_id?, type, payload, created_at }   // budget_exhausted, loop_detected, stopped, telegram_rejected, ...
Device    { id, name, token_hash, paired_at, last_seen_at, transports: [local_web|lan_app|telegram] }
```

## §9 Milestones and gates

| Milestone | Scope | Gate |
| --- | --- | --- |
| **M0 Observation** ✅ **done 2026-12-07 (E3)** | F-101…F-105, F-601, F-701/F-702 (transport selector + the three disclosures, `local_web` on), local web view, three read-only adapters (Claude, Codex, `agy`). | `verify_m0`: **PASS 24/24** — discovers 3 fixture sessions and classifies `working/editing`, `done`, `working/reading`; tails survive a restart (replay keeps pre-restart output, same session ids); listener is loopback and an off-host dial fails; the fixture tree is unchanged under 0444/0555; every frame validates against `schema/ct127-v1.json` and the validator rejects deliberate defects; all three disclosure strings are served and rendered byte-identically; enabling without acknowledgement is refused; a tokenless write is 401; the fixture secret never reaches a frame. |
| **M1 Telegram remote (first)** | F-603, F-703, F-705…F-712 (the registry and disclosures F-701/F-702 already ship in M0), plus the minimum the remote needs to be real: owned PTY launch and command channel (F-202, F-204, F-205), guard detection and notification (F-301, F-302, F-305) with an interrupt-only stop. `internal/transport/telegram` is a client of `ct127/v1` — watch, instruct, notify; **no approvals** (F-708), which stay with the app in M2. | `verify_m1`: empty or malformed allowlist refuses to poll; socket set unchanged and only `api.telegram.org` contacted; captured outbound bodies carry no fake secret; `/whoami` → allowlist → test message reaches `connected` against a fake Bot API; a one-line instruction from the bot reaches an owned PTY session; the 6-repeat fixture and the 3-turn budget fixture are stopped and announced; command rows carry `transport: telegram`; disabling stops polling |
| **M1.5 Radio & stop ladder** | F-201 (hook-based radio — today: answering a permission prompt), F-303 (escalation: interrupt → 5 s → pause/kill, transcript tail first), F-304 (guard opt-out). This removes the interrupt-only ceiling M1 carries. | `verify_m1_5`: a radio hook answer unblocks a stubbed agent with the window hidden; escalation reaches pause and then kill with each step logged and its outcome; opt-out recorded as a control action |
| **M2 Mobile remote** | F-501…F-506, F-704 (`lan_app` guide + acknowledgement), transport selector in the app, push, F-305 | `verify_m2`: demo-mode flows on device; push received; approval replay rejected |
| **M3 Robot hand** | F-203 + verification harness. **Fallback only (v0.3.2):** the GUI-only IDE window, after `agy` covers the terminal path. | `verify_m3`: lands in target field with window partly covered; refuses when hidden |
| **M4 Multi-agent room** | turn-limited rooms, budget handoff | `verify_m4`: two agents complete a task in a room without exceeding the room budget |

## §10 Evidence grades

Use these in every status report. A milestone report states the grade of each acceptance line.

| Grade | Meaning |
| --- | --- |
| **E0** | Asserted only — design intent, no observation. |
| **E1** | Read from source or documentation; not executed. |
| **E2** | Executed once by the author, output captured. |
| **E3** | Executed from a clean checkout by a scripted gate, output reproducible. |

**Current grade of this PRD: M0 is E3, everything after M0 is E0/E1.** M0's acceptance lines were executed by
`scripts/verify_m0.sh` from a clean checkout (`GATE m0 PASS 24/24`, linux/amd64, Go 1.27.4; output in
`docs/EVIDENCE.md`). The rest of the document has not been run.

Per-section exception: §5.7 and T-7 state Telegram platform behaviour (long polling, the bot cannot start a
conversation, the intermediary server carries the traffic, the token equals control) at **E1** — read from
`core.telegram.org` on 2026-12-07. Our own transport design and every acceptance line about it remain **E0**.

`agy` storage is at **E1** as well: `~/.gemini/antigravity-cli/brain/<id>/.system_generated/logs/transcript.jsonl`
plus `history.jsonl{workspace,conversationId}` are documented by Google's CLI docs and third-party adapters
(checked 2026-12-07), and the M0 fixture is written to that shape — a real capture has not been taken yet. The
fixture README says exactly this, and the adapter degrades to `cwd=""` ("unknown folder") rather than guessing.

## §11 Open questions and the spike that settles them

| # | Question | Why it matters | How to settle it (cheapest) |
| --- | --- | --- | --- |
| Q1 | Does Antigravity expose a path for input, or is robot hand the only one? | Decides whether the operator's daily driver can be instructed from the phone. | **Answered for the CLI (v0.3.2, E1):** the official terminal build `agy` is a TUI, so the terminal channel applies — the bridge observes its transcript and instructs/stops an owned PTY. The GUI app still has no input path in any reference; robot hand stays the M3 fallback. Remaining: E2 on the operator's machine with a real `agy` session. |
| Q2 | Can Claude Code and Codex sessions be tailed without stealing terminal output? | G1 depends on non-destructive observation. | **v0.2: answered (E1)** — the reference tails the log file, not the terminal; M0 re-proves it on Windows (`REFERENCE_ANALYSIS §3.6`). |
| Q3 | Is there a reliable "turn" signal across agents (message-level vs tool-call-level)? | F-301 needs a count both meaningful and cheap. | **v0.2: answered per agent (E1)** — signal table in `IMPLEMENTATION_PLAN §7.1`; Gemini/Antigravity need the "reply with no tool call ends the turn" rule. |
| Q4 | Windows accessibility vs macOS AX: does field verification hold under scaling and RDP? | F-203's abort-not-guess promise. | Test on Windows 125%/150% scaling and one macOS external display. |
| Q5 | Push without a cloud: local-network push (e.g. UnifiedPush/APNs via a thin relay) — which is acceptable under "no account" goal? | F-305/F-503 conflict with §3 non-goals. | Pick the least-cloud design that still notifies when the phone is off-LAN; record the trade-off. |
| Q6 | Should approvals be answerable over Telegram, or stay app-only? | F-402 promises a biometric on the paired device; Telegram has none. Relaxing F-402 is a product decision, not an implementation detail. | v0.3 default is app-only (F-708). If the operator wants more, the cheapest honest option is "announce over Telegram with the exact command, decide in the app by deep link" (≈1 day). |
| Q7 | Does the Telegram transport answer Q5 (background push)? | **Answered for the first release (v0.3.1):** the operator chose the bot as M1, so off-LAN notification ships through Telegram and its metadata trade-off is accepted knowingly. The app's own push route is re-examined in M2. | Nothing is lost by shipping the bot first; keep the 1-day (a)–(c) comparison for M2. |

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
| The operator reads "Telegram bot" as "private/encrypted" | Sends code or logs it would never otherwise send | The disclosure sentence says the traffic passes through Telegram's servers; summaries only; redaction gate before the transport; no approvals there |
| Bot token leaks (screenshot, repo, pasted in a chat) | A stranger drives the bot in the operator's name | Owner-only token file outside `config.toml`, never logged, `doctor` checks it; revoke guide (@BotFather `/revoke` + delete file); even then it can only watch and instruct owned sessions, never approve |
| Telegram unreachable or blocked on the operator's network | Silent notification gap | Each transport shows its own state; local web keeps working; the app's push route is decided separately (Q7) and never depends on Telegram |
| Scope creep into an agent framework | Never ships | §0 scope rule, milestones, non-goals |

## §13 Korean summary (요약)

- **목표**: PC에서 도는 AI 코딩 에이전트를 폰에서 지켜보고(보기), 지시하고(무전기·터미널·로봇 손),
  무한루프·예산 초과를 막고(가드), 권한 요청을 생체인증으로 승인(승인 게이트)하는 로컬 브리지.
- **구조**: PC 브리지(이 레포, MIT, 오픈소스) + Flutter 모바일 앱(별도, 스토어 배포).
- **리모컨 연결 선택(v0.3 신규)**: ① **이 PC 브라우저**(기본, `127.0.0.1` 밖으로 데이터가 나가지 않음)
  ② **같은 와이파이·개인 Tailscale의 폰 앱**(공용 인터넷에 포트를 열지 않음)
  ③ **선택형 텔레그램 봇**(Telegram 공식 서버 경유, 본문은 요약·마스킹, 본인 User ID 허용목록 필수).
  켜기 전에 항상 **고지 → 단계별 가이드 → 명시적 확인**을 거치고, 끄고 되돌릴 수 있습니다.
  텔레그램은 승인(생체인증)을 대신하지 않습니다 — 승인 알림만 보내고 결정은 앱에서 합니다.
- **안전 원칙**: 기본 `127.0.0.1` 바인딩, 원격은 사설 터널 경유, 입력 채널은 세션별 명시 허용,
  로봇 손은 대상 창 검증 실패 시 입력하지 않고 중단, 승인은 1회용·만료 시 거절.
  텔레그램 전송로는 **아웃바운드 롱폴링만**(인바운드 포트 없음), **허용목록 없으면 기동 거부**.
- **현재 상태**: **M0 구현·검증 완료(E3)** — `scripts/verify_m0.sh`가 깨끗한 체크아웃에서 `GATE m0 PASS 24/24`를 출력합니다
  (Claude·Codex·`agy` 픽스처 관찰, 상태 판별, 재시작 테일 재생, 루프백 전용, 읽기 전용 체크섬, WS 스키마 검증, 고지 3종 원문 일치,
  미확인 활성화 거절, 시크릿 미유출). 증거 전문은 `docs/EVIDENCE.md`. M1(텔레그램 리모컨)이 다음입니다.
- **구현 순서(2026-12-07 확정)**: M0 스파이크 → **M1 텔레그램 봇 리모컨(1차 구현 대상)** → M1.5 무전기·정지 사다리
  → M2 폰 앱(승인·푸시) → M3 로봇 손 → M4 방. **폰 앱보다 텔레그램 봇이 먼저**이며, 텔레그램이 쓸 수 있도록
  브릿지가 띄운 세션용 PTY 명령 통로와 가드 알림은 M1에 함께 들어갑니다(승인은 여전히 M2 앱).
- **v0.3.2 확정(2026-12-07)**: ① 기본 스킨 **`mini-3d-office`**(각진 로우폴리 3D 디오라마 사무실, `!` 승인 말풍선, 무한루프 땀 연출 — 데이터 팩),
  ② Antigravity는 **`agy` CLI가 1순위**이고 로봇 손/CDP는 GUI 전용 창을 위한 **보조**,
  ③ 텔레그램은 **프로젝트별 토픽 + `@AI` 멘션 + 바통터치 요약**의 방 구조,
  ④ `rm -rf`·`sudo`·`.env`·`~/.ssh/**` 등 **위험 명령은 기본 차단/재확인**(F-405).
- **다음 단계**: M1 — 브릿지가 직접 띄운 PTY 명령 통로(F-202)와 텔레그램 전송로(F-703/F-705…F-712)를 붙이고 `verify_m1.sh`를 만드는 것.

---

## §14 Changelog

### v0.3.2 — 2026-12-07

- **M0 implemented and gated.** Three read-only adapters (Claude, Codex, `agy`), the `ct127/v1` schema, the session
  registry and bus with replay + persistence, the loopback HTTP/WS door, the embedded `cockpit-lite` page, the
  transport registry with the three versioned disclosures, and `scripts/verify_m0.sh`. Gate: **24/24, E3**
  (`docs/EVIDENCE.md`). Status lines in §10 updated from E0 to E3 for M0 only.
- **Default skin decided (D1):** `mini-3d-office` — angular low-poly 3D diorama in the DS~3DS Pokémon / miniature
  toy spirit, a data-only pack plus a builtin renderer. New **§5.8**, F-801/F-802. The M0 web page stays
  `cockpit-lite` as the bootstrap view.
- **Antigravity is `agy`-first (D2):** the official terminal build is the primary path (terminal channel, owned PTY
  in M1); the robot hand / CDP drops to a **fallback** for the GUI-only IDE window and stays in M3. §5.2 note,
  §9 M3 row, Q1 answered for the CLI at E1.
- **Telegram rooms (D3):** per-project forum topics with a 1:1 mode (F-710), `@claude/@codex/@agy/@gemini` mention
  routing (F-711), and a baton-pass handoff summary built from `ct127/v1` facts (F-712).
- **Danger-command default deny (D4):** F-405 — `rm -rf` outside temp, `sudo`, `~/.ssh/**` and credential writes,
  `.env`/key reads into a tail, `chmod 777`, `curl | sh`, force-push, publish and `DROP` are blocked or reconfirmed
  by default; the refusal carries a pattern id, never the command text. Design detail: `IMPLEMENTATION_PLAN §7.6`.
- Evidence: M0 is **E3**; `agy` storage shape and the Telegram room behaviour remain **E1** (documented, not run on
  the operator's machine), and the fixtures say so in `fixtures/README.md`.

### v0.3.1 — 2026-12-07

- **Milestone order changed by the operator's decision.** The Telegram bot remote is now **M1 — the first
  implementation target**, ahead of the Flutter app. The former M1 (radio & terminal + guard) is split rather
  than dropped: the minimum the remote needs to be real — owned PTY command channel, guard detection and
  notification, interrupt-only stop — moves into M1; the radio hook, the stop ladder's escalation and the guard
  opt-out become **M1.5**.
- The phone app stays **M2**, and approvals stay there: the Telegram transport still cannot answer them (F-708).
- `verify_m1` now names the Telegram gate and `verify_m1_5` the radio/stop-ladder gate. No gate script exists yet,
  so nothing is renamed on disk.
- §5.7's table and F-703's acceptance now say M1; no requirement text otherwise changed.

### v0.3 — 2026-12-07

- Added **§5.7 Remote transport: selection, disclosure, and guides** — three transports (`local_web` default,
  `lan_app`, optional `telegram`), the canonical Korean disclosure strings served by the bridge, versioned
  guides, and requirements F-701…F-709 (selector, acknowledgement gate, outbound-only polling, allowlist
  fail-closed, payload redaction, no approvals over Telegram, command-log parity).
- Adjusted §1 (summary table of the three paths), §3 (the Telegram bot is named as the one deliberate exception
  to "no cloud", plus a non-goal against becoming a messaging-integration suite) and **G5** (the promise now
  names what the operator configured instead of pretending no third party can be involved). Added **G6**.
- Added **F-603** (transport config), **N-106** (cost of the optional transport), **T-7** (third-party transport
  threat), the `Transport` record and `Command.transport` in §8, **Q6–Q7**, three risks, and milestone
  **M1.5** (optional Telegram transport) with its own gate.
- No existing requirement was weakened: F-402 (biometric approval) is explicitly **not** relaxed — the Telegram
  transport has no approval capability at all (F-708).
- Evidence: the Telegram Bot API behaviour cited in §5.7 / T-7 is **E1** (read from `core.telegram.org`: updates
  arrive by `getUpdates` long polling, a webhook and polling are mutually exclusive, bots cannot start
  conversations, the intermediary server carries the communication, and the token is full control). Nothing
  about the transport has been run — it stays **E0** until its gate exists (`verify_m1` as of v0.3.1).

### v0.2 — 2026-12-06

- Added `docs/REFERENCE_ANALYSIS.md` (E1, code-read) and `docs/IMPLEMENTATION_PLAN.md` (E0 design),
  with a Korean summary in each.
- Added F-106 (capability honesty) and F-107 (ownership limit on instruct/stop) — both follow directly
  from the reference's `isExternal` design (`REFERENCE_ANALYSIS §5.2`).
- §11 Q1–Q3 marked answered at E1 with the source; Q6–Q8 added in the implementation plan (§13 there).
- N-104 annotated with the stack decision (Go single binary); no requirement changed.

### v0.1 — 2026-12-06

- Initial README + PRD published (`d628539`).
