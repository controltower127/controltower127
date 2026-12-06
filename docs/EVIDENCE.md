# Evidence — M0 (2026-12-07)

This file records what was actually executed, with the output, so a green line in a document is never the only
claim. Nothing here is a summary of intent: every block below is a transcript.

## Environment

| | |
| --- | --- |
| Repository | `controltower127/controltower127`, branch `main` |
| Commit under test | `89897f5` (`feat(m0): bridge skeleton, three adapters (claude, codex, agy), ct127/v1, transport registry, gate`) |
| Checkout | `git clone --depth 1` of the pushed `main`, then `scripts/verify_m0.sh` from the clone root |
| Version | `0.3.2` |
| OS | linux/amd64 |
| Go | `go1.27.4 linux/amd64` |
| Date | 2026-12-07 (Asia/Seoul) |
| Command | `scripts/verify_m0.sh` from the repository root |

`verify_m0.sh` runs `go vet ./...`, `go test ./...`, `go test -run Property ./...`, builds `cmd/ct127`, and runs the
acceptance gate `ct127 gate m0 --fixtures fixtures` against a **copy** of `fixtures/` that has been made read-only
(0444 files, 0555 directories).

## Output

```
== ct127 verify_m0 ==
go      : go version go1.27.4 linux/amd64
os      : Linux/x86_64
module  : github.com/controltower127/controltower127

-- go vet --
(no output)

-- go test (unit + property) --
ok  github.com/controltower127/controltower127/internal/adapter
ok  github.com/controltower127/controltower127/internal/adapter/agy
ok  github.com/controltower127/controltower127/internal/adapter/claude
ok  github.com/controltower127/controltower127/internal/adapter/codex
ok  github.com/controltower127/controltower127/internal/adapter/tail
ok  github.com/controltower127/controltower127/internal/bus
ok  github.com/controltower127/controltower127/internal/config
ok  github.com/controltower127/controltower127/internal/httpapi
ok  github.com/controltower127/controltower127/internal/jsonschema
ok  github.com/controltower127/controltower127/internal/redact
ok  github.com/controltower127/controltower127/internal/session
ok  github.com/controltower127/controltower127/internal/transport
ok  github.com/controltower127/controltower127/internal/transport/disclosure

-- go test (property only) --
ok  github.com/controltower127/controltower127/internal/adapter            (TestPropertyTruncateKeepsValidUTF8)
ok  github.com/controltower127/controltower127/internal/adapter/tail       (TestPropertyChunkedWritesEqualsWholeParse)
ok  github.com/controltower127/controltower127/internal/jsonschema         (TestPropertyFramesFromTheBridgeValidate)
ok  github.com/controltower127/controltower127/internal/redact             (TestPropertySecretNeverSurvives)

-- build --
(ct127 binary, -trimpath)

-- acceptance gate --
PASS config.loopback_default
PASS listen.loopback_only
PASS listen.not_reachable_offhost
PASS discovery.three_agents
PASS claude.state_working_editing
PASS codex.state_done
PASS agy.state_working_reading_cwd
PASS hello.capabilities_honest
PASS disclosure.served_three
PASS disclosure.rendered_verbatim
PASS enable.requires_acknowledgement
PASS enable.with_ack_is_blocked_not_silent
PASS enable.config_edit_needs_ack
PASS disable.local_web_refused
PASS write.needs_token
PASS ws.hello_first
PASS ws.frames_match_schema
PASS ws.schema_rejects_bad_frames
PASS ws.seq_monotonic
PASS redaction.secret_never_on_the_wire
PASS readonly.fixtures_unchanged
PASS readonly.no_write_permission_needed
PASS restart.sessions_resume
PASS restart.replay_keeps_tail

GATE m0 PASS 24/24  (discovery=3 tail=3 restart=ok loopback=ok readonly=ok schema=ok disclosure=3 redaction=ok)
--- evidence ---
command : ct127 gate m0 --fixtures fixtures
duration: 439ms
os      : linux/amd64
go      : go1.27.4
version : 0.3.2
frames  : 25
```

## What each line means (mapping to the PRD)

| Gate line | PRD | What was observed |
| --- | --- | --- |
| `config.loopback_default` | F-601, F-602 | default bind is `127.0.0.1:8787`; `0.0.0.0:8787` is refused without `--i-know` and accepted with it |
| `listen.loopback_only`, `listen.not_reachable_offhost` | F-601, I1 | listener address is loopback; a dial to a non-loopback local IPv4 on the same port fails |
| `discovery.three_agents` | F-101 | three fixture transcripts found (Claude, Codex, `agy`) |
| `claude.state_working_editing` | F-102, F-103 | `working` / `editing`, title `fix login redirect`, measured tokens > 0 |
| `codex.state_done` | F-103 | `done` / `turn complete`, cwd `/work/api` |
| `agy.state_working_reading_cwd` | F-103 | `working` / `reading`, cwd `/work/web` taken from `history.jsonl` |
| `hello.capabilities_honest` | F-106, F-107 | an observed `agy` session claims observe only; `when_owned` says instruct; telegram has no approve |
| `disclosure.served_three`, `disclosure.rendered_verbatim` | F-701, F-702 | three disclosures served by `/api/transports`; each Korean string appears **byte-identically exactly once** in the served page |
| `enable.requires_acknowledgement` | F-702 | `POST …/enable` without an acknowledgement → `409 disclosure_required`, state stays `off` |
| `enable.with_ack_is_blocked_not_silent` | F-702, F-708 | after acknowledgement the M0 build reports `blocked: not_implemented`, never a fake `on`; `audit.jsonl` has the acknowledgement |
| `enable.config_edit_needs_ack` | I7 | enabling telegram only in `config.toml` leaves it `needs_ack` |
| `disable.local_web_refused` | F-701 | `409 default_transport_required` |
| `write.needs_token` | §8 privilege | a tokenless write is `401`; reads stay open on loopback |
| `ws.hello_first`, `ws.frames_match_schema` | ct127/v1 | first frame is `hello`; 25 frames validate against `schema/ct127-v1.json` |
| `ws.schema_rejects_bad_frames` | — | the validator rejects an unknown type, a missing `data`, and a string `seq` (a validator that accepts everything would make the line above worthless) |
| `ws.seq_monotonic` | ct127/v1 | sequence strictly increases across the replay |
| `redaction.secret_never_on_the_wire` | N-105, I10 | the fixture's fake `sk-gateFAKE…` never appears in a frame, while a redacted `OPENAI_API_KEY=[REDACTED]` output frame does appear |
| `readonly.fixtures_unchanged`, `readonly.no_write_permission_needed` | F-105, I6 | the fixture tree checksum is unchanged and the bridge still reduces all sessions with the tree at 0444/0555 |
| `restart.sessions_resume`, `restart.replay_keeps_tail` | F-104 | after a restart on the same state directory the session ids are identical and the replay contains the pre-restart output |

## What this does **not** prove

- **No real agent session was observed.** The three adapters were exercised on fixtures written to the documented
  shapes. `agy`'s field names in particular are E1 (public CLI docs and third-party adapters, not a capture from
  the operator's machine). The gate proves the reducer and the seam, not the format's live stability.
- **Windows was not run.** The code is platform-neutral and the read-only permission check is skipped there, but
  M0's acceptance says "Windows and Linux"; only Linux is recorded here.
- **No PTY, guard, approval, or Telegram transport exists yet.** `lan_app` and `telegram` report `blocked:
  not_implemented` after acknowledgement. `approval.*` and `guard.event` are schema-defined but unemitted.
- **CI was not run.** The recorded run is a `git clone --depth 1` of the pushed `main` on linux/amd64, executed by
  hand; there is no workflow file yet, so "clean checkout" means "fresh clone", not "CI runner". Adding
  `.github/workflows/m0.yml` (ubuntu-latest + windows-latest) is the next infrastructure step, and the Windows
  half of the acceptance is still unrecorded.

## Reproduce

```bash
git clone https://github.com/controltower127/controltower127
cd controltower127
scripts/verify_m0.sh        # needs Go >= 1.23 on PATH
```

Expected last line: `GATE m0 PASS 24/24  (discovery=3 tail=3 restart=ok loopback=ok readonly=ok schema=ok disclosure=3 redaction=ok)`.
