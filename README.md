<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/social/telecom-readiness-banner-dark.png">
  <img src="docs/social/telecom-readiness-banner-light.png" width="840" alt="Telecom Readiness: know every blocker before you migrate. Offline assessment for NFV and VNF estates.">
</picture>

[![Release](https://img.shields.io/github/v/release/zyvorai/telecom-readiness?label=release&color=0071e3)](https://github.com/zyvorai/telecom-readiness/releases)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache_2.0-0071e3)](LICENSE)

[Quickstart](#quickstart) &nbsp;·&nbsp; [Reference](docs/reference.md) &nbsp;·&nbsp; [Rules](docs/rules.md)

</div>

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

| Feature | What it does |
|---|---|
| **Telco rules** | SR-IOV, DPDK, huge pages, CPU isolation, NUMA, PTP timing, 5G slices, storage latency and DR hints. [Rules](docs/rules.md) |
| **Unknown is never Ready** | Anything the inventory leaves out is reported as Review. |
| **Importers** | OpenStack, SOL006 VNFDs, RVTools CSV, KubeVirt, Ansible facts and a host CSV. [Importing](docs/reference.md#importing-existing-data) |
| **Estate planning** | Migration waves with a risk score, capacity headroom per host and a per-host drill-down. |
| **Reports** | Text, JSON, Markdown and self-contained HTML; `diff` between two assessments, with CI exit codes. |
| **Offline** | One Go binary. It reads the inventory you give it and does not collect data from hosts yet. |

The integration export for other Zyvor tools is a proposed format and may change. [Integration](docs/integration.md)

## Documentation

| Topic | Pages |
|---|---|
| Reference | [Commands, inventory format and importers](docs/reference.md) |
| Rules | [Rule catalog](docs/rules.md) · [Scoring](docs/reference.md#how-scoring-works) |
| Integration | [Export format](docs/integration.md) |
| Project | [Limitations](docs/reference.md#limitations) · [Contributing](CONTRIBUTING.md) |

## License

[Apache License 2.0](LICENSE).
