<h1 align="center">Fineprint</h1>

<p align="center">
  <strong>Reads the fine print of your local AI setup: one command finds what is quietly wrong, explains it in plain words, and offers a fix you can undo.</strong>
</p>

<p align="center">
  <a href="https://github.com/threeum-cloud/fineprint/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/threeum-cloud/fineprint/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
  <img alt="No telemetry" src="https://img.shields.io/badge/telemetry-none-brightgreen">
  <img alt="Platforms" src="https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey">
</p>

Your model "forgets" the start of long documents. It runs at a few tokens per second. An agent app suddenly behaves differently. Most of the time the cause is not the model: it is a context window left at a default, a model that spilled half onto the CPU, a server listening on your whole network, or a tool description that changed after you approved it. It is all in the fine print, and nothing in the reply tells you.

`fineprint` finds those problems across **Ollama, llama.cpp, LM Studio, vLLM, MLX** and **every MCP client config** on the machine, in one run, without sending anything anywhere.

```console
$ fineprint
Fineprint 0.1.0 · 2 runtimes, 4 models, 2 MCP configs
Summary: 3 working, 9 need attention, 7 risky

RISKY
 [!] Ollama is reachable from your whole network
     listening on 0.0.0.0:11434 (ollama)
     Fix: Bind Ollama to 127.0.0.1 (fineprint fix)   Why: fineprint explain exposure-01
 [!] llama.cpp RPC server is affected by 2 advisories with no fix yet
     llama.cpp RPC server unknown version; listening on 0.0.0.0:50052
     CVE-2026-155920: Out-of-bounds read and write in the RPC server: a quantized tensor with a zero stride skips the bounds check.
     Fix: Apply the mitigation (there is no fixed release to upgrade to)   Why: fineprint explain adv-01
 [!] Shell history holds 1 API key
     ~/.zsh_history
     line 3: OpenAI API key sk-proj-****
     Fix: Remove the keys from the history file (fineprint fix)   Why: fineprint explain secret-02

NEEDS ATTENTION
 [~] Long prompts are cut short (qwen3:8b)
     server reports a context of 4,096 tokens; the model was trained for 40,960
     prompts longer than 4,096 tokens lose their beginning without any error
     Fix: Set the context length to 16,384 (fineprint fix)   Why: fineprint explain trunc-01
 [~] Model runs 38% on the CPU (qwen3:8b)
     10.2 GB loaded, 6.3 GB in GPU memory
     Next: Try a smaller quantization | Lower the context size | Tune with llama.cpp --fit or llmfit | Run this model on MindYard (opt-in)
 [~] 1 model does not fit in this computer's GPU memory
     8.0 GB of GPU memory; estimates count the model file, the context cache and 0.8 GB of overhead
     example-org/Demo-Large-Instruct-GGUF/demo-large-instruct-Q4_K_M.gguf needs about 20.8 GB with a context of 8,192 tokens
 [~] MCP server "notes" in Cursor changed since 13 Dec 2026
     was: uvx notes-mcp==2.0.3
     now: uvx notes-mcp==2.1.0

Next: fineprint fix | fineprint report --for-issue
```

<sub>Shortened output of `fineprint demo`, which runs every check against a built-in machine with seeded faults. Full output: [examples/demo-report.txt](examples/demo-report.txt) · [HTML report](examples/demo-report.html) · [JSON](examples/demo-report.json) · [SARIF](examples/demo-report.sarif).</sub>

## Quick start

```sh
# macOS and Linux
curl -fsSL https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.sh | sh

# Windows (PowerShell)
irm https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.ps1 | iex

# Or, with Go 1.26+
go install github.com/threeum-cloud/fineprint/cmd/fineprint@latest
```

Then:

```sh
fineprint          # check this computer (about a second; reads only)
fineprint demo     # see a full report without touching anything
```

Homebrew, winget and `.deb`/`.rpm` packages are listed under [Install](#install).

## What it checks

| Check | What Fineprint looks at | How it decides |
|---|---|---|
| **Network exposure** | Listening sockets of Ollama, llama-server, LM Studio, vLLM, MLX, llama.cpp `rpc-server` and MCP Inspector, IPv4 and IPv6. Also KoboldCpp, llamafile, LocalAI, GPT4All, Jan, SGLang, text-generation-inference, text-generation-webui, TabbyAPI and mistral.rs (sockets only) | A runtime with no login listening on a non-loopback address is **Risky**; with `--api-key` set it needs attention |
| **Security advisories** | Runtime versions and the flags that make an advisory exploitable (`rpc-server` running, `--sleep-idle-seconds`, `--slot-save-path`, non-loopback bind) | An advisory is reported **only when its preconditions are present**. No fix yet: "affected, no fix" plus the mitigation |
| **Silent truncation** | Context size the server actually uses vs. the model's trained context (Ollama `/api/ps` and `/api/show`, llama-server `/props` and `/v1/models`, LM Studio `/api/v0/models`), or Ollama's context setting when no model is loaded | `--deep` confirms it end to end: a marker near the start of a long prompt, then "what was the marker?" |
| **CPU spill** | Ollama's `size` vs. `size_vram` for each loaded model, llama-server's GPU flags, and Ollama's log on macOS and Windows when no model is loaded | More than 5% in system memory, or a GPU that is present and not used |
| **Memory fit** | The size and header of every model file vs. GPU memory (or unified or system memory) | Before you load it: file + context cache + overhead. `--context N` sets the context, 8,192 by default |
| **GPU driver** | NVIDIA driver version, or an NVIDIA GPU without a working driver (Linux) | Older than the oldest driver CUDA 12 supports |
| **Model provenance** | GGUF headers of every model file (Ollama, LM Studio, Hugging Face cache, llama.cpp cache): data after the last tensor, chat-template red flags, chat models with no template | `--verify-sources` compares file hashes and templates with Hugging Face. Verdicts are only *matches source*, *differs from source* or *unknown source*, never "safe" |
| **Disk use** | Model files of the same size in different apps | Identical first and last megabyte (`--verify-sources` compares whole files). Links are not counted |
| **Plain-text keys** | MCP configs, shell history, `~/.env` | Provider-shaped keys only (OpenAI, Anthropic, Hugging Face, GitHub, AWS, Google, OpenRouter, Groq, Slack, Stripe…). Values are always masked |
| **MCP drift** | Every server in Claude Desktop, Claude Code, Cursor, VS Code, Cline, Windsurf, Zed, Gemini CLI, LM Studio, OpenCode, Goose and Codex | Trust on first use. `--mcp-tools` (asks first) pins each tool's name, description and schema, and flags descriptions that address the model |
| **Agent ready** | `--deep` asks the loaded model for one tool call | The reply must be a well-formed call to the right tool |

Every finding has a stable ID and a plain explanation: `fineprint explain trunc-01`. The full list is in [docs/checks.md](docs/checks.md).

## Fix, then undo

```console
$ fineprint fix
Fixes available:
  1. Ollama is reachable from your whole network
     Bind Ollama to 127.0.0.1 (needs sudo)
  2. Long prompts are cut short (qwen3:8b)
     Set the context length to 16,384 (needs sudo)
  3. Shell history holds 1 API key
     Remove the keys from the history file
Apply which? (numbers like 1,3, "all", or Enter for none) 1,2
```

Every change is shown before it happens, with the lines it adds or removes, and backed up first. Undo refuses to run if it would lose edits you made to a configuration file after the fix. `fineprint undo` restores the most recent fix; `fineprint undo --list` shows them all. Fixes follow each runtime's own documented method (a systemd drop-in on Linux, `launchctl setenv` for the macOS app, a user environment variable on Windows). Fixes that Fineprint cannot apply safely are shown as exact manual steps. See [docs/fixes.md](docs/fixes.md).

## Report a bug the maintainers can act on

When a problem remains, `fineprint report --for-issue` prints a small, redacted block to paste into the runtime's GitHub issue:

```html
<!-- fineprint:evidence-record/v1 -->
{ "runtimes": [{"kind": "ollama", "version": "0.13.4"}],
  "hardware": {"os": "linux", "gpu_vendor": "nvidia", "gpu_memory": "0-8GB", "ram": "24-48GB"},
  "findings": [{"id": "trunc-01", "severity": "attention"}], ... }
<!-- /fineprint:evidence-record/v1 sha256:… -->
```

It holds runtime versions, a hardware class in coarse buckets and finding IDs. **No paths, host names, user names, IP addresses, ports or secrets**: the format is a fixed allowlist, enforced by a test that fails the build. The content hash makes edited blocks detectable. Fineprint never posts anything; you paste it yourself. After the fix ships, `fineprint report --confirm` prints the matching re-run record. Format: [docs/evidence-record-v1.md](docs/evidence-record-v1.md).

## Privacy

- **No telemetry.** Fineprint has no analytics, no crash reporting and no update pings.
- **Local by default.** The checks read local files and talk only to `127.0.0.1`; the HTTP client used for runtimes refuses any other address. The network is used only by `--verify-sources` (Hugging Face), `--mcp-tools` for remote MCP servers you configured, `--router` (your own router, over UPnP) and `fineprint update` (advisories from this repository and OSV), each of which you choose. `--offline` turns them off.
- **Asks before starting anything.** Listing MCP tools means starting each server the way its client would, so Fineprint shows the exact commands and asks first. `--deep` sends prompts to models that are already loaded.
- **Writes only to its own folder** (`~/.local/state/fineprint`, `%LOCALAPPDATA%\fineprint` on Windows) unless you confirm a fix.

Details and the threat model: [docs/privacy.md](docs/privacy.md), [docs/threat-model.md](docs/threat-model.md).

## Install

| Platform | Command |
|---|---|
| macOS, Linux | `curl -fsSL https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.sh \| sh` |
| Homebrew | `brew install --cask threeum-cloud/tap/fineprint` |
| Windows | `winget install ThreeumCloud.Fineprint` or the PowerShell script above |
| Debian, Ubuntu | download `fineprint_<version>_linux_amd64.deb` from [Releases](https://github.com/threeum-cloud/fineprint/releases) |
| Fedora, RHEL | download the `.rpm` from Releases |
| Go | `go install github.com/threeum-cloud/fineprint/cmd/fineprint@latest` |

Release binaries are built reproducibly, signed with [Sigstore](https://www.sigstore.dev/) (keyless) and published with SLSA build provenance and an SBOM. Verify a download:

```sh
cosign verify-blob --certificate-identity-regexp 'https://github.com/threeum-cloud/fineprint/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt
gh attestation verify fineprint_<version>_linux_amd64.tar.gz --repo threeum-cloud/fineprint
```

## Commands

| Command | What it does |
|---|---|
| `fineprint` / `fineprint check` | Run the checks. Exit code 0 when nothing needs attention, 1 when something does, 3 when something is risky, 2 on error |
| `fineprint fix [id...]` | Apply the fixes you choose, with backups |
| `fineprint undo [--list]` | Undo the most recent fix, or list them |
| `fineprint explain [id]` | Explain a finding, or list them all |
| `fineprint report --for-issue` / `--confirm` | Print the redacted issue block, or the re-run block after a fix |
| `fineprint pins accept [--mcp-tools]` / `pins list` | Approve MCP changes you made, or list what is pinned |
| `fineprint mcp` | Serve the read-only checks to agent apps over MCP (stdio) |
| `fineprint update` | Download the latest advisories (curated snapshot plus OSV) |
| `fineprint pack list` / `pack test DIR` | List loaded check packs, or run a pack's fixtures |
| `fineprint demo` | Show a report for a built-in machine with seeded faults |

Useful flags: `--deep`, `--context N`, `--verify-sources`, `--mcp-tools`, `--router`, `--pack DIR`, `--offline`, `--no-suggestions`, `--endpoint http://127.0.0.1:PORT`, `--format text|json|sarif|html`, `--output FILE`. Every run also writes a static HTML report to the state folder.

### Use it from an agent

```json
{ "mcpServers": { "fineprint": { "command": "fineprint", "args": ["mcp"] } } }
```

The server offers `run_checks` and `explain`. Both are read-only; fixes are only ever applied by you at the terminal. See [docs/mcp.md](docs/mcp.md).

## How it works

A single static Go binary. Discovery finds runtime processes and listening sockets ([gopsutil](https://github.com/shirou/gopsutil)), probes each runtime's API on loopback, walks the model folders and parses every MCP client config. Each check is independent, returns versioned JSON findings and never changes the machine; fixes are data that a separate engine applies with backups. The GGUF reader and the JSONC parser are fuzzed. Architecture: [docs/architecture.md](docs/architecture.md).

## Roadmap

Version 0.1 is the local tool. Next: **Fineprint Triage**, a free GitHub App runtime maintainers can install to have issues carrying a Fineprint block reproduced on the matching OS and GPU class by a nightly open lab, then labeled "reproduced" or "fixed in"; a known-issues index joined to those results; an outside reachability probe. Check packs ([docs/check-packs.md](docs/check-packs.md)) let runtimes ship their own checks today. See [ROADMAP.md](ROADMAP.md) and [docs/design/triage.md](docs/design/triage.md).

## Built on and credited

Fineprint stands on other people's work: [gopsutil](https://github.com/shirou/gopsutil) for processes and sockets, [gitleaks](https://github.com/gitleaks/gitleaks) for the shape of its secret rules, Trail of Bits' [mcp-context-protector](https://github.com/trailofbits/mcp-context-protector) for the trust-on-first-use approach to MCP tools, Pillar Security's chat-template research for the template heuristics, and the GGUF specification from [ggml](https://github.com/ggml-org/ggml). llama.cpp's `--fit` and llmfit are the tools Fineprint points to for tuning. See [NOTICE](NOTICE).

## Contributing

Checks, MCP client parsers, runtime adapters and fixes are all welcome. Each check comes with a seeded-fault fixture and a golden report, so a new check proves itself in CI on Linux, macOS and Windows. Start with [CONTRIBUTING.md](CONTRIBUTING.md). Commits are signed off under the [DCO](https://developercertificate.org/).

## License

[Apache License 2.0](LICENSE). Fineprint is part of the open-source tools maintained by [Threeum Cloud](https://github.com/threeum-cloud). It works fully on its own; the only mention of a hosted service is one opt-in next step when a model does not fit your hardware, hidden with `--no-suggestions`.
