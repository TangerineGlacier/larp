# CORE-099: Approvals over RPC, in the CLI, in teabridge and in the TUI

Labels: `core`, `area:permissions`, `sprint-15`, `must-have`, `points:3`

## Description

Every host can answer an Ask. RPC uses pi's existing extension UI messages, so pi-compatible clients work unchanged.

## Acceptance criteria

- [x] RPC: an Ask becomes pi's `extension_ui_request` with `method: "select"` (allow once, allow always, deny) or `"confirm"`, with `timeout`; the client answers with `extension_ui_response` (`value`, `confirmed` or `cancelled`)
- [x] `larp-rpc` documents it in `docs/rpc.md`; a client that never answers hits the timeout
- [x] `larp -p`: no Approver unless `--approve-tty` is given. It asks on the controlling terminal (`/dev/tty`, `CONIN$` on Windows), never stdin, because `-p` reads piped stdin as the message. With no terminal the flag is an error
- [x] `teabridge`: an `ApprovalRequestMsg` with a reply function
- [x] Interactive `larp` (`core/cmd/larp/tui.go`, D-071) answers asks with a dialog: allow once, allow always, deny (with an optional message to the model). It shows the tool, its arguments and the tier; `esc` denies; abort while it is open cancels the ask. The TUI registers itself with `Agent.SetApprover` (CORE-098) when it starts. Built with the TUI teammate, who owns `tui.go`
- [x] RPC conformance tests for select, confirm, cancel and timeout; TUI tests for each dialog answer and for abort while the dialog is open

## Design notes

- **As built:** RPC in `core/rpc/approval.go` (select when "allow always" is offered, else confirm; `--approval-timeout`, default five minutes; larp extras `toolCallId`, `toolName`, `args`, `tier`, `rule` in the request and `message`, `rule` in the response; `docs/rpc.md`), `larp -p --approve-tty` in `core/cmd/larp/approve_tty.go` (`/dev/tty` or `CONIN$`/`CONOUT$`; an error with no terminal, and without `-p`), `teabridge.Approver` with `ApprovalRequestMsg` and `ApprovalEndedMsg`, and the TUI dialog in `core/cmd/larp/tui_approval.go` (`y`, `a`, `n`/`esc`, arrows and `enter`; choosing Deny opens a note field; abort cancels it; the TUI registers with `Agent.SetApprover` in `runTUI`). The TUI teammate owns `tui.go`; the change there is small (fields, three `Update` cases, `View`, `layout`) and the dialog lives in its own file. `ctrl+c` quits and aborts as before; there is no separate key for aborting the run while the dialog is open.

## Details

- **Sprint:** 15 (Shadow mode and the approval contract)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-098
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-071), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/modes/rpc/rpc-types.ts` (lines ~250-300)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-099:`
