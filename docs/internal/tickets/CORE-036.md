# CORE-036: JSONL session store: header, entries, append-only writer, crash-tolerant reader

Labels: `core`, `area:session`, `sprint-5`, `must-have`, `points:5`

## Description

`session.JSONL` and `session.Memory` per ARCHITECTURE §3.7.

## Acceptance criteria

- [ ] Layout `$LARP_HOME/sessions/<cwd-slug>/<rfc3339>_<id>.jsonl`; `LARP_HOME` default `~/.larp`
- [ ] One `Write` per entry line; appends serialized per session (mutex)
- [ ] Torn final line skipped and returned as a warning
- [ ] Unknown entry types preserved as `UnknownEntry` and ignored in context building
- [ ] `session.Memory` passes the same contract suite
- [ ] Benchmarks: 10k appends < 1 s; open 50 MB session < 2 s

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-007, CORE-017
- **Blocks:** CORE-037
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-036:`
