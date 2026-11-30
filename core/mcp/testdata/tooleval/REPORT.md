# Tool selection eval (CORE-121)

Does the tool shortlist (CORE-117) keep the tools a task needs, and what does hiding tools save? The harness is
`core/mcp/tooleval_test.go`; the live run is `tooleval_live_test.go` (`-tags eval`). How to run it is at the top of that
file.

**Setup.** 32 tools: 16 served by an in-process MCP server through `core/mcp` (`mcp__work__*`) and 16 registered
directly. 10 tasks each need one tool (one task needs two, in order). A tool answers with a reference code only when
called with the right argument, and a task passes when the final answer quotes every code it needs, so a pass means the
right tools were called with the right arguments. Three setups:

- **all**: every tool declared from the first request;
- **search**: every tool deferred, found with `tool_search` (D-103);
- **shortlist**: every tool deferred, the decision layer's tools hook on (D-105), and `tool_search`.

## Run 1 (2026-11-25)

Agent `ollama/qwen3-8b-8k` (Qwen3 8B, 8k context, RTX 4060 laptop GPU); the tools hook asks the same model through a
`chat` backend. 30 runs, 14 minutes. Raw results: `run1-results.jsonl`.

| Setup | Pass rate | Recall | Tools in first request | Their tokens | Input tokens per run |
|---|--:|--:|--:|--:|--:|
| all | 9/10 | 1.00 | 32.0 | 1635 | 3701 |
| search | 3/10 | 0.35 | 1.0 | 153 | 733 |
| shortlist | **10/10** | **1.00** | 3.7 | 291 | **870** |

- **Recall.** The shortlist declared every tool a task needed, from the first request, in all 10 tasks (3 to 4 tools
  declared, `tool_search` included).
- **Tokens saved.** Against declaring all 32 tools, the shortlist sent 82% fewer tokens of tool declarations in the
  first request (291 against 1,635) and 76% fewer input tokens per run (870 against 3,701). Its classification calls are
  not counted in the input tokens; they ran on the same local model.
- **Pass rate.** The shortlist passed every task; declaring all tools failed one (translate: the model called the
  tool but did not quote the code). Tools behind `tool_search` alone failed 7 of 10, for three reasons:
  - the model never searched and answered from memory (email, calendar);
  - the search loaded the wrong tool, because BM25 matches words, not meaning: "rate limits" loaded `convert_currency`
    ("at today's rate"), "users table" loaded `list_tables`;
  - the model stopped after the search without calling what it found (issues, translate, invoice's second tool).

**Reading.** For a small local model, hiding tools behind a search tool is not enough: it rarely searches well. The
shortlist gets the saving of hidden tools without that loss, because the right tools are already declared when the model
first looks. The shortlist's own cost is one classification per user request (16 Bool questions here); with a hosted
decision backend that is a small, separate model call.

**Limits.** One model, 10 single-step tasks, one run each, so a difference of one task is noise. The tasks name their
tool's domain plainly; vaguer requests would test the shortlist harder. A bigger agent model may search better on its
own, which would narrow the gap between `search` and `shortlist`.
