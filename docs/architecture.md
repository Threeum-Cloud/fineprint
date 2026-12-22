# Architecture

Fineprint is a single static Go binary with no runtime dependencies and no cgo. The design keeps three concerns apart: **finding out** (discovery), **judging** (checks) and **changing** (fixes).

```
             ┌──────────────┐
 OS, files ─▶│  discover    │──▶ Env (snapshot: runtimes, sockets, models, MCP configs, hardware)
 loopback  ─▶│              │
             └──────────────┘
                     │
                     ▼
             ┌──────────────┐     each check: Run(ctx, *Env) []Finding
             │  checks      │──▶  runs concurrently, bounded by a timeout,
             │ (16 + packs) │     a panic becomes a "not checked" finding
             └──────────────┘
                     │ Report (fineprint.report/v1)
        ┌────────────┼───────────────┬──────────────┬──────────────┐
        ▼            ▼               ▼              ▼              ▼
     render       evidence          fix          mcpserver      catalog
  text/json/     issue blocks   apply / undo    read-only MCP   explain texts
  html/sarif     (allowlist)    with backups    tools
```

## Packages

| Package | Role |
|---|---|
| `cmd/fineprint` | Entry point |
| `internal/cli` | Commands, flags, consent, prompts, exit codes |
| `internal/discover` | Processes and listening sockets (gopsutil), runtime probing on loopback, model folders, history files |
| `internal/runtime` | Minimal clients for Ollama, llama-server, LM Studio, vLLM and OpenAI-compatible APIs; responses capped at 8 MiB |
| `internal/mcpconf` | Parsers for twelve MCP clients' config formats (JSON, JSONC, YAML, TOML) and server fingerprints |
| `internal/mcpclient` | `initialize` + `tools/list` over stdio and Streamable HTTP |
| `internal/checks` | The checks, the memory plan that keeps their advice consistent, the Ollama fix builders and the MCP pin store |
| `internal/core` | Core types (`Finding`, `Fix`, `Change`, `Report`, `Env`) and the concurrent runner |
| `internal/catalog` | Every finding ID with its plain explanation; the source for `explain` and `docs/checks.md` |
| `internal/advisory` | Advisory snapshot (embedded, updatable, merged with OSV results), version-range matching |
| `internal/packs` | Declarative check packs: loading, validation, evaluation and fixture tests |
| `internal/upnp` | Read-only UPnP client for the `--router` check (private addresses only) |
| `internal/gguf` | Bounded, fuzzed GGUF header and tensor-table reader; a builder for fixtures |
| `internal/secrets` | Provider-shaped key rules (after gitleaks), masking and redaction |
| `internal/evidence` | `evidence-record/v1` construction, hashing and parsing |
| `internal/fix` | Apply, roll back and undo changes; backups and manifests |
| `internal/render` | Terminal, JSON, HTML (no scripts, strict CSP) and SARIF 2.1.0 |
| `internal/mcpserver` | `fineprint mcp` |
| `internal/demo` | The pretend computer used by `fineprint demo` and the tests. Its Ollama reads the service's settings on every request, so a fix really changes what the next check sees |
| `internal/hw` | Hardware class (OS, GPU vendor, memory buckets) and the NVIDIA driver version |
| `internal/sanitize` | Removes control characters and text-direction overrides from untrusted text; applied to every finding |
| `internal/track` | The ignore list, and what changed since the last check |
| `internal/state` | State folder and atomic writes |
| `tools/gendocs` | Regenerates `docs/checks.md`, `examples/` and the pictures in `docs/images/` |

## Principles

- **Checks never change the machine.** The only writes a check makes are Fineprint's own MCP pins in the state folder. Fixes are values (`core.Change`) that the fix engine applies after confirmation.
- **No silent passes.** A runtime that does not answer, a config that does not parse, a check that times out: each is a *not checked* finding.
- **Untrusted text is cleaned once.** `core.Run` strips control characters from every finding, so no check has to remember to.
- **Narrow severities.** *Risky* means exposure without authentication, exposure plus a matching advisory, or a confirmed key. Everything else that degrades results is *needs attention*.
- **Deterministic output.** Findings are sorted by severity, check and ID, so golden tests and diffs of reports are stable.
- **Fail-safe networking.** The runtime client dials loopback only. Network access exists only behind explicit flags.

## Adding a check

1. Add the finding IDs and explanations to `internal/catalog`.
2. Implement `core.Check` in `internal/checks` and add it to `All()`.
3. Add a unit test with a fake runtime (`httptest`) or fixture files.
4. Seed the fault in `internal/demo` and update the golden report (`go test ./internal/demo -update`).
5. Run `go run ./tools/gendocs` to refresh `docs/checks.md`, `examples/` and the pictures.

CI fails if step 5 was skipped.

## Report schema

`--format json` emits `fineprint.report/v1`: `tool`, `started_at`, `duration_ns`, an `inventory` (runtimes with versions and endpoints, counts of models and MCP configs) `findings` (`id`, `check`, `severity`, `title`, `subject`, `evidence`, `fix`, `next`, `refs`, `new`), `ignored` and `since` (what is new and gone after the last check). Fields are added, never renamed or removed, within v1. Unlike issue blocks, JSON reports contain local paths and are meant to stay on the machine.
