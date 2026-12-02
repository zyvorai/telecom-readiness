# Integration export (proposed format v1.0)

> **Status: proposed.** This document describes a format that telecom-readiness
> writes today but that GuestKit, Scout, Kairon, Netra and Atlas do not consume
> yet. It is published so those tools can review it; field names may change
> before `status` becomes `stable`. The normal report JSON (`scan --out`) is
> unaffected and stays backward compatible.

Produce it with:

```bash
telecom-readiness scan --inventory inventory.json --format integration > findings.json
# or alongside a normal report
telecom-readiness scan --inventory inventory.json --out report.json --export findings.json
```

It is also served at `/export.json` by `telecom-readiness serve`.

## Why a separate document

The report is written for people: one finding per rule, with affected entities
as plain strings. Other tools need to know *what kind* of entity each one is,
which findings are about missing data, and who is expected to act. The export
adds exactly that and leaves out Ready findings.

## Top level

| Field | Type | Meaning |
| --- | --- | --- |
| `format` | string | Always `zyvor.telecom-readiness.findings`. Consumers must check it. |
| `version` | string | `MAJOR.MINOR`, currently `1.0`. See [Versioning](#versioning). |
| `status` | string | `proposed` until the consuming tools sign off, then `stable`. |
| `generator` | object | `name` (`telecom-readiness`) and `version` (e.g. `v0.4.0`). |
| `generated_at` | string | RFC 3339 timestamp, UTC. |
| `target` | string | The inventory's `estate` name. |
| `score` | int | Same 0-100 score as the report. |
| `worst` | string | `Ready`, `Review` or `Blocked`. |
| `counts` | object | `ready`, `review`, `blocked` finding counts (all findings, including Ready). |
| `findings` | array | Non-Ready findings only, see below. Always present (may be empty). |
| `targets` | array | One entry per affected entity, see below. Always present. |
| `waves` | array | Migration waves, same shape as the report's `waves` (omitted when there are no VNFs). |
| `tools` | object | Tool name → IDs of findings routed to it. |

## `findings[]`

| Field | Type | Meaning |
| --- | --- | --- |
| `id` | string | Rule ID, see [rules.md](rules.md). Stable across versions. |
| `severity` | string | `Review` or `Blocked`. |
| `category`, `title`, `description`, `remediation` | string | As in the report. Human text, not for parsing. |
| `targets` | array of refs | Affected entities (may be empty). |
| `estate_wide` | bool | Present and true when the finding names no entity (for example "no sites reported"). |
| `missing_data` | bool | True when at least part of the finding is "not reported". Collecting data (Scout) may change the result. |
| `tools` | string[] | Tools expected to act. |

A **ref** is `{"kind": ..., "name": ...}`, with `host` added for NICs:

| `kind` | `name` | Notes |
| --- | --- | --- |
| `host` | host name | |
| `nic` | NIC name | `host` holds the host name (from `host/nic` in the report) |
| `vnf` | VNF name | |
| `storage` | backend name | |
| `slice` | slice name | |
| `latency_target` | target name | |
| `other` | the raw string | anything the exporter could not type, e.g. `vnf → dependency` pairs |

Names win in that order if an inventory reuses one name for different kinds.

## `targets[]`

Each affected entity once: the ref fields, `worst` (its worst severity) and
`findings` (IDs). This is the per-host / per-VNF work list.

## Tool routing

| Tool | Gets | Rationale |
| --- | --- | --- |
| `guestkit` | `vnf-guest-*`, `vnf-os-*`, `vnf-security-*`, `guest-agent-*` | guest conversion: drivers, OS, agents, vTPM / Secure Boot |
| `netra` | `ebpf-*` | eBPF observability |
| `atlas` | `storage-*`, `dr-*` | storage and replication |
| `kairon` | everything else except `host-001` | placement and host tuning |
| `scout` | `host-001` and every finding with `missing_data: true` (in addition to the above) | discovery fills "not reported" data |

Routing is advisory: a consumer may ignore findings it does not handle.

## Example (shortened)

From `telecom-readiness scan --inventory examples/inventory.json --format integration`:

```json
{
  "format": "zyvor.telecom-readiness.findings",
  "version": "1.0",
  "status": "proposed",
  "generator": { "name": "telecom-readiness", "version": "v0.4.0" },
  "generated_at": "2026-12-02T14:24:51Z",
  "target": "metro-east-5g-core",
  "score": 44,
  "worst": "Blocked",
  "counts": { "ready": 6, "review": 25, "blocked": 11 },
  "findings": [
    {
      "id": "hw-sriov-001",
      "severity": "Review",
      "category": "Hardware / Networking",
      "title": "SR-IOV capable NICs present but not fully configured",
      "description": "core-review-02: SR-IOV capable but no VFs created on ens2f0.",
      "remediation": "Enable SR-IOV in BIOS/firmware, create VFs (sriov_numvfs), ...",
      "targets": [ { "kind": "host", "name": "core-review-02" } ],
      "missing_data": false,
      "tools": [ "kairon" ]
    }
  ],
  "targets": [
    { "kind": "host", "name": "urllc-edge-03", "worst": "Blocked",
      "findings": [ "dpdk-001", "hugepages-001", "ran-rt-001", "capacity-001" ] }
  ],
  "waves": [
    { "number": 1, "vnfs": [ "vudm", "vdu-cell-17", "vfw-legacy" ],
      "risk": "high", "risk_score": 98, "blocked": 11, "review": 13 }
  ],
  "tools": {
    "atlas": [ "storage-001", "storage-002" ],
    "guestkit": [ "vnf-guest-001", "vnf-os-001" ],
    "kairon": [ "hw-sriov-001", "dpdk-001" ],
    "netra": [ "ebpf-001", "ebpf-002" ],
    "scout": [ "hw-iommu-001", "hugepages-002" ]
  }
}
```

## Versioning

- **Minor** (`1.0` → `1.1`): new optional fields, new `kind` or tool values,
  new rule IDs. Consumers must ignore unknown fields and values.
- **Major** (`1.x` → `2.0`): removing or renaming a field or changing its
  meaning. Consumers must reject a major version they don't know.
- Rule IDs are never reused for a different check.
- While `status` is `proposed`, a major change may still happen without a
  deprecation period; it will be called out in the release notes.
