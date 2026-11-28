# L.A.R.P. core performance

Measured on 2026-10-23 on an Apple M4 (macOS, Go 1.26.0, without `-race` unless noted). Every number comes from a
test or benchmark in the repository, so it can be re-measured with the command shown. Budgets marked "enforced"
fail the test suite when missed (timing budgets are not checked under `-race` or `-short`).

| What | Budget | Measured | Command |
|---|---|---|---|
| `read` 20 lines near the end of a 100 MB file | < 1 s, file not held in memory | 90 ms, 3 MB peak heap (485 ms with `-race`) | `go test ./tool/builtin -run TestReadNearEndOf100MBFile -v` (enforced) |
| Event bus, 3 subscribers (callback, channel, run stream) | ≥ 50k events/s | ≈ 6.1M events/s, 162 ns and 2 allocations per event | `go test ./event -bench BenchmarkBus -run '^$'`; budget: `-run TestBusThroughput` (enforced) |
| `bash` printing 1,000,000 lines | < 200 MB memory, < 5 s | 14 MB peak heap, 0.19 s | `go test ./tool/builtin -run TestBashMillionLines -v` (enforced) |
| 10,000 session appends (JSONL, one write per entry) | < 1 s | 0.23 s | `go test ./session -run TestPerformance -v` (enforced) |
| Open a ~50 MB session (20,000 entries) | < 2 s | 0.77 s | same test (enforced) |
| 10,000 events over RPC across a process boundary | completes, in order | 0.85 s including build and startup | `go test ./rpc -run TestConformanceTenThousandDeltas -v` |
| TUI: a streaming frame in a 2,000-message session (2026-11-25, Apple M4, Go 1.27.4) | < 25 ms | 1.2 ms (was 176 ms) | `go test ./cmd/larp/internal/tui -bench BenchmarkStreamFrame -run '^$'`; budget: `-run TestLongSessionBudget` (enforced) |
| TUI: a wheel step through the same session | < 5 ms | 0.4 ms | `-bench BenchmarkWheel`; budget: `-run TestLongSessionBudget` (enforced) |
| TUI: resizing the same session | interactive while dragging | 0.1 ms per resize event; one full re-render (about 0.8 s) once the window has kept its size for 80 ms | `-bench BenchmarkResize` |
| Edit "not found" hint on a 10,000-line file | interactive | 9.9 ms | `go test ./internal/textedit -bench BenchmarkHint10kLines -run '^$'` |

## How the budgets are met

- **`read` streams.** It reads through a 64 KB buffer, keeps only the requested window (at most 2,000 lines or
  50 KB), counts the remaining lines for the "lines X–Y of Z" note, and hashes the file on the way for stale-write
  protection. Memory does not depend on the file size.
- **`bash` output is bounded.** Up to 256 KB is kept whole. Beyond that, output streams to a temporary file and
  only a 64 KB head and a rolling 64 KB tail stay in memory. The model sees the head and tail plus the path of the
  full output.
- **Events are delivered without copying.** The bus stamps each event once and hands the same value to every
  subscriber. Streams buffer without limit so a slow consumer never blocks the agent; their memory grows with the
  backlog instead.
- **Sessions decode in one pass** into wide structs, with the typed decoders as a fallback for precise errors
  (Sprint 5 review).

- **The TUI's transcript costs its visible lines (TUI-015).** Finished blocks render once per width and keep their
  lines; the transcript view (`scroller.go`) only slices the visible ones. bubbles' viewport measured the width of
  every line whenever its content was set and, with soft wrap, again on every scroll check: 176 ms a frame with 2,000
  messages. The streaming reply is rendered as markdown at most every 50 ms; a resize of a session over 300 blocks
  re-renders once the window settles (the visible lines are clipped meanwhile). Re-rendering every message for a new
  width is the remaining cost.

## Measuring memory

`larptest.PeakHeap(fn)` samples the live heap every 5 ms while `fn` runs. It can miss short spikes between
samples, so budgets are set well above the measured values. For a profile, run a test with
`-memprofile mem.out` or `-cpuprofile cpu.out` and open it with `go tool pprof`.
