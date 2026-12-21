# Fixes and undo

`fineprint fix` applies only the fixes you choose, shows every change first, and backs everything up so `fineprint undo` can reverse it.

## The rules every fix follows

1. **Shown before applied.** Each change is listed in plain words (the file it writes, the command it runs, the variable it sets), with the lines a file change adds and removes.
2. **Confirmed.** Nothing is applied without a yes, or `--yes` together with explicit finding IDs or `--all`.
3. **Backed up first.** Files are copied, previous environment values recorded, into `backups/<time>-<finding>/` in the state folder, with a `manifest.json`.
4. **All or nothing.** If a step fails, the steps already applied are rolled back before Fineprint reports the error.
5. **Undoable.** `fineprint undo` restores the most recent fix; `fineprint undo <id>` a specific one; `fineprint undo --list` lists them.
6. **The runtime's own documented method.** Fineprint does not invent configuration mechanisms.

## Automatic fixes

| Finding | Linux | macOS | Windows |
|---|---|---|---|
| `exposure-01` (Ollama on the network) | systemd drop-in `/etc/systemd/system/ollama.service.d/zz-fineprint-host.conf` setting `OLLAMA_HOST=127.0.0.1:11434`, then `systemctl daemon-reload` and `systemctl restart ollama` (needs `sudo`) | `launchctl setenv OLLAMA_HOST 127.0.0.1:11434`, then quit and reopen Ollama | user environment variable `OLLAMA_HOST`, then quit and restart Ollama |
| `trunc-01`, `trunc-03` (Ollama context too small) | same, `zz-fineprint-context.conf` setting `OLLAMA_CONTEXT_LENGTH` | `launchctl setenv OLLAMA_CONTEXT_LENGTH …` | user environment variable `OLLAMA_CONTEXT_LENGTH` |
| `secret-02` (keys in shell history) | replaces each key in the history file with `[removed by fineprint]`, keeping file permissions | same | same (PowerShell history) |

The Linux fixes apply when Ollama runs as the `ollama` systemd service installed by Ollama's script. If Ollama runs as a systemd user service instead, the drop-in goes to `~/.config/systemd/user/ollama.service.d/`, the commands use `systemctl --user`, and `sudo` is not needed. The `zz-` prefix makes the drop-in apply after the `override.conf` that `systemctl edit` writes. If you start `ollama serve` yourself, the fix is shown as the exact command to use instead.

The history fix is computed when it is applied, so lines your shell added after the check are kept. Undo restores the file exactly as it was before the fix; lines added between the fix and the undo are lost, so undo soon or not at all. Open a new terminal afterwards: a running shell may write its in-memory history back.

## Manual fixes

Everything else (llama-server and vLLM flags, LM Studio settings, moving keys out of MCP configs, rotating keys, replacing a model file) is shown as exact steps. These depend on how you start the program, so Fineprint tells you what to change rather than guessing.

## Undo in detail

| Change | Undo |
|---|---|
| A file Fineprint created | Deleted |
| A file Fineprint changed | Restored byte for byte, with its original permissions |
| An environment variable | Restored to its previous value, or removed if it was not set |
| A command (reload, restart) | Its paired undo command runs after the files are restored |

Undo stops without changing anything when a configuration file was edited after the fix, because restoring it would lose the edit, or when the backup no longer matches the hash recorded with it.

Fixes only write to ordinary files, never through a symbolic link. The exception is a shell history file that is itself a link, for example into a dotfiles folder: the real file is changed and the link is kept.

CI exercises apply, rollback and undo for every change kind on Linux, macOS and Windows.
