# Open questions (things the code does not answer yet)

The PRD's §0 rule asks for ambiguity to be recorded here rather than resolved silently in code. Each entry names
what is unknown, how the code behaves today, and the cheapest way to settle it.

| # | Question | Behaviour today | How to settle |
| --- | --- | --- | --- |
| O1 | Are the `agy` transcript step fields (`step_type`, `content`, `tool_calls[].name`) stable across CLI versions? | The reducer accepts `step_type`/`type`/`kind`, `content` as a string or `{"text":…}`, and `tool_calls[].{name,args}` or `{function:{name,arguments}}`. Fixture is synthetic (E1). | Capture one real `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`, replace the fixture, record the CLI version in `fixtures/README.md`. |
| O2 | Does every `agy` version write `history.jsonl` with `workspace` and `conversationId`? | If not, cwd is empty and the UI shows "unknown folder"; no SQLite reader is used. | Check an older/newer CLI; if a version lacks it, decide whether the SQLite sidecar returns (it costs a dependency). |
| O3 | How many forum topics may one group hold, and what does the Bot API error look like at the cap? | Not implemented (M1). The plan says report `topic_limit_reached` rather than merge projects. | Read the current `core.telegram.org` limits at M1 start; add a fixture for the error body. |
| O4 | Does `transcript.jsonl` compaction ever rewrite *older* lines in place (not just truncate the tail)? | The tail resets on shrink and on inode change, so a rewrite that keeps the size or grows would be read as new lines. | Observe a real session across a compaction; if in-place rewrites happen, add a content-hash checkpoint to the tail. |
| O5 | Which default branch/protected-branch rule should `git push --force` use for the danger list? | The pattern is documented (F-405) but not implemented until M1. | At M1, use `git symbolic-ref refs/remotes/origin/HEAD`; record the fallback when it is unavailable. |
| O6 | `state/bus.jsonl` grows for the life of the installation: every frame is appended so a restart can replay. | The ring in memory is bounded (2,048 frames), but the file is not; a bridge left running for weeks will have a large file (it is redacted, so not a secret-leak risk). | M1: rotate at ~64 MB keeping the last 8 MB on whole-line boundaries, and test that a rotation does not lose the newest frame. Until then `rm state/bus.jsonl` while the bridge is stopped is a safe reset (it only drops replay history). |
