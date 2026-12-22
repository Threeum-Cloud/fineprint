# Fixes and undo

`fineprint fix` applies only the fixes you choose, shows every change first, and backs everything up so `fineprint undo` can reverse it.

## The rules every fix follows

1. **Shown before applied.** Each change is listed in plain words (the file it writes, the command it runs, the variable it sets), with the lines a file change adds and removes.
2. **Confirmed.** Nothing is applied without a yes, or `--yes` together with explicit finding IDs or `--all`.
3. **Backed up first.** Files are copied, previous environment values recorded, into `backups/<time>-<finding>/` in the state folder, with a `manifest.json`.
4. **All or nothing.** If a step fails, the steps already applied are rolled back before Fineprint reports the error.
5. **Checked again.** After the fix, Fineprint runs the checks again and says *solved*, *after a restart* or *still there*.
6. **Undoable.** `fineprint undo` restores the most recent fix, `fineprint undo <backup>` a specific one, and `fineprint undo --all` every one. `fineprint undo --list` lists them.
7. **The runtime's own documented method.** Fineprint does not invent configuration mechanisms.

## Automatic fixes

| Finding | What the fix does |
|---|---|
| `exposure-01`: the network can use Ollama | Sets `OLLAMA_HOST=127.0.0.1:11434` |
| `web-01`: any website can use Ollama | Removes `*` from `OLLAMA_ORIGINS` and keeps the sites you listed. Pages on this computer always work |
| `cloud-01`: a model runs in the cloud | Sets `OLLAMA_NO_CLOUD=1`. This also turns off Ollama's web search. *Your decision* |
| `log-01`: prompts are saved to disk | Sets `OLLAMA_DEBUG_LOG_REQUESTS=0` |
| `trunc-01`, `trunc-03`: the context is too small | Sets `OLLAMA_CONTEXT_LENGTH` to what fits on your GPU, up to 16,384 tokens |
| `spill-01`: part of the model runs on the CPU | Sets `OLLAMA_KV_CACHE_TYPE=q8_0`, which halves the memory for context, or lowers the context |
| `disk-01`: the same model is stored twice | Compares both files in full, then stores the data once. Both names keep working |
| `secret-02`: keys in shell history | Replaces each key with `[removed by fineprint]` |
| `secret-04`: others can open a file with keys | Makes the file readable only by you |
| `mcp-01`: an MCP server changed | Remembers the new version as approved. *Your decision* |

`fineprint fix --all` leaves out the two marked *your decision*. Name them to apply them: `fineprint fix mcp-01`.

### How Ollama's settings are set

| System | Method | Then |
|---|---|---|
| Linux | A systemd drop-in, one file per setting, for example `/etc/systemd/system/ollama.service.d/zz-fineprint-host.conf`. Needs `sudo` | Fineprint restarts the service |
| macOS | `launchctl setenv` | Quit and reopen Ollama |
| Windows | A user environment variable | Quit and restart Ollama |

The Ollama app on macOS and Windows has its own switches for the network, the context length and cloud models. A switch in the app wins over the setting, so the fix also says which switch to check.

### How a model is stored once

On macOS (APFS) and on Linux file systems that support it (Btrfs, XFS), the two files share their data. A change to one never changes the other. Elsewhere Fineprint makes a hard link: two names for one file. Both files must be on the same disk. If the files differ in even one byte, nothing changes. Undo gives each name its own copy again, and it needs the free space for that.

### On Linux

The Linux fixes apply when Ollama runs as the `ollama` systemd service installed by Ollama's script. If Ollama runs as a systemd user service instead, the drop-in goes to `~/.config/systemd/user/ollama.service.d/`, the commands use `systemctl --user`, and `sudo` is not needed. The `zz-` prefix makes the drop-in apply after the `override.conf` that `systemctl edit` writes. If you start `ollama serve` yourself, the fix is shown as the exact command to use instead.

### After removing a key

Make a new key at the provider first, and turn off the old one: someone may have copied it. The backup for undo still holds the old key. Delete it with `fineprint forget --keys`. If you undo the fix, the copy in the backup is deleted for you.

The history fix is computed when it is applied, so lines your shell added after the check are kept. Undo puts the keys back and keeps every line added since. If your shell rewrote the file in the meantime, for example to shorten it, undo stops and tells you where the earlier version is. Open a new terminal afterwards: a running shell may write its in-memory history back.

## Manual fixes

Everything else (llama-server and vLLM flags, LM Studio settings, moving keys out of MCP configs, rotating keys, replacing a model file) is shown as exact steps. When the program is running, Fineprint shows its own start command with the one option changed. Keys in that command are shown as `YOUR_KEY`.

## Undo in detail

| Change | Undo |
|---|---|
| A file Fineprint created | Deleted |
| A file Fineprint changed | Restored byte for byte, with its original permissions |
| File permissions | Set back to what they were |
| Two files stored once | Each name gets its own full copy again |
| One value in Fineprint's own MCP list | Set back, without touching the other values |
| An environment variable | Restored to its previous value, or removed if it was not set |
| A command (reload, restart) | Its paired undo command runs after every file is restored |

Undo stops without changing anything when a file or a setting was changed after the fix, because restoring it would lose that change, or when the backup no longer matches the hash recorded with it.

With `sudo`, Fineprint still uses the folders of the person who typed the command, and every file keeps its owner.

Fixes only write to ordinary files, never through a symbolic link. The exception is a shell history file that is itself a link, for example into a dotfiles folder: the real file is changed and the link is kept.

## From another program

`fineprint fix --format json` lists the fixes. `fineprint fix <id> --yes --format json` applies one, checks again and returns `applied[]` with `key`, `status` (`solved`, `after_restart`, `still_there` or `failed`), `backup`, `error` and `then` (what is left for the user). `fineprint undo <backup> --yes --format json` undoes it. Fields are added, never renamed or removed, within `fineprint.fix/v1`.

CI exercises apply, rollback and undo for every change kind on Linux, macOS and Windows.
