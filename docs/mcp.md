# Fineprint and MCP

Fineprint relates to the Model Context Protocol in two ways: it checks your MCP client configs, and it can run as an MCP server so agent apps can ask it about the machine.

## Checking MCP configs

Fineprint reads the MCP configuration of these clients (paths shown for Linux; macOS and Windows use their usual application folders):

| Client | File |
|---|---|
| Claude Desktop | `~/.config/Claude/claude_desktop_config.json` |
| Claude Code | `~/.claude.json` (global and per-project servers) |
| Cursor | `~/.cursor/mcp.json` |
| VS Code | `<Code user folder>/mcp.json` and `settings.json` (`mcp.servers`) |
| Cline | VS Code global storage, `cline_mcp_settings.json` |
| Windsurf | `~/.codeium/windsurf/mcp_config.json` |
| Zed | `~/.config/zed/settings.json` (`context_servers`) |
| Gemini CLI | `~/.gemini/settings.json` |
| LM Studio | `~/.lmstudio/mcp.json` |
| OpenCode | `~/.config/opencode/opencode.json` (`mcp`) |
| Goose | `~/.config/goose/config.yaml` (`extensions`) |
| Codex | `~/.codex/config.toml` (`[mcp_servers.*]`) |

Comments and trailing commas (JSONC) are accepted. A file that does not parse is reported as *not checked*, never skipped silently.

### Trust on first use

The first time Fineprint sees a server it records a fingerprint of its transport, command, arguments, URL and the **names** of its environment variables and headers. On later runs a different fingerprint is reported as `mcp-01`. Secret values are not part of the fingerprint, so rotating a key does not raise a finding.

With `--mcp-tools`, Fineprint also lists each server's tools (after asking, because listing a stdio server's tools means starting it) and pins each tool's name, description and input schema. A changed or added tool is reported as `mcp-02`; a description that addresses the model (hidden "important" tags, "ignore previous instructions", requests to read SSH keys) as `mcp-03`.

When the change is yours: `fineprint fix mcp-01` for the servers in the report, or `fineprint pins accept` for all (add `--mcp-tools` to re-pin tools). `fineprint pins list` shows what is pinned.

The approach follows Trail of Bits' mcp-context-protector, applied across every client config at once.

## Running Fineprint as an MCP server

```json
{ "mcpServers": { "fineprint": { "command": "fineprint", "args": ["mcp"] } } }
```

| Tool | Input | Output |
|---|---|---|
| `run_checks` | none | The text report, plus the JSON report as structured content |
| `explain` | `{ "id": "trunc-01" }` | The plain explanation of one finding |

Both are annotated read-only. In server mode Fineprint never applies fixes, never runs deep checks, never lists MCP tools (which would start other servers) and never uses the network. The first-run consent line is not shown; adding the server to your client is the consent.
