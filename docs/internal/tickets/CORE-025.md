# CORE-025: bash tool: streaming updates, timeout, head+tail truncation, temp file, exit code

Labels: `core`, `area:tools`, `sprint-3`, `must-have`, `points:5`

## Description

Implements `bash` per ARCHITECTURE §6 on top of `ExecEnv.Exec`.

## Acceptance criteria

- [ ] Streams `ToolUpdate{Kind: output}` coalesced to ≤ 20/s per call
- [ ] `timeoutSec` default 120, max 600
- [ ] > 2000 lines or 50 KB → first 200 + last 1800 lines (byte-capped) + note with omitted count and temp-file path holding full output
- [ ] Result ends with `[exit code: N]`; non-zero → `IsError` (D-015)
- [ ] Timeout / abort → `IsError` with partial output
- [ ] 1M-line output test: < 5 s, bounded memory (spills to temp file while streaming)
- [ ] `Details`: `{exitCode,timedOut,aborted,truncated,fullOutputPath,durationMs}`; concurrency `exclusive`

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-024, CORE-019, CORE-011
- **Blocks:** CORE-026
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-025:`
