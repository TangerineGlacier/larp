# CORE-039: JSON-lines RPC server + larp-rpc binary (Fang)

Labels: `core`, `area:headless`, `sprint-5`, `must-have`, `points:5`

## Description

`rpc.Serve(ctx, in, out, opts)` and `cmd/larp-rpc` per ARCHITECTURE §3.10 and `docs/rpc.md`.

## Acceptance criteria

- [ ] `ready` line with `contractVersion` and capabilities
- [ ] Every command implemented; exactly one `response` per `id`
- [ ] `prompt` responds immediately with `runId`; events streamed as `event` lines
- [ ] Malformed JSON / unknown command → error response; server stays up
- [ ] stdout carries protocol only; logs (charm log) to stderr
- [ ] `larp-rpc --mock script.json --cwd dir`; Fang-rendered help and errors; `set_model` via provider registry
- [ ] Clean shutdown on `shutdown`, stdin EOF, SIGTERM/Ctrl-C (aborts active run)

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-038, CORE-028
- **Blocks:** CORE-040
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-039:`
