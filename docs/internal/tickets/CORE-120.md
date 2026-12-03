# CORE-120: MCP client

Labels: `core`, `area:tools`, `sprint-20`, `must-have`, `points:5`

## Description

PLAN D3: list and call MCP tools with the official Go MCP SDK; register them as deferred tools.

## Acceptance criteria

- [x] Servers from `$LARP_HOME/mcp.json` (not `settings.json`, see D-104) and `.larp/mcp.json` (stdio and streamable HTTP); project servers need the user's approval once (a project-trust rule, as pi's `.pi/mcp.json`)
- [x] Tools registered with `ExposureDeferred` under `mcp__<server>__<tool>`; found through `tool_search`
- [x] Every MCP call goes through the permission hook (CORE-101/102)
- [x] Server crash or timeout is a tool error, not a run failure; servers stop when the agent closes
- [x] Tests against an in-process MCP server

## Design notes

- New dependency `github.com/modelcontextprotocol/go-sdk` (needs Go 1.25+, fine): record in `DECISIONS.md`.

## Details

- **Sprint:** 20 (MCP and Phase 3 close (PLAN D3))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-116, CORE-101, CORE-102
- **Blocks:** CORE-121
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/core/mcp-servers.ts`, `pi/packages/mcp`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-120:`
