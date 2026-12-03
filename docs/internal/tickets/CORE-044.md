# CORE-044: System prompt builder + AGENTS.md discovery

Labels: `core`, `area:context`, `sprint-6`, `must-have`, `points:3`

## Description

`prompt.Build` per ARCHITECTURE §3.9.

## Acceptance criteria

- [ ] Loads `$LARP_HOME/AGENTS.md`, then `AGENTS.md` from repo root (nearest `.git` dir or file) down to CWD; no repo → CWD only
- [ ] One `SystemPart` per file (`agents:<path>`); > 64 KB truncated with a note
- [ ] Byte-identical output for identical inputs (caching stability test)
- [ ] `Options.Base` replaces base; `Options.Builder` replaces everything
- [ ] Rebuilt only when tools or context files change

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-011
- **Blocks:** CORE-045, CORE-055
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-044:`
