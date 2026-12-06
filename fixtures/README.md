# Fixtures — byte-faithful shape, synthetic content

These are **not captured logs**. Each file is written by hand to the shape documented in
`docs/REFERENCE_ANALYSIS.md` (Claude §3.1, Codex §3.2, Antigravity CLI §3.4) and cross-checked against public
adapter documentation for the Antigravity CLI layout (`~/.gemini/antigravity-cli/brain/<id>/.system_generated/logs/transcript.jsonl`
plus `history.jsonl`). That makes every claim they support **E1 for the format** and only as good as those sources
until a real capture replaces them.

Rules for this folder:

- **No real path, name, prompt or token.** Working directories are `/work/shop`, `/work/api`, `/work/web`;
  session ids are synthetic; the "secret" `sk-gateFAKE…` is fabricated so the redaction test has something to find.
- **Replace, do not extend.** When a real capture is available, the file is replaced and its provenance (CLI
  version, date, what was redacted) is written here. Adding fields to a synthetic file teaches nothing.
- The gate (`scripts/verify_m0.sh`) asserts this tree's checksum is unchanged after a run, and it makes the files
  read-only before the second pass, so a passing gate is also evidence that observation never writes.

| File | Agent | Expected reduction |
| --- | --- | --- |
| `claude/projects/-work-shop/gate-session.jsonl` | Claude Code | `working` / `editing`; title `fix login redirect`; measured tokens; an output line carrying a fake secret |
| `codex/sessions/…/rollout-gate.jsonl` | Codex | `done` / `turn complete`, cwd `/work/api` |
| `agy/antigravity-cli/brain/<uuid>/…/transcript.jsonl` | Antigravity CLI | `working` / `reading`, cwd `/work/web` from `history.jsonl` |
