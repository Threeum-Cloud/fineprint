<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/logo-animated-dark.svg">
    <img src="docs/brand/logo-animated-light.svg" alt="Fineprint" width="380">
  </picture>
</h1>

<p align="center">
  <strong>Find what is quietly wrong with your local AI. Fix it with one command. Undo it if you want.</strong>
</p>

<p align="center">
  <a href="https://github.com/Threeum-Cloud/fineprint/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Threeum-Cloud/fineprint/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-8db4f0?labelColor=14171c"></a>
  <img alt="Telemetry: none" src="https://img.shields.io/badge/telemetry-none-8db4f0?labelColor=14171c">
  <img alt="Runs on macOS, Linux and Windows" src="https://img.shields.io/badge/runs%20on-macOS%20%7C%20Linux%20%7C%20Windows-8db4f0?labelColor=14171c">
</p>

<p align="center">
  <a href="#start-in-three-steps">Start</a> ·
  <a href="#what-it-finds">What it finds</a> ·
  <a href="#fix-it-check-it-undo-it">Fixes</a> ·
  <a href="#private-by-design">Privacy</a> ·
  <a href="docs/README.md">Docs</a>
</p>

<p align="center">
  <img src="docs/images/story.svg" alt="An animation of real output on a pretend computer. Fineprint lists what to do first: Ollama is reachable from the whole network, and the shell history holds an API key. Then it solves ten problems and undoes everything." width="880">
</p>

Your model forgets the start of a long document. It answers one word at a time. A page in your browser can talk to it. Most of the time the model is fine, and a setting is wrong, but nothing tells you.

Fineprint tells you. It works with **Ollama, llama.cpp, LM Studio, vLLM, MLX** and the tool settings of **12 AI apps**. It needs no account, and nothing leaves your computer.

## Start in three steps

**1. Install**

```sh
# macOS and Linux
curl -fsSL https://raw.githubusercontent.com/Threeum-Cloud/fineprint/main/scripts/install.sh | sh
```

```powershell
# Windows
irm https://raw.githubusercontent.com/Threeum-Cloud/fineprint/main/scripts/install.ps1 | iex
```

> [!NOTE]
> The first release is not out yet, so these two commands do not work today. Until then, with Go 1.26 or newer: clone this repository, run `make build`, and use `./bin/fineprint`.

**2. Check your computer.** It takes about a second and only reads.

```sh
fineprint
```

**3. Fix what you choose**

```sh
fineprint fix
```

Want to look first? `fineprint demo --fix` shows the whole story on a pretend computer. It does not read or change yours.

## What it finds

| You notice | What is wrong | One-command fix |
|---|---|:---:|
| The model forgets the start of long text | The context is set too small, so the start is cut off without an error | ✓ |
| Answers are slow | Part of the model runs on the CPU, because it does not fit on the GPU | ✓ |
| Nothing | Your whole network can use your AI server, with no password | ✓ |
| Nothing | Any website you open can use your AI server through your browser | ✓ |
| Nothing | A model in your list runs on someone else's servers, not here | ✓ |
| Nothing | Ollama saves every prompt to disk | ✓ |
| Nothing | An API key is in your shell history, or other users of the computer can open a file with your keys | ✓ |
| The disk is full | Two apps each keep a copy of the same model | ✓ |
| An AI app behaves differently | A tool (MCP server) changed after you approved it | ✓ |
| A model does not load | It is larger than your GPU's memory. Fineprint says so before you load it | |
| Nothing | Your version has a known security hole, and your settings make it matter | |
| Strange answers | The model file has extra data, no chat template, or differs from the original | |

The fixes for memory problems use your real numbers. Before Fineprint suggests a longer context, it works out whether the model still fits on your GPU.

Each finding has an ID and a plain explanation, for example `fineprint explain trunc-01`. All of them: [docs/checks.md](docs/checks.md).

## Fix it, check it, undo it

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/cycle-dark.svg">
    <img src="docs/images/cycle-light.svg" alt="Show: you see every change before it happens. Fix: it saves a backup, then makes the change. Check: it checks again and says if the problem is solved. Undo: one command puts everything back." width="880">
  </picture>
</p>

- You see each change before it happens, and nothing changes without your yes.
- Everything is backed up first. `fineprint undo` puts back the last fix, and `fineprint undo --all` puts back all of them.
- After a fix, Fineprint checks again and says whether the problem is solved.
- When it cannot fix something safely, it gives you the exact command to run.

A test does this for ten planted faults: find it, fix it, check again, undo it, and compare every file with the original. More: [docs/fixes.md](docs/fixes.md).

## A report you can keep

Each check also writes a report you can open in your browser. It is one file, with no scripts, and it loads nothing from the internet.

<p align="center">
  <img src="docs/images/report.png" alt="The Fineprint report in a browser. The title says: Your local AI has seven risks to fix. A box lists what to do first." width="760">
</p>

The second time you run Fineprint, it also says what is new and what is gone. If you decide to live with something, hide it with `fineprint ignore <id>`.

## Private by design

- **No telemetry.** No analytics, no crash reports, no check for updates.
- **Local.** The checks read local files and talk only to this computer. A network is used only when you ask for it: with `--verify-sources`, `--mcp-tools` or `--router` (`--offline` blocks these), and by `fineprint update`, which downloads the newest advisories.
- **Keys stay hidden.** Reports show `sk-proj-****`, never the key.

The details: [docs/privacy.md](docs/privacy.md) and [docs/threat-model.md](docs/threat-model.md).

## Use it with other tools

| For | Use |
|---|---|
| Scripts and apps | `fineprint --format json`, and `fineprint fix --format json` to list or apply fixes |
| CI and code scanning | `fineprint --format sarif`. The exit code is 0 when all is well, 1 when something needs attention, 3 when something is risky, and 2 when Fineprint could not run |
| AI apps, over MCP | `{ "mcpServers": { "fineprint": { "command": "fineprint", "args": ["mcp"] } } }`. It can read and explain, and it cannot change anything |
| Bug reports | `fineprint report --for-issue` prints a short block for a GitHub issue. It has versions, sizes and finding IDs, and no paths, names, addresses or keys. You read it and paste it yourself |
| Your own checks | A [check pack](docs/check-packs.md) is a small YAML file |

## Commands

| Command | What it does |
|---|---|
| `fineprint` | Check this computer |
| `fineprint fix [id]` | Choose fixes from a list, or apply one. `--all` applies every fix that needs no decision from you |
| `fineprint undo` | Put back the last fix. `--all` puts back all, `--list` shows them |
| `fineprint explain [id]` | Say what a finding means and why it matters |
| `fineprint ignore <id>` | Hide a finding. `--list` and `--remove` manage the list |
| `fineprint forget --keys` | Delete the backups that still hold old keys |
| `fineprint demo` | Show a report for a pretend computer. `--fix` also fixes it and undoes it |
| `fineprint report` | Print the block for a bug report |
| `fineprint pins` | List or accept the MCP servers that Fineprint remembers |
| `fineprint pack` | List check packs, or test one |
| `fineprint update` | Download the newest security advisories |
| `fineprint mcp` | Serve the checks to AI apps |

Options that look deeper: `--deep` sends a long test prompt to each loaded model, `--verify-sources` compares model files with Hugging Face, `--mcp-tools` watches tool descriptions, and `--router` asks your router what it opens to the internet. See [Getting started](docs/getting-started.md).

## Other ways to install

These start with the first release.

| System | Command |
|---|---|
| Debian, Ubuntu | `sudo dpkg -i fineprint_*.deb`, with the file from [Releases](https://github.com/Threeum-Cloud/fineprint/releases) |
| Fedora and others | `sudo rpm -i --nosignature fineprint_*.rpm`, with the file from [Releases](https://github.com/Threeum-Cloud/fineprint/releases). The signature is on `checksums.txt`, not in the package, so check that first (below) |
| Go | `go install github.com/threeum-cloud/fineprint/cmd/fineprint@latest` |

<details>
<summary>Check that a download is really ours</summary>

Each release is signed with [Sigstore](https://www.sigstore.dev/) and has SLSA build provenance and an SBOM.

Do this in the folder with your download, `checksums.txt` and `checksums.txt.sigstore.json`.

```sh
cosign verify-blob --certificate-identity-regexp '(?i)^https://github.com/threeum-cloud/fineprint/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt
shasum -a 256 --ignore-missing -c checksums.txt
gh attestation verify fineprint_<version>_linux_amd64.tar.gz --repo Threeum-Cloud/fineprint
```

</details>

## Help and contribute

- Something wrong or missing? [Open an issue](https://github.com/Threeum-Cloud/fineprint/issues/new/choose). A problem that Fineprint should catch is the best kind.
- Want to add a check, an app or a fix? [CONTRIBUTING.md](CONTRIBUTING.md) shows how, step by step.
- Found a security problem? Please report it [privately](SECURITY.md).
- What comes next: [ROADMAP.md](ROADMAP.md). What changed: [CHANGELOG.md](CHANGELOG.md). How it works inside: [docs/architecture.md](docs/architecture.md).

## Thanks

Fineprint uses the work of others: [gopsutil](https://github.com/shirou/gopsutil) finds processes and sockets, [gitleaks](https://github.com/gitleaks/gitleaks) shaped the key rules, Trail of Bits' [mcp-context-protector](https://github.com/trailofbits/mcp-context-protector) shaped the way it remembers MCP tools, and Pillar Security's research shaped the chat template checks. The full list is in [NOTICE](NOTICE).

## License

[Apache License 2.0](LICENSE). Fineprint is one of the open tools from [Threeum Cloud](https://github.com/Threeum-Cloud), and it is complete on its own. When a model does not fit your computer, the last of the suggestions is our hosted service. `--no-suggestions` hides it.
