# Check packs

A check pack is a folder of declarative checks, written in YAML, with a seeded-fault fixture for every check. Packs let a runtime or MCP client ship checks for its own settings without writing Go, and let you add checks for your own setup.

Packs only read. A pack check can look at a runtime's command-line flags, ask the runtime's own API on loopback, or read a file in your home folder. It cannot run commands, change files or reach the network. Pack findings never appear in issue blocks (`fineprint report --for-issue`), because their text is not part of Fineprint's audited allowlist.

## Where packs come from

| Source | Folder |
|---|---|
| Built in | `internal/packs/builtin/` in this repository |
| Yours | `fineprint/packs/` in your user config folder (`~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows) |
| Per run | `--pack DIR` (repeatable) |

A pack you install with the same `name` as a built-in one replaces it.

```sh
fineprint pack list                  # what is loaded, and from where
fineprint pack test ./my-pack        # run the pack's fixtures
fineprint explain my-pack.my-check   # explanation text for one check
```

## Layout

```
my-pack/
  pack.yaml
  fixtures/
    my-check-fault.yaml
    my-check-ok.yaml
```

## `pack.yaml`

```yaml
schema: fineprint.pack/v1
name: runtime-config
description: Settings that make local runtimes behave differently from what agent apps expect.
maintainer: Fineprint maintainers
homepage: https://github.com/threeum-cloud/fineprint

checks:
  - id: vllm-max-model-len
    title: vLLM accepts fewer than 8,192 tokens per request
    severity: attention            # attention or risky
    runtime: vllm                  # ollama, llama-server, llama-rpc, lmstudio, vllm, mlx, mcp-inspector
    source:
      flag: --max-model-len        # or http: {path, json}, or file: ~/...
    when:
      below: 8192
    evidence: "{runtime} was started with --max-model-len {value}"
    explain:
      what: --max-model-len caps prompt plus answer for every request...
      why: Coding agents and RAG apps routinely send more than 8,192 tokens...
      limits: Only checks the flag...
    fix:
      summary: Raise --max-model-len
      steps:
        - "Restart vLLM with a larger --max-model-len (for example 32768)..."
```

Each finding's ID is `<pack>.<check>`, for example `runtime-config.vllm-max-model-len`. When a pack ran and nothing fired, Fineprint reports one *working* finding, `<pack>.ok`.

### Sources

| Source | Reads |
|---|---|
| `flag: --name` | The value of a flag on the runtime's command line (`--name value` or `--name=value`) |
| `http: {path: /v1/models, json: data[*].id}` | A GET on the runtime's own loopback endpoint, then a value from the JSON (`a.b`, `a[0]`, `a[*]`) |
| `file: ~/.config/app/settings.json` with optional `json:` | A file under your home folder |

File paths must start with `~/`. Folders that hold credentials are refused: `.ssh`, `.gnupg`, `.aws`, `.azure`, `.kube`, `.docker`, `.netrc`, `.password-store`, `Library/Keychains`, `.config/gcloud` and `.local/share/keyrings`.

Values are passed through Fineprint's secret masking and cut to 120 characters before they reach a report.

### Conditions

Exactly one of: `missing`, `present`, `equals`, `differs`, `matches` (a regular expression), `below`, `above` (numbers).

### Fixes

Pack fixes are instructions only (`fix.steps`). `fineprint fix` never applies anything from a pack.

## Fixtures

Every check needs at least one fixture that expects a finding, so a check that can never fire fails its test. A fixture describes a fake machine:

```yaml
check: vllm-max-model-len
cmdline: [vllm, serve, Qwen/Qwen3-8B, --max-model-len, "4096"]
expect: finding          # or none
evidence: "vLLM was started with --max-model-len 4096"
```

For `http` sources add `http: {"/v1/models": '{"data":[...]}'}`; Fineprint serves it from a test server. For `file` sources add `files: {"~/.config/app/settings.json": "..."}`; Fineprint writes it into a temporary home folder.

`fineprint pack test DIR` runs every fixture and exits non-zero on the first failure, so you can run it in your own CI.

## Shipping a pack with your runtime

Put the pack folder in your repository, run `fineprint pack test` in CI, and tell users to copy it into their packs folder or run `fineprint --pack path/to/pack`. To have a pack built into Fineprint, open a pull request adding it under `internal/packs/builtin/`.
