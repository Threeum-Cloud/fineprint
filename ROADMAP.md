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

## 0.3: read the fine print of the model

Today Fineprint checks the setup around a model. This step checks the model too.

**Models on your computer.** Free, local, and no account.

- **Behavior.** Run the same tasks again after an update, and say if the model got worse, or does worse on some topics.
- **Reasoning.** Show when the thinking that a model writes does not match its answer.
- **Weights.** Show how much a model file was compressed or changed, compared with the original.

**Closed models, only if you turn it on.** You use your own key, and Fineprint shows the estimated cost before it sends anything.

- Long text that is cut off without a warning.
- A token count that does not match the bill, for the text you send.
- Signs that you get a different model than the one you asked for.
- Results that change over time.

What it cannot do: see the weights of a closed model, or prove why a model did something. The thinking that a model writes is not always the real reason for its answer. Fineprint will show what changed, with the evidence, and will not guess at intent.

Done when: each test finds a planted fault, stays quiet on a model that did not change, and says how sure it is; and nothing goes to a closed model without your key and your yes.

## 1.0: a format you can depend on

- `fineprint check --outside`: an optional test from the internet, through a server you can host yourself.
- Hand-off to tuning tools (llama.cpp `--fit`, llmfit) for models that do not fit.
- Signed Windows and notarized macOS programs, and packages in Homebrew, winget and Linux distributions.
- A frozen result format, after an outside review of the network checks, the key checks and the issue block.

## Later

Checks after a runtime updates, a triage app for GitLab and Codeberg, and a view for small offices with several computers.

Want something that is not here? [Open an issue](https://github.com/Threeum-Cloud/fineprint/issues/new/choose).
