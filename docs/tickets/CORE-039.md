# CORE-039: JSON-lines RPC server and larp-rpc bin

Labels: `core`, `area:headless`, `sprint-5`, `must-have`, `points:5`

## Description

Implement `runRpcServer({input, output, providerFactory, modelResolver?})` and the `larp-rpc` bin per ARCHITECTURE §3.10 and `docs/rpc.md`.

## Acceptance criteria

- [ ] Emits `ready` line on start with `contractVersion` and capabilities
- [ ] All commands in `RpcCommand` implemented; each gets exactly one `response` with matching `id`
- [ ] `prompt` responds immediately with `{runId}`; events streamed as `{type:"event"}` lines
- [ ] Malformed JSON / unknown command → error response, server stays up
- [ ] stdout carries protocol lines only; all logs to stderr
- [ ] `larp-rpc --mock <script.json> --cwd <dir>` works for UI development; `--provider-module <path>` loads a teammate provider exporting `createProvider()`
- [ ] Clean shutdown on `shutdown` command, stdin EOF, or SIGTERM (aborts active run first)

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-038, CORE-028
- **Blocks:** CORE-040
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-039:`
