# Changelog

All notable changes are listed here. The project follows [Semantic Versioning](https://semver.org/); the JSON report schema and the evidence-record format are versioned separately and only ever extended within a version.

## [Unreleased]

### Added

- `aidoctor` / `aidoctor check`: nine checks covering network exposure, security advisories (with preconditions), silent context truncation, CPU spill, GGUF model provenance, plain-text API keys, MCP drift (trust on first use), runtimes that do not answer, and tool-call readiness (`--deep`).
- Runtime support: Ollama, llama.cpp (`llama-server`, `rpc-server`), LM Studio, vLLM, MLX and any OpenAI-compatible endpoint.
- MCP client support: Claude Desktop, Claude Code, Cursor, VS Code, Cline, Windsurf, Zed, Gemini CLI, LM Studio, OpenCode, Goose and Codex.
- `aidoctor fix` and `aidoctor undo` with backups, confirmation and rollback.
- `aidoctor report --for-issue` and `--confirm` (`evidence-record/v1`).
- `aidoctor mcp`: read-only MCP server.
- `aidoctor demo`: seeded-fault machine.
- Output as text, JSON (`aidoctor.report/v1`), HTML and SARIF 2.1.0.
- Built-in advisory snapshot (llama.cpp RPC and llama-server advisories through 2026-12-19, including CVE-2026-155920) and `aidoctor update`.
