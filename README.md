<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/logo-animated-dark.svg">
    <img src="docs/brand/logo-animated-light.svg" alt="Fineprint" width="380">
  </picture>
</h1>

<p align="center">
  <strong>Read the fine print of your AI.</strong><br>
  See what your local AI is really doing, fix what is wrong, and undo any change.
</p>

<p align="center">
  <a href="https://github.com/Threeum-Cloud/fineprint/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/Threeum-Cloud/fineprint/actions/workflows/ci.yml/badge.svg"></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-8db4f0?labelColor=14171c"></a>
  <img alt="Telemetry: none" src="https://img.shields.io/badge/telemetry-none-8db4f0?labelColor=14171c">
  <img alt="Tested on macOS and Linux, Windows in testing" src="https://img.shields.io/badge/tested%20on-macOS%20%7C%20Linux-8db4f0?labelColor=14171c">
</p>

<p align="center">
  <a href="#what-is-fineprint">What it is</a> ·
  <a href="#start">Start</a> ·
  <a href="#how-it-works">How it works</a> ·
  <a href="#what-it-checks">What it checks</a> ·
  <a href="#what-it-does-not-do">Limits</a> ·
  <a href="#for-developers">For developers</a> ·
  <a href="#common-questions">Questions</a> ·
  <a href="docs/README.md">Docs</a>
</p>

<p align="center">
  <img src="docs/images/story.svg" alt="An animation of real output on a pretend computer. Fineprint lists what to do first: Ollama is reachable from the whole network, and the shell history holds an API key. Then it solves ten problems and undoes everything." width="880">
</p>

## What is Fineprint?

Fineprint is a free, open source command line tool that checks the AI setup on your own computer. It finds settings that make a local model forget, run slowly, or open itself to other people. It explains each problem in plain words, fixes many of them with one command, and can undo every fix it makes.

It works with **Ollama, llama.cpp, LM Studio, vLLM and MLX**, and reads the tool (MCP) settings of **12 AI apps**, such as Claude Desktop, Cursor and VS Code. It is one program written in Go. It needs no account, and nothing leaves your computer unless you ask for it.

**Use it when** a local model forgets long text, answers slowly or acts strangely, or when you want to know who can reach your AI server and where your prompts go.

## What you get

This is real output from `fineprint demo`, shortened. The demo runs on a pretend computer.

```text
Summary: 3 working, 14 need attention, 7 risky

RISKY
 [!] Ollama is reachable from your whole network
     listening on 0.0.0.0:11434 (ollama)
     Fix: Bind Ollama to 127.0.0.1 (fineprint fix exposure-01)

NEEDS ATTENTION
 [~] 1 Ollama model does not run on this computer
     your prompts to it are sent to ollama.com
 [~] Long prompts are cut short (llama3.2:3b)
     server reports a context of 4,096 tokens; the model was trained for 131,072
```

Each finding has the evidence, a fix, and an ID that you can look up with `fineprint explain`. See the [full report](examples/demo-report.txt), or the same report as [JSON](examples/demo-report.json) or [SARIF](examples/demo-report.sarif).

## Start

> [!NOTE]
> **This is an early version.** It is tested on macOS and Linux. Windows is still in testing. There is no download yet, so you build it yourself. You need Git, Make and Go 1.26 or newer.

```sh
git clone https://github.com/Threeum-Cloud/fineprint
cd fineprint
make build
```

| Step | Run | What happens |
|---|---|---|
| 1. Try it safely | `./bin/fineprint demo --fix` | Finds, fixes and undoes ten problems on a pretend computer. It does not read or change yours |
| 2. Check your computer | `./bin/fineprint` | Takes about a second. It asks once before the first check, and it changes none of your settings |
| 3. Fix what you choose | `./bin/fineprint fix` | Shows each change, asks you, makes a backup, then checks again |
| 4. Change your mind | `./bin/fineprint undo` | Puts back the last fix |

The rest of this page writes `fineprint` for `./bin/fineprint`. More: [Getting started](docs/getting-started.md).

## How it works

1. **Look.** Fineprint finds the AI programs that are running, asks them for their settings on `127.0.0.1`, and reads model file headers, AI app settings and your shell history.
2. **Judge.** 16 built-in checks compare what it found with what should be true. For example, is the context the server uses smaller than the one the model was trained for?
3. **Report.** Each problem is *risky* or *needs attention*, with the evidence. When Fineprint cannot tell, it says *not checked*. It never passes something silently.
4. **Fix, if you say yes.** It shows the change, makes a backup, applies it, and checks again.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/cycle-dark.svg">
    <img src="docs/images/cycle-light.svg" alt="Show: you see every change before it happens. Fix: it saves a backup, then makes the change. Check: it checks again and says if the problem is solved. Undo: one command puts everything back." width="880">
  </picture>
</p>

The automatic fixes for settings are for Ollama. The fixes for keys in your shell history, file permissions, duplicate models and changed MCP servers do not depend on the program. For everything else, Fineprint gives you the exact steps. Details: [docs/fixes.md](docs/fixes.md).

## What it checks

The last column says if `fineprint fix` can do it for you.

**Does the model work as it should?**

| Problem | How Fineprint knows | ID | Fix |
|---|---|---|:---:|
| Long prompts lose their start, with no error | Compares the server's context with the one the model was trained for | `trunc-01` | ✓ |
| Answers are slow, because part of the model runs on the CPU | Reads how much of the loaded model is in GPU memory | `spill-01` | ✓ |
| A model is too large for this computer | Works out the memory from the file size, the context and your hardware | `fit-01` | |
| The NVIDIA driver is too old, or does not answer | Reads the driver version | `drv-01`, `drv-02` | |
| The same model is stored twice | Compares the model files | `disk-01` | ✓ |

**Who can reach it, and where do your prompts go?**

| Problem | How Fineprint knows | ID | Fix |
|---|---|---|:---:|
| Your whole network can use your AI server | Reads the address that the server listens on | `exposure-01` | ✓ |
| Any website you open can use it through your browser | Asks the server the way a made-up website would | `web-01` | ✓ |
| A model in your list runs on someone else's servers | Reads Ollama's model list | `cloud-01` | ✓ |
| Every prompt is saved to disk | Reads Ollama's settings | `log-01` | ✓ |
| Your version has a known security hole that matters with your settings | Compares versions and settings with a list of advisories | `adv-01`, `adv-02` | |

**Can you trust the files and tools?**

| Problem | How Fineprint knows | ID | Fix |
|---|---|---|:---:|
| A model file has extra data or an unusual chat template | Reads the header of the GGUF file | `prov-01`, `prov-02` | |
| A model file differs from its source | Compares its hash with Hugging Face, only with `--verify-sources` | `prov-03` | |
| A tool (MCP server) changed after you started using it | Remembers a fingerprint of its settings | `mcp-01` | ✓ |
| An API key is in your shell history | Looks for the shapes of known keys, and masks them in the report | `secret-02` | ✓ |
| Other people on this computer can open a file with your keys | Reads the file permissions | `secret-04` | ✓ |

All findings, with what each one means and does not prove: [docs/checks.md](docs/checks.md).

## What it does not do

- **It does not judge a model's answers.** It checks the setup around a model, not whether the model is right, fair or honest. Checks of the model itself are [on the roadmap](ROADMAP.md).
- **It does not check closed models** that you use online, such as ChatGPT, Claude or Gemini.
- **It never calls a model "safe".** It can say that a file matches its source. It cannot say that the source is harmless.
- **It does not read firewalls.** "Reachable from your network" means that the server listens there.
- **It does not run in the background.** It checks when you run it.

More: [docs/threat-model.md](docs/threat-model.md).

## Private by design

- **No telemetry.** No analytics, no crash reports, no check for updates.
- **Local.** The checks read local files and talk only to this computer. A network is used only when you ask for it: with `--verify-sources`, `--mcp-tools` or `--router` (`--offline` blocks these), and by `fineprint update`, which downloads the newest advisories.
- **Keys stay hidden.** Reports show `sk-proj-****`, never the key.

Everything it reads, sends and writes: [docs/privacy.md](docs/privacy.md).

## For developers

| You want to | Use |
|---|---|
| Read results in a script | `fineprint --format json` |
| Stop a CI job on a problem | `fineprint --format sarif`, and the exit code: 0 all is well, 1 needs attention, 3 risky, 2 Fineprint could not run |
| Let an AI app run the checks | The MCP server below. It can read and explain, and it cannot change anything |
| Report a bug to Ollama or another project | `fineprint report --for-issue`. It prints versions, sizes and finding IDs, and no paths, names, addresses or keys |
| Add your own check without Go | A [check pack](docs/check-packs.md), which is a small YAML file |
| Add a check in Go | [CONTRIBUTING.md](CONTRIBUTING.md) |

List only the risky findings:

```sh
fineprint --format json | jq -r '.findings[] | select(.severity == "risky") | .id'
```

Add Fineprint to an AI app that supports MCP. Use the full path if `fineprint` is not in your `PATH`:

```json
{ "mcpServers": { "fineprint": { "command": "fineprint", "args": ["mcp"] } } }
```

**Find your way in the code**

| Folder | What is in it |
|---|---|
| [`internal/discover`](internal/discover) | Finds AI programs, models and settings |
| [`internal/checks`](internal/checks) | The checks. Start here |
| [`internal/fix`](internal/fix) | Applies and undoes changes |
| [`internal/catalog`](internal/catalog) | The explanation of each finding |
| [`internal/demo`](internal/demo) | The pretend computer for the demo and the tests |

The whole design: [docs/architecture.md](docs/architecture.md). AI coding tools: [AGENTS.md](AGENTS.md).

## Common questions

### Why does Ollama forget the start of a long document?

Usually because the context is too small. When a prompt is longer than the context, the server drops the oldest part and answers anyway, without an error. `fineprint` shows the size in use, and `fineprint fix trunc-01` sets one that fits on your GPU.

### Can other people on my network use my Ollama?

Yes, if it listens on `0.0.0.0`. Ollama has no login of its own, so anyone who can reach it can use it. `fineprint` reports this as `exposure-01`, and `fineprint fix exposure-01` limits it to your computer.

### Do all my Ollama models run on my computer?

Not always. Ollama can list cloud models beside local ones, and prompts to those are sent to ollama.com. `fineprint` names them as `cloud-01`.

### Does Fineprint send my data anywhere?

No, not unless you use an option that needs the network. There is no telemetry and no account. [docs/privacy.md](docs/privacy.md) lists every case.

More questions: [docs/faq.md](docs/faq.md).

## All commands

<details>
<summary>Show the list</summary>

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

Options that look deeper: `--deep` sends a long test prompt to each loaded model, `--verify-sources` compares model files with Hugging Face, `--mcp-tools` watches tool descriptions, and `--router` asks your router what it opens to the internet.

</details>

Each check also writes a report you can open in your browser. It is one file, with no scripts, and it loads nothing from the internet.

<p align="center">
  <img src="docs/images/report.png" alt="The Fineprint report in a browser. The title says: Your local AI has seven risks to fix. A box lists what to do first." width="760">
</p>

## Install with one command

These start with the first release. They do not work today.

```sh
# macOS and Linux
curl -fsSL https://raw.githubusercontent.com/Threeum-Cloud/fineprint/main/scripts/install.sh | sh
```

```powershell
# Windows
irm https://raw.githubusercontent.com/Threeum-Cloud/fineprint/main/scripts/install.ps1 | iex
```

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
