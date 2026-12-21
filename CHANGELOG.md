# Changelog

All notable changes are listed here. The project follows [Semantic Versioning](https://semver.org/); the JSON report schema and the evidence-record format are versioned separately and only ever extended within a version.

## [Unreleased]

### Added

- `fineprint` / `fineprint check`: checks covering network exposure, security advisories (with preconditions), silent context truncation, CPU spill, memory fit, GPU drivers, GGUF model provenance, duplicate model files, plain-text API keys, MCP drift (trust on first use), runtimes that do not answer, and tool-call readiness (`--deep`).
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
- Memory-fit estimate (`fit-01`): says before you load a model whether it fits, from the file size, the per-layer context cache and the memory available. `--context N` sets the context length.
- GPU driver check: an NVIDIA driver too old for CUDA 12 (`drv-01`), or an NVIDIA GPU with no working driver on Linux (`drv-02`).
- Duplicate model files across apps, and total disk use (`disk-01`).
- Chat models with no embedded chat template (`prov-05`).
- Ollama's context setting is read when no model is loaded (`trunc-03`), and LM Studio's loaded context is checked.
- CPU spill from llama-server flags, and from Ollama's log when no model is loaded (`spill-02`).
- Exposure check for KoboldCpp, llamafile, LocalAI, GPT4All, Jan, SGLang, text-generation-inference, text-generation-webui, TabbyAPI and mistral.rs.
- Seven Ollama advisories in the built-in snapshot. An advisory known under several IDs (CVE, GHSA, GO) is reported once.
- Fixes for Ollama running as a systemd user service, without administrator rights.
- `fineprint fix` shows the lines a file change adds and removes.
- `--router`: reads your router's UPnP port forwards and reports one that sends an internet port to a local AI server on this computer (`exposure-04`).

### Changed

- Systemd drop-ins are named `zz-fineprint-*.conf`, so that they apply after the `override.conf` written by `systemctl edit`.
- `fineprint undo` refuses to run if a configuration file was edited after the fix, or if the backup is damaged.
- Fixes never write through a symbolic link. A linked shell history file is changed in place and the link is kept.

### Security

- Control characters and text-direction overrides are removed from model names, chat templates, MCP configs and server replies before they are shown.
