# Privacy

Fineprint is safe to run on a machine you care about, and its issue blocks are safe to share.

## What it reads

| Source | Why | Default |
|---|---|---|
| Process list (names and command lines of AI runtimes only) | Find runtimes and the flags that make advisories apply | On |
| Listening TCP sockets | Find servers reachable from the network | On |
| Runtime APIs on `127.0.0.1` (`/api/ps`, `/api/tags`, `/props`, `/v1/models` …) | Context size, loaded models, cloud models, versions, and whether a website may read the answers | On |
| Model folders (directory listing, small Ollama manifests, the header of each GGUF file) | Provenance checks and the memory-fit estimate | On |
| The first and last megabyte of model files that have the same size | Find duplicate models | On |
| Ollama's service file and its `Environment=` lines, or `launchctl getenv` on macOS | Its settings for the network, websites, context, cache, cloud models and prompt logs | On |
| The end of Ollama's own log on macOS and Windows | GPU layer counts, when no model is loaded. No log text is kept | On |
| GPU model, memory and driver version (`nvidia-smi`, `/sys`) | Fit and driver checks | On |
| MCP client config files | Drift and plain-text keys | On |
| Shell history (on macOS also the saved Terminal sessions) and `~/.env` | Plain-text keys | On |
| Whole model files | Hashes for `--verify-sources`, also used to confirm duplicates | Off |

Fineprint does not read your documents, browser data, chat history or source code.

## What it sends

Nothing by default. The HTTP client used for runtime checks refuses to connect to anything but loopback addresses, ignores proxy settings and refuses redirects away from loopback.

Four features use the network, and only when you ask for them:

- `--verify-sources` asks Hugging Face for the published hash of each model file whose source repository is known, and for the original model's chat template. The request names the repository and file, as any download would.
- `--mcp-tools` connects to remote (HTTP) MCP servers you configured, with the headers you configured, to list their tools.
- `--router` asks your router, over UPnP on your local network, which ports it forwards from the internet. It only reads the list and never adds or removes a forward. It talks only to private and link-local addresses.
- `fineprint update` downloads the advisory snapshot from this repository and, unless you add `--no-osv`, queries [OSV](https://osv.dev) for advisories about the packages `github.com/ollama/ollama`, `vllm` and `mlx-lm`. The queries name those packages only, never your versions.

`--offline` blocks the network use of the first three. `fineprint update` is a command of its own, and it runs only when you type it.

There is **no telemetry**: no analytics, no crash reports, no update checks, no unique IDs.

## What it writes

Only its own state folder (`$XDG_STATE_HOME/fineprint` or `~/.local/state/fineprint`; `%LOCALAPPDATA%\fineprint` on Windows; override with `FINEPRINT_STATE_DIR` or `--state-dir`):

| File | Contents |
|---|---|
| `consent.json` | That you accepted the first-run line, and when |
| `mcp-pins.json` | Per MCP server: client, config path, name, a fingerprint, a description with secrets masked, and (with `--mcp-tools`) tool descriptions |
| `reports/latest.html` | The last report |
| `backups/` | One folder per applied fix: a manifest and copies of the files it changed. After a fix that removed a key from your shell history, this copy still holds the key. `fineprint forget --keys` deletes it |
| `last-check.json` | The IDs and titles of the last findings, so the next report can say what is new and what is gone |
| `ignored.json` | The findings you chose to hide, with your reasons |
| `shared-files.json` | Path, size and time of model files that `fix disk-01` stored once |
| `last-issue-record.json` | The last issue block, so `--confirm` can answer it |
| `advisories.json` | The advisories from `fineprint update`, merged with the built-in ones |

Every file is created with owner-only permissions. Files outside the state folder change only when you confirm a fix.

## Secrets

Secret values never enter reports, pins or issue blocks. Matches are masked to a provider prefix (`sk-proj-****`) before they leave the scanner. MCP pins hash the *names* of environment variables and headers, not their values, so rotating a key is not reported as drift. The one place a raw value is used is the history redaction fix, which replaces it in the file it came from and keeps a copy of the old file for undo until you delete it.

## Issue blocks

The `evidence-record/v1` block is designed to be pasted in public. See [evidence-record-v1.md](evidence-record-v1.md) for the allowlist and how it is enforced.

## Hosted suggestions

Exactly one kind of finding (a model that does not fit your GPU) lists running the model on MindYard, Threeum Cloud's hosted service, as the last of its next steps. Nothing is sent unless you open that link, and `--no-suggestions` removes it from every output.
