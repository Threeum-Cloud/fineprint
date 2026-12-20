# Example issue body

This is what a user pastes into a runtime's GitHub issue after running `aidoctor report --for-issue` on the demo machine. Everything in the block is listed in [docs/evidence-record-v1.md](../docs/evidence-record-v1.md).

---

**What happened:** My model ignores the start of long documents.

<!-- aidoctor:evidence-record/v1 -->
```json
{
  "schema": "evidence-record/v1",
  "tool": {
    "name": "aidoctor",
    "version": "0.1.0"
  },
  "created": "2026-12-20",
  "kind": "issue",
  "method": "aidoctor check",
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
      "id": "exposure-01",
      "severity": "risky"
    },
    {
      "id": "exposure-02",
      "severity": "risky"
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
  "result": "6 risky, 5 need attention"
}
```
<!-- /aidoctor:evidence-record/v1 sha256:91061ed858b16ee97b83916d275db96283a137a6bfd4ef2f7b9fa26808886e78 -->
