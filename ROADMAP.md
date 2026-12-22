# Roadmap

Each step ends on a result, not on a date.

## 0.1: the local tool

All checks, fixes with undo, reports, issue blocks, the MCP server and the demo.

Done when: every planted fault is found, fixed and undone on Linux, macOS and Windows; clean machines get no Risky finding; and no issue block from the tests holds a field outside the allowlist.

## 0.2: tested against real runtimes, every night

- **Open lab.** Each night, install the newest Ollama, llama.cpp, vLLM, MLX and LM Studio on Windows, macOS and Linux with NVIDIA, AMD and Apple GPUs, and run the planted faults against them.
- **Fineprint Triage**, a free GitHub App that a runtime's maintainers can install. It reproduces an issue that carries a Fineprint block on the matching system and labels it. Design: [docs/design/triage.md](docs/design/triage.md).
- **Known issues** in reports, from the lab and from public issues.
- Check packs that runtimes and MCP apps ship themselves. The format and `pack test` are ready.
- A signed advisory list, and GitHub advisories for the ggml-org projects, which OSV does not list by package.

Done when: the lab runs every night against each runtime above, and Fineprint Triage reproduces issues in at least one repository that installed it.

## 1.0: a format you can depend on

- `fineprint check --outside`: an optional test from the internet, through a server you can host yourself.
- Hand-off to tuning tools (llama.cpp `--fit`, llmfit) for models that do not fit.
- Signed Windows and notarized macOS programs, and packages in Homebrew core, winget and Linux distributions.
- A frozen result format, after an outside review of the network checks, the key checks and the issue block.

## Later

Checks after a runtime updates, a triage app for GitLab and Codeberg, and a view for small offices with several computers.

Want something that is not here? [Open an issue](https://github.com/Threeum-Cloud/fineprint/issues/new/choose).
