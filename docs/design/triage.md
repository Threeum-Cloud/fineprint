# Design: Fineprint Triage (planned)

Status: design, not built. This page records the plan so maintainers can shape it before any code exists.

## Problem

When a user files a bug against a local runtime, the first round of replies is usually "what version, what GPU, what settings?", and even with answers maintainers often cannot reproduce it because they do not own the reporter's hardware.

## Proposal

A free GitHub App that a runtime's maintainers may install on their repository.

1. A user runs `fineprint report --for-issue` and pastes the `evidence-record/v1` block into an issue (or the runtime's own diagnostic block, through an adapter).
2. The app reads the block, maps each finding ID to its seeded-fault fixture, and queues a reproduction on the matching cell of an open lab: OS, GPU vendor and memory class, runtime build named in the block, and the nightly build.
3. It applies one label (`reproduced: linux-nvidia`, `not reproduced`) and posts **one** comment linking the signed result; later updates edit that comment.
4. When a release claims a fix, the lab reruns the reproduction and the label becomes `fixed in <release>`.

## Constraints agreed in advance

| Area | Rule |
|---|---|
| Permissions | Issues read and write, metadata read. Nothing else. |
| Scope | Acts only in repositories that installed it. Never comments uninvited. |
| Recipes | For faults without a fixture, a user with write permission (checked through the API) may comment `/fineprint repro` with a declarative recipe: runtime build, Hugging Face model ID and revision, settings, prompt file. Arbitrary shell is never accepted. |
| Lab | Ephemeral VMs, no secrets, network only to a model mirror. Results are Sigstore-signed evidence records. |
| Data | No usernames stored; links rather than copies of discussions; any repository can opt out of indexing. |
| Formats | Accepts a runtime's own diagnostic block through an adapter, so installing it never requires changing issue templates. |

## First step

Before building, open discussions with the Ollama, llama.cpp, LM Studio, vLLM and MLX maintainers proposing the permissions and labels, and offer reproductions of open issues they choose. Their answers decide the shape.
