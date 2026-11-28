# RPC conformance scenarios

Language-neutral scenarios for clients and servers of the L.A.R.P. JSON-lines RPC
(`docs/rpc.md`). The Go test `TestConformance` runs each one against the real `larp-rpc`
binary; a web-UI client can replay the same files against its own transport.

Each `<name>.jsonl` file is a list of steps, one JSON object per line:

| Step | Meaning |
|---|---|
| `{"send": {...}}` | Write this command line to the server. |
| `{"sendRaw": "..."}` | Write this exact text plus `\n` (malformed input, CRLF, …). |
| `{"expect": {...}}` | Read lines until a **response** whose fields include every field given here (partial match; nested objects match partially too). Events seen on the way are fine. |
| `{"until": {...}}` | Read lines until an **event** (any line that is not a `response`; events are written bare, as in pi) whose fields include every field given. |
| `{"ask": {...}, "answer": {...}}` | Read lines until a **question** (`extension_ui_request`) whose fields include every field in `ask`, then answer it: `answer` is sent as its `extension_ui_response`, with the question's `id` filled in. |
| `{"exit": true}` | The server process must exit with status 0 without further input. |

The server is started with `--mock <name>.script.json --memory --cwd <temp dir>`.
