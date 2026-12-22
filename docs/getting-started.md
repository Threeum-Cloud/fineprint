# Getting started

This page takes you from install to a clean report in a few minutes.

## 1. Install

The first release is not out yet. Until then, clone the repository, run `make build` (Go 1.26 or newer) and use `./bin/fineprint`. From the first release on:

```sh
curl -fsSL https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.sh | sh
```

On Windows run `irm https://raw.githubusercontent.com/threeum-cloud/fineprint/main/scripts/install.ps1 | iex` in PowerShell. Other options (Homebrew, winget, `.deb`, `.rpm`, `go install`) are in the [README](../README.md#install).

The script downloads the release for your OS and CPU, checks its SHA-256 against the signed checksum file, and installs `fineprint` into `~/.local/bin` (or `/usr/local/bin` when run as root). Read it first if you like: it is short.

## 2. See a report without touching anything

```sh
fineprint demo
```

The demo builds a temporary fake machine (fake runtimes on `127.0.0.1`, a fake home folder) with known problems and shows the report. `fineprint demo --fix` also fixes ten of the problems, checks again and undoes everything. It reads nothing on your computer and deletes the fake machine afterwards.

## 3. Check your computer

```sh
fineprint
```

The first run prints one line saying what will be read and asks you to continue. The checks take about a second. Findings are grouped as **Risky**, **Needs attention**, **Not checked** and **Working**; each has evidence, a fix and an ID you can look up:

```sh
fineprint explain trunc-01
```

A static HTML copy of the report is written to the state folder (the path is printed at the end).

### Go deeper when you want to

| Flag | What it adds |
|---|---|
| `--deep` | Sends a long prompt with a marker near its start to each loaded model, to confirm truncation end to end, and asks for one tool call to check the model is "agent ready". Uses your GPU for a minute. |
| `--verify-sources` | Hashes model files and compares them, and their chat templates, with the source repository on Hugging Face. Reads every model file in full. |
| `--mcp-tools` | Starts each configured MCP server the way its client would, lists its tools and pins their descriptions. Asks first and shows the exact commands. |
| `--router` | Asks your router over UPnP which ports it forwards from the internet, and reports any that reach a local AI server on this computer. Read-only. |
| `--pack DIR` | Loads an extra check pack folder. See [check-packs.md](check-packs.md). |
| `--endpoint URL` | Checks a runtime on a custom port, e.g. `--endpoint http://127.0.0.1:9000`. |

## 4. Fix what you choose

```sh
fineprint fix
```

You pick fixes from a numbered list, see every change, and confirm. Each fix is backed up. Then Fineprint checks again and says whether the problem is solved. Some fixes on Linux change a system service. They need `sudo`, and Fineprint shows the command. `fineprint undo` reverses the last fix.

Decided to live with something? `fineprint ignore <id> --reason "..."` hides it from the report and the exit code. The report still says how many findings are hidden.

## 5. If a problem remains

```sh
fineprint report --for-issue
```

Paste the block into the runtime's GitHub issue. It contains only runtime versions, a hardware class in buckets and finding IDs. After the maintainers ship a fix, `fineprint report --confirm` prints the matching re-run block.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Nothing needs attention |
| 1 | Something needs attention |
| 3 | Something is risky |
| 2 | Fineprint could not run |

So `fineprint --format sarif --output fineprint.sarif` can gate a provisioning script or a CI job.
