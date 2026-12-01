# MCP servers

larp can use the tools of [MCP](https://modelcontextprotocol.io) servers: local programs (stdio) and web endpoints
(streamable HTTP). Their tools are hidden from the model until it finds them with `tool_search`, and every call goes
through the permission layer ([permissions.md](permissions.md)). Design: D-103, D-104.

## Configuration

`$LARP_HOME/mcp.json` (default `~/.larp/mcp.json`), and a project's `.larp/mcp.json`. The shape is the one pi, Claude
Desktop and Cursor use, so entries can be copied between them:

```json
{
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"],
      "env": { "GITHUB_PERSONAL_ACCESS_TOKEN": "${GITHUB_TOKEN}" }
    },
    "docs": {
      "url": "https://example.com/mcp",
      "headers": { "Authorization": "Bearer ${DOCS_TOKEN}" },
      "timeout": 30
    }
  }
}
```

| Field | Meaning |
|---|---|
| `command`, `args`, `env`, `cwd` | a stdio server: the program and its arguments, extra environment variables, its directory (relative to the project) |
| `url`, `headers` | a streamable HTTP server and headers sent with every request |
| `enabled` | `false` keeps the entry without starting it |
| `description` | what the server offers |
| `timeout` | seconds one request may take (default 60) |
| `exposure` | `deferred` (default: found through `tool_search`), `direct` (declared like a built-in tool) or `hidden` (not used) |

`${NAME}` in `env` and `headers` values is replaced by the environment variable `NAME`. Server names are letters, digits,
`_` and `-`; a tool `list_issues` of server `github` is called `mcp__github__list_issues`, which is also the name to use in
permission rules (`"allow": ["mcp__github__list_issues"]`).

A project entry with the name of a global server and only `enabled` or `exposure` changes that server for the project,
for example `{ "mcpServers": { "github": { "enabled": false } } }`.

## Project servers

A project's `.larp/mcp.json` starts programs the repository chose, so larp asks before starting them: in the TUI's
approval dialog when the session's first request is sent, or on the terminal with `larp -p --approve-tty`. "Always" is
remembered in `$LARP_HOME/mcp-trust.json` until the file changes. Where no one can be asked (`larp -p` without
`--approve-tty`, `larp-rpc`), project servers are not started.

## When something goes wrong

Problems with the files and servers that fail to start are logged (`larp -v` shows them) and never stop larp. A tool call
whose server dies or does not answer within `timeout` returns an error to the model; the next call starts the server
again. Servers stop when the session ends.

Not supported yet: OAuth sign-in, MCP resources, `toolExposure`.
