# CORE-036: JSONL session store: header, entries, append-only writer, crash-tolerant reader

Labels: `core`, `area:session`, `sprint-5`, `must-have`, `points:5`

## Description

Implement `JsonlSessionStore` and `InMemorySessionStore` per ARCHITECTURE §3.7.

## Acceptance criteria

- [ ] File layout `$LARP_HOME/sessions/<cwd-slug>/<iso>_<id>.jsonl`; `LARP_HOME` default `~/.larp`
- [ ] Each append is a single write of one full line; writes serialized per session
- [ ] Reader skips a torn final line and reports it via a returned warning, never throws
- [ ] Unknown entry types preserved on read (forward compatibility) and ignored in context building
- [ ] `InMemorySessionStore` passes the same contract test suite
- [ ] Benchmarks: appending 10k entries < 1 s; opening a 50 MB session < 2 s

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-007, CORE-017
- **Blocks:** CORE-037
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-036:`
