# CORE-090: Credential store and /login, /logout

Labels: `core`, `area:auth`, `sprint-14`, `must-have`, `points:3`

## Description

Store provider API keys in `$LARP_HOME/auth.json` in pi's shape, used ahead of environment variables by both binaries (D-072).

## Acceptance criteria

- [x] `{"<provider>": {"type": "api_key", "key": "…"}}`, 0600, atomic replace, re-read before every write; other entry types (pi's `oauth`) kept verbatim
- [x] A stored key wins over the environment variable and is used from the next request (no restart)
- [x] `/login [provider]` (provider list, masked key prompt), `/logout <provider>`; `larp-rpc` reads the same file
- [x] Provider status (stored, env, local, none) shown in `/login` and the model picker

## Status (2026-11-21)

Done (2026-11-21). `core/auth` (85.2%), `app.UseCredentials`, `app.Source`; TUI `TestTUIModelPickerAndLogin`; verified live: `/login openrouter` then a run with the key only in `auth.json`. OAuth was considered and dropped: Anthropic does not allow third-party tools to use Claude subscription logins (see the Sprint 14 review).

## Details

- **Sprint:** 14 (TUI on app.Runtime: models, keys and approvals)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** CORE-091
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-090:`
