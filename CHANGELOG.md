# Changelog

All notable changes are listed here. The project follows [Semantic Versioning](https://semver.org/); the JSON report schema and the evidence-record format are versioned separately and only ever extended within a version.

## [Unreleased]

### Added

- `fineprint` / `fineprint check`: nine checks covering network exposure, security advisories (with preconditions), silent context truncation, CPU spill, GGUF model provenance, plain-text API keys, MCP drift (trust on first use), runtimes that do not answer, and tool-call readiness (`--deep`).
- Runtime support: Ollama, llama.cpp (`llama-server`, `rpc-server`), LM Studio, vLLM, MLX and any OpenAI-compatible endpoint.
- MCP client support: Claude Desktop, Claude Code, Cursor, VS Code, Cline, Windsurf, Zed, Gemini CLI, LM Studio, OpenCode, Goose and Codex.
- `fineprint fix` and `fineprint undo` with backups, confirmation and rollback.
- `fineprint report --for-issue` and `--confirm` (`evidence-record/v1`).
- `fineprint mcp`: read-only MCP server.
- `fineprint demo`: seeded-fault machine.
- Output as text, JSON (`fineprint.report/v1`), HTML and SARIF 2.1.0.
- Built-in advisory snapshot (llama.cpp RPC and llama-server advisories through 2026-12-19, including CVE-2026-155920) and `fineprint update`.
- `fineprint update` also pulls OSV advisories for Ollama, vLLM and mlx-lm and merges them with the built-in snapshot (`--no-osv` to skip).
- Check packs (`fineprint.pack/v1`): declarative YAML checks with seeded-fault fixtures, `fineprint pack list`, `fineprint pack test` and `--pack DIR`; a built-in `runtime-config` pack for vLLM tool calling and request length.
- `--router`: reads your router's UPnP port forwards and reports one that sends an internet port to a local AI server on this computer (`exposure-04`).
