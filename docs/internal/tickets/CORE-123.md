# CORE-123: Bug-bash buffer (Sprint 20)

Labels: `core`, `area:testing`, `sprint-20`, `must-have`, `points:5`

## Description

Time for integration bugs from teammates and real use.

## Acceptance criteria

- [x] Every bug fixed has a regression test

## Details

- **Sprint:** 20 (MCP and Phase 3 close (PLAN D3))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-123:`

## Fixed (2026-11-25)

Each fix has a regression test; on Windows `go test ./...` now passes except `session`'s `TestPerformance`, a timing
budget this laptop misses (see `core/cmd/larp-bench/README.md`).

| Bug | Fix | Regression test |
|---|---|---|
| On Windows, `rm -rf /`, `chmod -R 777 /` and writes to `/dev/sd*` were asked about (or allowed in `off` mode) instead of refused: shell paths starting with `/` became `\…` | `bashparse.CleanPath`/`DirPath` keep POSIX paths (D-109) | `TestCleanPathKeepsPOSIXPaths`; `TestHardDeny*`, `TestPaths`, `TestTheClassifierIsToldWhatIsOutside` and others now pass on Windows |
| `TestAllowAlwaysGrantsADirectory` put Windows paths with backslashes into bash commands, where `\` is an escape | forward slashes in the commands | the test itself, on Windows |
| `decide/policy`'s unreadable-file case cannot happen on Windows (`chmod 0` only sets read-only) | skipped on Windows, as it is for root | the test itself |
| `cmd/larp`'s replay test ran the Microsoft Store's `python3` stand-in | Python must answer `--version` first | the test itself |
| CORE-117 broke two tests that used the tools hook as the example of an unimplemented hook | `TestHookWithoutImplementationIsReportedOnce` removes a builder; `TestDecisionLayerWiring` checks no warning | both tests |

End to end on this laptop: `larp -p` with `$LARP_HOME/mcp.json` naming a stdio MCP server and local Qwen3 8B searched with
`tool_search`, loaded `mcp__test__echo` and called it over MCP. A vague query ("MCP tool named test", limit 1) loaded the
wrong tool: every tool of a server shares the server's name terms, so they tie and the first wins, as in pi.
