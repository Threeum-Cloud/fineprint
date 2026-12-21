# Example issue body

This is what a user pastes into a runtime's GitHub issue after running `fineprint report --for-issue` on the demo machine. Everything in the block is listed in [docs/evidence-record-v1.md](../docs/evidence-record-v1.md).

---

**What happened:** My model ignores the start of long documents.

<!-- fineprint:evidence-record/v1 -->
```json
{
  "schema": "evidence-record/v1",
  "tool": {
    "name": "fineprint",
    "version": "0.1.0"
  },
  "created": "2026-12-20",
  "kind": "issue",
  "method": "fineprint check",
  "hardware": {
    "os": "linux",
    "arch": "amd64",
    "gpu_vendor": "nvidia",
    "gpu_memory": "0-8GB",
    "ram": "24-48GB"
  },
  "runtimes": [
    {
      "kind": "llama.cpp-rpc",
      "version": "unknown"
    },
    {
      "kind": "ollama",
      "version": "0.13.4"
    }
  ],
  "findings": [
    {
      "id": "adv-01",
      "severity": "risky"
    },
    {
      "id": "adv-02",
      "severity": "risky"
    },
    {
      "id": "disk-01",
      "severity": "attention"
    },
    {
      "id": "drv-01",
      "severity": "attention"
    },
    {
      "id": "exposure-01",
      "severity": "risky"
    },
    {
      "id": "exposure-02",
      "severity": "risky"
    },
    {
      "id": "fit-01",
      "severity": "attention"
    },
    {
      "id": "mcp-01",
      "severity": "attention"
    },
    {
      "id": "prov-01",
      "severity": "attention"
    },
    {
      "id": "prov-02",
      "severity": "attention"
    },
    {
      "id": "prov-05",
      "severity": "attention"
    },
    {
      "id": "secret-01",
      "severity": "risky"
    },
    {
      "id": "secret-02",
      "severity": "risky"
    },
    {
      "id": "spill-01",
      "severity": "attention"
    },
    {
      "id": "trunc-01",
      "severity": "attention"
    }
  ],
  "result": "6 risky, 9 need attention"
}
```
<!-- /fineprint:evidence-record/v1 sha256:c9458f5dfc36c4b0902a627255d88f48334a4ccb08f8638455311dd7fc193f43 -->
