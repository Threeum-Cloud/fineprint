# AGENTS.md

For AI coding tools that work on this repository, or that run Fineprint for a person.

## What this is

Fineprint is a command line tool, written in Go, that checks the local AI setup on a computer (Ollama, llama.cpp, LM Studio, vLLM, MLX and MCP settings), explains problems and fixes them with undo. It checks the setup around a model. It does not judge a model's answers, and it does not check closed models online.

## If you run Fineprint for a person

- `fineprint` and `fineprint explain <id>` change no settings. `fineprint --format json` is the easiest to parse.
- Before the first run, tell the person what it reads and get their OK. It looks for API keys in their shell history and `~/.env`, among other places ([docs/privacy.md](docs/privacy.md)). In a terminal Fineprint asks this itself, but it does not ask when a program runs it.
- `fineprint fix` changes their computer. Show them the change and get their yes first. Do not add `--yes` on your own. `fineprint undo` puts it back.
- `--deep`, `--verify-sources`, `--mcp-tools`, `--router` and `fineprint update` do more than read this computer. Ask first.
- Quote the finding ID and its evidence. Do not say that a model is "safe": Fineprint never says that.

## Build and test

```sh
make build                      # makes ./bin/fineprint
make test race                  # all tests
make lint
go run ./cmd/fineprint demo     # a report for a pretend computer
```

You need Go 1.26 or newer.

## Where things are

| Folder | Role |
|---|---|
| `internal/discover` | Finds runtimes, models and settings |
| `internal/checks` | The checks |
| `internal/catalog` | Finding IDs and their explanations |
| `internal/fix` | Applies and undoes changes |
| `internal/demo` | The pretend computer and its planted faults |

The rest: [docs/architecture.md](docs/architecture.md). Steps to add a check or a fix: [CONTRIBUTING.md](CONTRIBUTING.md).

## Rules

- No telemetry, and no network use by default.
- A check never changes the computer. A fix needs the person's yes, a backup and a working undo.
- Finding IDs are permanent. Never reuse one.
- Do not edit `docs/checks.md`, `examples/` or `docs/images/` by hand. Run `make docs`.
- Mask keys in all output. Do not put real keys in tests.
- Only a person can sign off a commit (`git commit -s`). See [CONTRIBUTING.md](CONTRIBUTING.md#commit-sign-off-dco).
