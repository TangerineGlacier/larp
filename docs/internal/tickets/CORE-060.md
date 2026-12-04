# CORE-060: System messages in the transcript (replaces SystemPart)

Labels: `core`, `area:prompt`, `sprint-8`, `must-have`, `points:5`

## Description

Adopt pi's `SystemMessage{content, sections, toolsAdded, toolsRemoved, timestamp}` (D-054). The system prompt and tool set live in the conversation, and changes are appended where they happen instead of rewriting the prefix.

## Acceptance criteria

- [x] `Request.System` and `SystemPart` removed; the leading system message carries the base prompt, sections and `toolsAdded`
- [x] Sections are keyed by the old part IDs (`base`, `tools`, `agents:<path>`, `env`, `ext:<name>`); `PromptContributor` returns sections
- [x] When tools or sections change between turns, an update system message is appended (section replace, `null` removes, `toolsAdded`/`toolsRemoved`); earlier request bytes stay identical (stable-prefix test)
- [x] `Request.Tools` is derived from the transcript, as pi's `utils/transcript.ts` does
- [x] Per-section cache hints as a larp extra (`sectionCacheHints`, optional map)
- [x] System messages are persisted in the session, so a resumed session knows what the model saw
- [x] contracts.md tells providers without native support how to collapse updates into the leading message

## Status (2026-11-12, uncommitted)

Done. Design, as built:

- **Types** (`contract/system.go`): `SystemMessage{Timestamp, Content, Sections, ToolsAdded, ToolsRemoved, Cache}`, `Section{Name, Text, Remove, Cache}`,
  `ToolReference`. JSON is pi's; `sections` is an order-preserving object (own codec; `null` is a removal), larp's `sectionCacheHints`
  carries per-section hints. `ToolSpec`'s JSON schema key is now `parameters` (pi's `Tool`).
- **Replay** (`contract/transcript.go`, ported from pi's `transcript.ts`/`text.ts`): `CurrentTools`, `CurrentSystemMessage`, `SystemMessage.Text/UpdateText`,
  `InitialSystemMessage`, `WithoutInitialSystemMessage`, `CollapseSystemMessages`, `SectionPatch`, `ToolChanges`, and the `Request.Tools()` /
  `Request.SystemPrompt()` methods that replace the removed fields.
- **Engine**: `Agent.syncSystem` runs at the start of every turn, before that turn's input. It diffs the replayed transcript against the wanted
  sections (`SystemBuilder`/`Options.System` plus extension contributions) and the registry's tools, and appends one patch only if something differs.
  It is written to the session but is not a message event. `Agent.Messages()` and `State().MessageCount` count the conversation only.
- **Compaction**: compactors still see only the conversation. The engine replays the system messages up to the cut into one (stored on the
  `CompactionEntry` as `systemMessage`, and rebuilt from the dropped entries when absent), so the prompt and tools survive compaction and resume.
- **Tests**: stable-prefix property across a changed section, an added tool and a removed tool; declare-once; resume without re-declaring and
  patching a change made while the session was closed; compaction keeps the system message and the session rebuilds it; JSONL round trip.

Notes for later tickets:
- A patch lands after the previous turn's tool results and before the next assistant reply. Providers that need system content in a particular
  place (Anthropic: tool changes as blocks of the next user turn) decide that themselves (CORE-080).
- `AssistantMessage.API` is still empty until `ModelInfo.API` exists (CORE-061).
- `docs/ARCHITECTURE.md` was corrected where it described the old `SystemPart`; its full sweep is still part of CORE-071.

## Details

- **Sprint:** 8 (Unblock and pi message shapes)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-058
- **Blocks:** CORE-069, CORE-080, CORE-086
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-060:`
