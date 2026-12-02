# Zyvor Telecom Readiness

**Know every blocker before you migrate telco workloads.**

Telecom Readiness is a lightweight, offline assessment tool for telecommunications operators planning migrations of NFV / VNF workloads (and future CNF) from proprietary platforms (VMware, legacy OpenStack, vendor appliances) to open infrastructure: **FluxVM**, **Kairon**, **Netra**, **Atlas** and the rest of the Zyvor stack.

It evaluates hardware (SR-IOV, DPDK, huge pages, CPU pinning, NUMA), networking (latency, QoS, eBPF readiness), software (existing MANO, VNF compatibility), and operational readiness. Results are Ready / Review / Blocked with clear explanations and migration wave suggestions.

**One Go binary. No agents. Files stay local. Demo mode works out of the box.**

## Quickstart

```bash
git clone https://github.com/zyvorai/telecom-readiness.git
cd telecom-readiness
make build

# Run a safe demo assessment (no privileges required)
./bin/telecom-readiness scan --demo

# Or against a real inventory file (JSON)
./bin/telecom-readiness scan --inventory inventory.json --out report.json
```

Requires Go 1.22+.

## What it checks (initial set)

- High-performance networking: SR-IOV capable NICs, DPDK compatibility, hugepages
- Latency profile: URLLC readiness, CPU isolation, IRQ affinity
- NFV-specific: VNF guest OS, VirtIO vs vendor drivers, TPM/SecureBoot for compliance
- eBPF / observability: Netra-ready kernel and capabilities
- Storage: low-latency volumes, multipath, Ceph/ZFS readiness (ties to Atlas)
- Estate-level: dependency mapping, migration waves, risk scoring

## Status

Early public preview. Rules and parsers are expanding. Contributions welcome.

Part of the Zyvor open infrastructure stack — https://zyvor.dev
