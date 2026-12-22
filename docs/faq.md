# FAQ

**Does Fineprint send anything anywhere?**
No, unless you pass `--verify-sources`, use `--mcp-tools` with remote MCP servers, pass `--router`, or run `fineprint update`. There is no telemetry. See [privacy.md](privacy.md).

**It says "Long prompts are cut short". Is that really a problem?**
If you only send short prompts, no. If you paste documents, use RAG or run agents, yes: the server drops the start of anything longer than the window and does not tell you. `fineprint --deep` confirms it with a real long prompt.

**Ollama is "reachable from your whole network", but I'm behind a router.**
Then the internet probably cannot reach it, but everything on your Wi-Fi (or VPN, or container network) can, and Ollama has no login. Bind it to 127.0.0.1 unless you mean to share it, and put authentication in front if you do.

**Why does Fineprint say an advisory "does not apply" when my version is affected?**
Because the conditions that make it exploitable are absent, for example the vulnerable feature is off or the server only listens on loopback. Fineprint reports advisories only when their preconditions are present, so Risky stays rare and meaningful.

**Can a website really use my Ollama?**
Yes, if `OLLAMA_ORIGINS` allows every site (`*`). Your browser runs the page's code on your computer, and from there it can reach `127.0.0.1`. The page can then use your models and read the answers. Fineprint tests this by asking as a made-up website, so the finding is not a guess.

**What does "store the context in 8 bits" cost me?**
Very little. Ollama says the loss in precision is very small, and the context takes about half the memory. If you see a difference, `fineprint undo` puts it back.

**Why "matches source" and never "safe"?**
A hash match proves you have the publisher's bytes, not that the publisher's file is harmless. Fineprint says what it can prove.

**My runtime uses a custom port.**
`fineprint --endpoint http://127.0.0.1:9000`. Fineprint works out which runtime answers there.

**Can Fineprint fix things on a server I reach over SSH?**
Run Fineprint on that machine. It only ever inspects the computer it runs on.

**Does Fineprint need MindYard or any account?**
No. It is complete on its own. One kind of finding (a model that does not fit your GPU) lists a hosted option last among its next steps; `--no-suggestions` hides it.

**Which platforms are supported?**
macOS (Apple Silicon and Intel), Linux (x86-64 and arm64) and Windows (x86-64 and arm64). CI runs the full test suite on all three systems.
