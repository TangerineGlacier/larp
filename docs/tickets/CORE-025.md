# CORE-025: bash tool: streaming updates, timeout, head+tail truncation, temp file, exit code

Labels: `core`, `area:tools`, `sprint-3`, `must-have`, `points:5`

## Description

Implements `bash` per ARCHITECTURE §6 on top of `ExecEnv.exec`.

## Acceptance criteria

- [ ] Streams `tool_execution_update{kind:output}`, coalesced to ≤ 20 updates/s per call
- [ ] `timeoutSec` default 120, max 600; invalid → validation error
- [ ] Output > 2000 lines or 50 KB → keep first 200 + last 1800 lines (byte-capped), note with omitted count and temp-file path containing full output
- [ ] Result text ends with `[exit code: N]`; non-zero exit → `isError: true` (decision: model sees failures as errors) with output
- [ ] Timeout → isError `Command timed out after Ns` + partial output; abort → `Command aborted` + partial output
- [ ] 1 M-line output test completes < 5 s and memory stays bounded (spills to temp file while streaming)
- [ ] `details`: `{exitCode, timedOut, aborted, truncated, fullOutputPath?, durationMs}`; concurrency `exclusive`

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-024, CORE-019, CORE-011
- **Blocks:** CORE-026
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-025:`
