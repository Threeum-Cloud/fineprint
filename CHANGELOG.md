# Changelog

All notable changes are listed here. The project follows [Semantic Versioning](https://semver.org/); the JSON report schema and the evidence-record format are versioned separately and only ever extended within a version.

## [Unreleased]

### Added

- New checks: any website can use your runtime (`web-01`), a model in Ollama's list runs in the cloud (`cloud-01`), Ollama saves prompts to disk (`log-01`), and other users of the computer can open a file with your keys (`secret-04`). All four have an automatic fix.
- Automatic fixes for a model that spills to the CPU (`spill-01`), duplicate model files (`disk-01`, stored once with every name kept) and a changed MCP server (`mcp-01`).
- Fixes for context and GPU memory use the model's real numbers, and never suggest a context that does not fit.
- After a fix, Fineprint checks again and reports *solved*, *after a restart* or *still there*.
- "Do this first" at the top of long reports, and the exact command for fixes you make yourself, with keys masked.
- `fineprint ignore` hides a finding, and reports say what is new and what is gone since the last check.
- `fineprint undo --all`, and `fineprint forget --keys` to delete backups that hold old keys.
- `--format json` for `fix`, `undo` and `explain` (`fineprint.fix/v1`, `fineprint.undo/v1`, `fineprint.backups/v1`, `fineprint.explain/v1`).
- `fineprint demo --fix`: finds, fixes and undoes ten planted faults on the pretend computer.
- "Did you mean" for finding IDs with a typing error.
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
- Keys in the saved Terminal sessions on macOS (`~/.zsh_sessions`), which keep a copy of the shell history.

- A logo, brand rules ([docs/brand](docs/brand/README.md)) and animations of real output. They stand still for people who ask for less motion.
- `THIRD_PARTY_LICENSES.txt` with the license of every part, in each download.

### Changed

- The HTML report has a new design with dark mode, explanations in place and commands to copy. It still has no scripts.
- `fineprint fix --all` leaves out fixes that only you can decide: turning off cloud models, and accepting a changed MCP server.
- `fineprint fix` without a terminal lists the fixes instead of asking.
- One Ollama setting per systemd drop-in file, so that two fixes never overwrite each other.
- A key in `~/.env` needs attention. It is no longer Risky by itself.
- Systemd drop-ins are named `zz-fineprint-*.conf`, so that they apply after the `override.conf` written by `systemctl edit`.
- `fineprint undo` refuses to run if a file or setting was changed after the fix, or if the backup is damaged. Undoing the history fix keeps the commands typed since.
- With `sudo`, Fineprint uses the folders of the person who typed the command, and files keep their owner.
- Fixes never write through a symbolic link. A linked shell history file is changed in place and the link is kept.

### Fixed

- `install.sh` accepts our own Sigstore signature. It compared the name in small letters, so it stopped for everybody who has `cosign`.
- `install.sh` runs nothing if the download stops halfway, and says what to do if it cannot write to the folder.
- `install.ps1` works with the older TLS settings of Windows PowerShell 5.1, keeps `%VARIABLES%` in your PATH, and does not change settings in your session.

### Security

- Private keys in shell history are removed whole, not only their first line.
- Control characters and text-direction overrides are removed from model names, chat templates, MCP configs and server replies before they are shown.
