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

## Measuring memory

`larptest.PeakHeap(fn)` samples the live heap every 5 ms while `fn` runs. It can miss short spikes between
samples, so budgets are set well above the measured values. For a profile, run a test with
`-memprofile mem.out` or `-cpuprofile cpu.out` and open it with `go tool pprof`.
