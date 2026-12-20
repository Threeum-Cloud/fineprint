# Roadmap

Phases end on results, not dates.

## Alpha (this release line)

The local tool: every check, fixes with undo, issue blocks, MCP server, demo.

Exit when: every seeded fault is found on Linux, macOS and Windows; clean fixtures produce no Risky findings; no field outside the allowlist appears in any issue block from the fixture corpus.

## Beta

- **Open Lab runs.** Each night, and on each tagged release of Ollama, llama.cpp, vLLM, MLX and LM Studio's headless server, install the release on Windows, macOS (Apple Silicon) and Linux with NVIDIA, AMD and Apple GPUs and run Doctor's seeded-fault corpus against golden reports.
- **Doctor Triage**, a free GitHub App maintainers can install: reproduce issues carrying a Doctor block on the matching OS and GPU class and label them. Design: [docs/design/doctor-triage.md](docs/design/doctor-triage.md).
- **Known-issue lines** in reports, from lab reproductions and public issues with Doctor blocks.
- **Check packs**: declarative checks with a seeded-fault fixture and golden report that runtimes and MCP clients can ship themselves.
- Advisory feed from OSV and GitHub Security Advisories for Ollama, vLLM and ggml-org projects, delivered as a signed snapshot.

Exit when: the lab runs the corpus nightly against every listed runtime, Doctor Triage reproduces issues in at least one repository that installed it, and every fix has a working undo.

## 1.0

- `aidoctor check --outside`: optional reachability test from outside, through a self-hostable prober.
- UPnP port-mapping check on the router.
- Hand-off to tuning (llama.cpp `--fit`, llmfit, Auto-tune) for models that do not fit.
- Signed Windows (Authenticode) and notarized macOS binaries; Homebrew core, winget and distribution packages.

Exit when: Doctor Triage is installed and its labels used in at least two listed runtime repositories, after an outside review of the network checks, secret checks, issue-block format and the app's sandbox, with a frozen result schema.

## Later

Re-checks after runtime updates, a GitLab and Codeberg version of the triage app, and a small-office fleet mode.
