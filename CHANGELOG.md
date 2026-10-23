# Changelog

Changes to the L.A.R.P. core engine (`core/`). Contract changes (the `contract` package, events, RPC, session
format) are listed separately in [CONTRACTS_CHANGELOG.md](CONTRACTS_CHANGELOG.md).

## core/v1.0.0-rc.1 (2026-10-23)

The first release candidate. Contract version `1.0.0`.

### Engine

- **Agent loop:** streaming turns with parallel tool execution (shared, keyed and exclusive scheduling), abort at
  every stage with every tool call answered, steering and follow-up queues, max-turn limits, and usage accounting.
- **Built-in tools:** `read`, `write`, `edit` (exact replacement with byte-preserving output and "did you mean" hints),
  `bash` (streamed output, process-tree kill, bounded memory), `grep` and `find` (ripgrep with an equivalent Go
  fallback, `.gitignore`-aware), and `ls`. Stale-write protection through a SHA-256 file tracker; writes outside the
  working directory are refused by default.
- **Sessions:** append-only JSONL with resume, branching, forking and listing, plus an in-memory store.
- **Context:** token estimation; automatic, overflow-triggered and manual compaction with a deterministic digest or
  an LLM summary (with digest fallback), keeping full history on disk; a system prompt built from base instructions,
  tool notes, `AGENTS.md` files and the environment, rebuilt only when an input changes.
- **Extensions:** compiled-in extensions can add or replace tools, block or rewrite tool calls, override results,
  transform provider requests and contribute to the system prompt, with fail-safe isolation. Examples: `bashguard`
  and `cachebreak`.
- **Integration:** a typed event stream (20 event types) with ordering guarantees, a Bubble Tea adapter
  (`teabridge`), a headless `RunTask` for benchmarks, and a JSON-lines RPC server (`larp-rpc`) with a
  language-neutral conformance suite.
- **Testing kit:** `larptest.MockProvider` (scripted streams, pauses, request recording), event-order and
  conversation-consistency checkers, fixture streams, leak detection and `PeakHeap`.

### Quality

- Tests run with `-race` on Linux and macOS (Windows in CI once it runs); coverage is 91.5% overall with per-package gates, and every
  un-gated package has a written reason. Architecture rules (layering, no `any` in exported APIs, skips need a
  reason) are tests.
- Performance budgets are measured and enforced (docs/perf.md).
- `govulncheck` is clean; the minimum Go version is 1.26.10.

### Known limitations

- Windows support is built and vetted but its tests run only in CI, which has not run yet (no remote).
- The token estimate (four bytes per token) undercounts by 5–22% against OpenAI's tiktoken tokenizers, within
  the ±25% target; it has not been checked against Claude's tokenizer (D-052).
- The module path `github.com/sreevatsansridhar/larp/core` is a placeholder until confirmed (D-002).
