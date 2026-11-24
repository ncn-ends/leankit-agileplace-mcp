# leankit-agileplace-mcp

Small stdio MCP server in Go that lets Claude Code read and act on LeanKit (Planview AgilePlace) boards. Full background, decisions and the Node reference implementation: `docs/context.md`.

## How to work in this repo

The user is writing this project themselves to learn Go. **Guide, don't write the code for them**: explain concepts, point to the next step, review what they wrote, and give small snippets only when asked or when they're stuck. Don't create or rewrite `main.go` wholesale unless explicitly asked.

## Constraints

- Single `main.go`, standard library only (`encoding/json`, `bufio`, `net/http`, `os`). No third-party deps.
- stdio transport: stdout carries only newline-delimited JSON-RPC 2.0; all logs go to stderr.
- Config via env: `LEANKIT_HOST`, `LEANKIT_TOKEN`. Never commit tokens or binaries.
- No destructive/admin tools (no deletes, no user management).
- Endpoint paths/bodies are unverified — test read-only tools first against a real board.

## Dev environment

NixOS: `nix develop` gives go, gopls, delve, jq.
