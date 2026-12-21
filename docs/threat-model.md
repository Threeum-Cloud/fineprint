# Threat model

This page states what Fineprint protects against, what it does not, and the design choices that follow. Security claims are deliberately narrow.

## Assets

1. The user's machine and the local AI servers on it.
2. Secrets on the machine (API keys, tokens).
3. The user's privacy when they share Fineprint's output (issue blocks, reports).
4. The integrity of Fineprint itself (binary, advisory data).

## What Fineprint detects

| Threat | Detection | Limit |
|---|---|---|
| A runtime with no authentication reachable from the network | Listening address (IPv4 and IPv6) and `--host` flags | Firewalls and NAT are not inspected; a finding means "listening", not "reachable from the internet" |
| A published vulnerability that applies to this setup | Advisory version range **and** the feature or exposure that makes it exploitable | Only advisories in the snapshot; builds the advisory does not list are treated as the advisory says |
| Keys stored in plain text | Provider-shaped patterns in MCP configs, shell history and `~/.env` | Unknown key formats are missed |
| An MCP server or tool silently changed after approval | Trust-on-first-use fingerprints of server definitions and (opt-in) tool name, description and schema | Detects change, not intent; the first observation is trusted |
| A tool description that addresses the model | Phrase heuristics | Heuristic; easy to evade on purpose |
| A model file altered or carrying extra content | Bytes after the last tensor; template heuristics; opt-in hash comparison with the source repository | "Matches source" says the bytes match the publisher's, not that the publisher is trustworthy |

## What Fineprint is not

- Not an antivirus or a sandbox. It does not execute or emulate model files or templates.
- Not a network scanner. It looks at its own machine only.
- Not a verdict on safety. Model verdicts are only *matches source*, *differs from source* or *unknown source*.

## Fineprint's own attack surface

| Surface | Risk | Mitigation |
|---|---|---|
| Parsing untrusted model files | Memory exhaustion or crashes from crafted GGUF headers | Pure-Go parser with bounds on every count and length; never reads tensor data; fuzzed in CI |
| Parsing untrusted config files | Same | Standard library JSON, YAML and TOML decoders plus a fuzzed comment stripper |
| Talking to local servers | A hostile process on a runtime's port could return crafted JSON, or redirect Fineprint elsewhere | Responses capped at 8 MiB; only needed fields decoded; client dials loopback only and refuses non-loopback redirects |
| Listing MCP tools | Starting an MCP server runs its code | Opt-in, shows exact commands, asks each time, 20-second limit, child process killed afterwards |
| Applying fixes | A fix that breaks a working setup | Every change shown and confirmed, backed up first, rolled back if a later step fails, undo tested in CI on three systems |
| Issue blocks | Leaking identifying data in public | Struct allowlist, closed value sets, sanitized versions, buckets; test over hostile fixtures; user previews and posts |
| MCP server mode | An agent misusing Fineprint | Read-only tools only; no fixes, no deep checks, no starting other servers |
| Supply chain | A tampered release | Reproducible builds, Sigstore keyless signatures, SLSA provenance, SBOM, pinned CI actions, Dependabot |
| Advisory data | A tampered snapshot | Built-in snapshot ships inside the signed binary; downloaded snapshots must parse against the schema and be newer than the built-in one. Signed snapshots are on the roadmap |

## Reporting a vulnerability

See [SECURITY.md](../SECURITY.md).
