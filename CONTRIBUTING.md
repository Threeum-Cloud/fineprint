# Contributing to Fineprint

Thank you for helping. The most valuable contributions are **checks** (a problem people hit with local AI that Fineprint should catch), **MCP client parsers**, **runtime adapters** and **fixes**. Bug reports with a `fineprint report --for-issue` block are just as welcome.

## Ground rules

- Fineprint runs on people's own machines. A change must not add telemetry, must not use the network by default, and must not change the machine without the user's confirmation and a working undo.
- Severities stay narrow. *Risky* is for exposure without authentication, exposure plus a matching advisory, or a confirmed key. If in doubt, use *needs attention*.
- Verdicts about model files are only *matches source*, *differs from source* or *unknown source*. Never "safe".
- Explanations are written for people who are not developers: plain words, full sentences.
- Credit the work you build on in `NOTICE` and the README.

## Development

You need Go 1.26 or newer. No other tools are required to build and test.

```sh
git clone https://github.com/threeum-cloud/fineprint
cd fineprint
make test        # unit, golden and race tests
make lint        # go vet + golangci-lint (if installed)
make fuzz        # 30 seconds per fuzz target
make docs        # regenerate docs/checks.md and examples/
go run ./cmd/fineprint demo
```

## Adding a check

1. **Catalog.** Add each new finding ID with its title, what it means, why it matters, how to fix it and what it does not prove to `internal/catalog/catalog.go`. IDs are permanent; never reuse one.
2. **Check.** Implement `core.Check` in `internal/checks`. Read only from the `Env`; talk to runtimes only through `internal/runtime` and `env.HTTP` (loopback only). Return a *working* finding for the healthy case and a *not checked* finding when you could not decide.
3. **Unit test.** Use `httptest` for runtime APIs and `t.TempDir()` for files. Cover the fault, the healthy case and at least one near miss that must not be flagged.
4. **Seeded fault.** Add the fault to `internal/demo` and run `go test ./internal/demo -update`. Review the golden diff: it is what users will see.
5. **Docs.** Run `make docs`. CI fails if `docs/checks.md` or `examples/` are stale.

## Adding a fix

Express it as `core.Change` values (`write_file`, `set_user_env`, `redact_secrets`, `set_mode`, `share_file`, `set_json`, or `run_command` with an undo command). Do not write files from a check. Add a test in `internal/fix` or `internal/checks` that applies, verifies and undoes it. Prefer the runtime's own documented configuration method. If the fault can be planted, add it to `demo.Fixable`: one test then finds it, fixes it, undoes it and compares every file.

## Commit sign-off (DCO)

Every commit must be signed off under the [Developer Certificate of Origin](https://developercertificate.org/):

```sh
git commit -s -m "checks: detect ..."
```

This adds `Signed-off-by: Your Name <you@example.com>`, certifying you wrote the change or have the right to submit it under the Apache License 2.0.

## Pull requests

- One topic per pull request, with tests.
- Describe what a user would see before and after.
- CI must pass on Linux, macOS and Windows.

### CI while the repository is private

GitHub Actions runs only when started by hand until the repository is public, so it uses no paid minutes. Before every push, run the full suite locally:

```sh
make test race lint docs && git diff --exit-code docs examples THIRD_PARTY_LICENSES.txt
```

When the repository goes public, the CI and Release workflows get their `push`, `pull_request` and tag triggers back (the lines are kept as comments in each file) and the Dependabot limits are removed.

## Security issues

Please do not open public issues for vulnerabilities. See [SECURITY.md](SECURITY.md).
