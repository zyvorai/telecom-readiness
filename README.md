<div align="center">

<img src="docs/assets/hero.svg" width="100%" alt="Telecom Readiness: know every blocker before you migrate. Offline assessment for NFV and VNF estates.">

[![Release](https://img.shields.io/github/v/release/zyvorai/telecom-readiness?label=release&color=0071e3)](https://github.com/zyvorai/telecom-readiness/releases)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache_2.0-0071e3)](LICENSE)

[Quickstart](#quickstart) &nbsp;·&nbsp; [Reference](docs/reference.md) &nbsp;·&nbsp; [Rules](docs/rules.md)

</div>

**A migration verdict for each NFV workload, with the reason written next to it.**

An offline assessment tool for telecom operators planning migrations of NFV / VNF workloads from proprietary platforms (VMware, legacy OpenStack, vendor appliances) to open infrastructure. Results are Ready, Review or Blocked, with explanations and migration waves.

## Quickstart

Requires Go 1.22+.

```bash
git clone https://github.com/zyvorai/telecom-readiness.git
cd telecom-readiness
make build

./bin/telecom-readiness scan --demo                                   # static sample
./bin/telecom-readiness scan --inventory examples/inventory.json     # run the rules
./bin/telecom-readiness serve --inventory examples/inventory.json    # http://127.0.0.1:8080/
```

No `make`? `go build -o bin/telecom-readiness .` does the same. `serve` has no authentication: keep it on localhost or a trusted network.

## What you get

<table>
<tr>
<td width="33%" valign="top">

**Telco rules**

SR-IOV, DPDK, huge pages, CPU isolation, NUMA, PTP timing, 5G slices, storage latency and DR hints. [Rules](docs/rules.md)

</td>
<td width="33%" valign="top">

**Unknown is never Ready**

Anything the inventory leaves out is reported as Review.

</td>
<td width="33%" valign="top">

**Importers**

OpenStack, SOL006 VNFDs, RVTools CSV, KubeVirt, Ansible facts and a host CSV. [Importing](docs/reference.md#importing-existing-data)

</td>
</tr>
<tr>
<td width="33%" valign="top">

**Estate planning**

Migration waves with a risk score, capacity headroom per host and a per-host drill-down.

</td>
<td width="33%" valign="top">

**Reports**

Text, JSON, Markdown and self-contained HTML; `diff` between two assessments, with CI exit codes.

</td>
<td width="33%" valign="top">

**Offline**

One Go binary. It reads the inventory you give it and does not collect data from hosts yet.

</td>
</tr>
</table>

The integration export for other Zyvor tools is a proposed format and may change. [Integration](docs/integration.md)

## How it works

```mermaid
flowchart LR
  I([Inventory JSON, or importers:<br/>OpenStack · SOL006 · RVTools · KubeVirt]) --> R[Telco rules]
  R --> V{Ready · Review · Blocked}
  V --> W[Migration waves<br/>capacity headroom]
  V --> O[Text · JSON · Markdown · HTML<br/>diff with CI exit codes]
```

## Documentation

| Topic | Pages |
|---|---|
| Reference | [Commands, inventory format and importers](docs/reference.md) |
| Rules | [Rule catalog](docs/rules.md) · [Scoring](docs/reference.md#how-scoring-works) |
| Integration | [Export format](docs/integration.md) |
| Project | [Limitations](docs/reference.md#limitations) · [Contributing](CONTRIBUTING.md) |

## License

[Apache License 2.0](LICENSE).
