# evidence-record/v1

The evidence record is the small, redacted block a user pastes into a runtime's GitHub issue. Maintainers (and, later, the Fineprint Triage app) read it to know what was run, on what class of hardware, and what was found. The same schema is used across the Threeum Cloud open-source tools so one parser reads them all.

## Example

````html
<!-- fineprint:evidence-record/v1 -->
```json
{
  "schema": "evidence-record/v1",
  "tool": { "name": "fineprint", "version": "0.1.0" },
  "created": "2026-12-20",
  "kind": "issue",
  "method": "fineprint check",
  "hardware": { "os": "linux", "arch": "amd64", "gpu_vendor": "nvidia", "gpu_memory": "0-8GB", "ram": "24-48GB" },
  "runtimes": [ { "kind": "ollama", "version": "0.13.4" } ],
  "findings": [ { "id": "spill-01", "severity": "attention" }, { "id": "trunc-01", "severity": "attention" } ],
  "result": "0 risky, 2 need attention"
}
```
<!-- /fineprint:evidence-record/v1 sha256:3f1c… -->
````

A complete example is in [examples/issue-block.md](../examples/issue-block.md). The JSON Schema is [schemas/evidence-record-v1.schema.json](../schemas/evidence-record-v1.schema.json).

## Fields

| Field | Values | Source |
|---|---|---|
| `schema` | `evidence-record/v1` | constant |
| `tool.name`, `tool.version` | `fineprint`, release version | build |
| `created` | date only, UTC (`YYYY-MM-DD`) | clock |
| `kind` | `issue` or `confirm` | command |
| `method` | `fineprint check` or `fineprint check --deep` | flags |
| `hardware.os` | `linux`, `darwin`, `windows`, `freebsd`, `unknown` | closed set |
| `hardware.arch` | `amd64`, `arm64`, `386`, `arm`, `unknown` | closed set |
| `hardware.gpu_vendor` | `nvidia`, `amd`, `apple`, `intel`, `none`, `unknown` | closed set |
| `hardware.gpu_memory`, `hardware.ram` | `0-8GB`, `8-16GB`, `16-24GB`, `24-48GB`, `48-96GB`, `96-192GB`, `192GB+`, `unknown` | buckets |
| `runtimes[].kind` | `ollama`, `llama.cpp`, `llama.cpp-rpc`, `lmstudio`, `vllm`, `mlx`, `mcp-inspector` | closed set |
| `runtimes[].version` | a short version token, else `unknown` | sanitized (`^[A-Za-z0-9][A-Za-z0-9.+_-]{0,31}$`) |
| `findings[].id` | finding IDs from [checks.md](checks.md) | catalog only |
| `findings[].severity` | `risky`, `attention` | closed set |
| `findings[].status` | `resolved`, `present` (confirm records) | computed |
| `result` | a count summary | computed |
| `refers_to` | SHA-256 of the issue record a confirm record answers | computed |

There is no free-text field.

## What never enters a record

Paths, file names, model names, host names, user names, IP addresses, ports, GPU model names, exact memory sizes and anything a secret rule matches. This is enforced three ways:

1. **By construction.** The record is a Go struct whose fields are the table above. Values come from closed sets, buckets or a strict version pattern; anything else becomes `unknown`.
2. **By test.** `internal/evidence` builds records from a report full of hostile values (home paths, LAN addresses, `.local` host names, keys, private model names) and fails if any of them appears in the block. `internal/demo` does the same for the seeded-fault machine.
3. **By the user.** `fineprint report --for-issue` prints the exact block and never posts it. The user reads it and pastes it.

## Integrity

The end marker carries the SHA-256 of the canonical JSON (Go's `encoding/json` encoding of the record: struct field order, no extra whitespace). Parsers recompute it; a mismatch means the block was edited after it was generated. Indexers should label such records rather than drop or trust them. Records are not signed by users; records produced by the Open Lab are signed with Sigstore.

## Versioning

New optional fields may be added in v1 only if they come from a closed set and the privacy test covers them. Anything else is v2. Parsers must reject unknown fields in v1 (Fineprint's parser does).
