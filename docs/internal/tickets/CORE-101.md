# CORE-101: Permission modes and rules

Labels: `core`, `area:permissions`, `sprint-16`, `must-have`, `points:5`

## Description

The deterministic layer under auto mode: modes, hard deny rules that always apply, allow rules, and "allow always" grants. PLAN D3 says the classifier is "never the only gate"; this is the gate around it.

## Acceptance criteria

- [x] Modes: `ask` (everything except reads asks), `auto` (the classifier decides, CORE-102), `off` (no asks); set by `permissions.mode` in settings, `--permission-mode`, and RPC `set_permission_mode`
- [x] Order for each tool call: hard deny, then session grants and allow rules, then the mode. Hard deny applies in every mode, `off` included
- [x] Built-in deny rules replace `examples/extensions/bashguard`'s list (it stays as an example of a custom rule); built-in allow rules cover `read`, `grep`, `find`, `ls` and read-only bash commands (from CORE-100)
- [x] User rules in `settings.json` (`permissions.allow`, `permissions.deny`) by tool and, for bash, command prefix per simple command; a compound command is allowed only when every part is
- [x] `allow_always` adds a session grant recorded as a `custom` entry (`larp.permission_grant`), so it survives resume; project settings can only add deny rules
- [x] Writes outside the working directory keep their current refusal, now expressed as a deny rule with an override
- [x] Default mode: `ask` until CORE-103's gate passes (then decide whether `auto` becomes the default)

## Design notes

- Interactive `larp` (the TUI, D-071) prompts with the approval dialog from CORE-099, so `ask` mode works there unchanged.
- Print mode (`larp -p`) has no Approver unless `--approve-tty` is given, so in `ask` mode anything that asks is blocked with a message to the model. Scripts that need the old behaviour pass `--permission-mode off` (and should run in a sandbox, as pi's `docs/security.md` advises). Record this behaviour change in `DECISIONS.md` and `CHANGELOG.md`.

- **As built:** `core/permission` (D-081), 96.9% covered (gate 90%). The layer is an extension passed before the decision layer, so a refused call never reaches the decision hooks. `permission.Load` builds it for both binaries from `settings.json`, `--permission-mode` and the project's `.larp/settings.json`. Rules are `tool` or `bash(prefix)`. The hard deny rules read `bashparse` (CORE-100) and are more exact than bashguard's regexes (`cd x && rm -rf .` asks; `cd / && rm -rf .` is refused), so the ticket's list of bashguard cases is run as a test with that one corrected. Auto mode asks until CORE-102 attaches the classifier through `permission.Options.Auto`. Two additive contract changes were needed: `ExtensionAPI.CustomEntries` (to read grants back on resume) and the RPC command `set_permission_mode`. The tools keep their own refusal of writes outside the working directory (D-012; it follows symlinks) as a backstop; `permissions.allowWritesOutsideCWD` lifts both. Interactive `larp` uses the CORE-099 dialog unchanged; that path is covered by the agent-level test with an approver and by the TUI tests of CORE-099, and was not run by hand in a terminal. The print-mode behaviour change is in D-081 and `CHANGELOG.md`.

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-098, CORE-100
- **Blocks:** CORE-102, CORE-104, CORE-120
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-071), `pi/` at `ab74d4624`, `core/examples/extensions/bashguard`, `pi/packages/coding-agent/docs/security.md`, `pi/packages/coding-agent/examples/extensions/protected-paths.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-101:`
