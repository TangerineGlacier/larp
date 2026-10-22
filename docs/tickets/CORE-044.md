# CORE-044: System prompt builder + AGENTS.md discovery

Labels: `core`, `area:context`, `sprint-6`, `must-have`, `points:3`

## Description

Implement `buildSystemPrompt` per ARCHITECTURE §3.9: base + tool guide + context files + env + extension parts, in a stable order, overridable.

## Acceptance criteria

- [ ] Loads `$LARP_HOME/AGENTS.md`, then `AGENTS.md` from repo root (nearest `.git` dir or file) down to cwd; no repo → cwd only
- [ ] Each file a separate `SystemPromptPart` with id `agents:<path>`; files > 64 KB truncated with a note
- [ ] Output byte-identical across two calls with the same inputs (caching stability test)
- [ ] `AgentOptions.systemPrompt` accepts a string (replaces base) or a builder (replaces everything)
- [ ] Prompt rebuilt only when tools or context files change (registry `onChange`, mtime check at run start)

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-011
- **Blocks:** CORE-045, CORE-055
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-044:`
