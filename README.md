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

# Assess a real inventory file (JSON); try the bundled example
./bin/telecom-readiness scan --inventory examples/inventory.json --out report.json
```

Requires Go 1.22+. No `make`? `go build -o bin/telecom-readiness .` does the same.

### CLI

```
telecom-readiness scan --demo [--out report.json]
telecom-readiness scan --inventory file.json [--out report.json] [--format text|json] [--fail-on blocked|review]
telecom-readiness version
```

| Flag | Meaning |
| --- | --- |
| `--demo` | Built-in sample assessment (static, same output every release). |
| `--inventory file` | Assess an inventory JSON file. |
| `--out file` | Also write the report as JSON. |
| `--format text\|json` | Stdout format. `json` keeps stdout pure JSON for piping. |
| `--fail-on blocked\|review` | Exit 3 if any finding is at least that severe. Handy in CI. |

`scan` needs `--demo` or `--inventory` (it no longer silently runs the demo). Exit codes: `0` ok, `1` unreadable or invalid inventory / output error, `2` usage error, `3` `--fail-on` threshold reached.

## Inventory format

The inventory is a single JSON object describing the estate. Everything except at least one host, VNF or storage entry is optional, and **anything you leave out is reported as "not reported" (Review), never as Ready**. A field set to `false`/`0` is a real answer; an absent field means "unknown". Unknown extra fields are ignored, so you can carry your own metadata. Malformed JSON, wrong types, negative counts, duplicate names and dangling host references are rejected with a message naming the line or field, and a non-zero exit.

See [`examples/inventory.json`](examples/inventory.json) for a complete file that produces Ready, Review and Blocked findings.

```json
{
  "schema_version": 1,
  "estate": "metro-east-5g-core",
  "source_platform": "VMware",
  "hosts": [ { "name": "edge-01", "nics": [ { "name": "ens1f0" } ] } ],
  "vnfs": [ { "name": "vupf" } ],
  "storage": [ { "name": "nvme-local", "type": "nvme" } ],
  "latency_targets": [ { "name": "urllc-slice", "max_latency_us": 500, "hosts": ["edge-01"] } ]
}
```

### Field reference

**Top level**

| Field | Type | Notes |
| --- | --- | --- |
| `schema_version` | int | Optional. Currently `1`. |
| `estate` | string | Report name. Falls back to the file path. |
| `source_platform` | string | Estate-wide source, e.g. `VMware`, `OpenStack`. |
| `hosts`, `vnfs`, `storage` | arrays | At least one of the three must be non-empty. |
| `latency_targets` | array | Optional URLLC / latency objectives. |

**`hosts[]`** (names must be unique)

| Field | Type | Used by |
| --- | --- | --- |
| `name` | string, required | all |
| `platform` | string | `host-001` (e.g. `VMware ESXi 7.0`, `OpenStack Nova`) |
| `cpu.model`, `cpu.cores`, `cpu.sockets` | string, int, int | `host-001` |
| `numa_nodes` | int | `host-001`, `latency-003` |
| `hugepages.count_2m`, `hugepages.count_1g` | int | `hugepages-001` |
| `isolcpus`, `nohz_full` | string | `latency-001`. CPU list such as `"4-31"`. `""`, `"none"` or `"-"` means *reported as not configured*. |
| `irq_affinity_configured` | bool | `latency-002` |
| `kernel_version` | string | `host-001`, `ebpf-001` (e.g. `5.14.0-362.el9.x86_64`) |
| `btf_present` | bool | `ebpf-001` |
| `ebpf_capabilities` | string[] | `ebpf-002`. Names such as `bpf` (or `cap_bpf`), `xdp`, `tc`, `kprobe`. `[]` means none; absent means unknown. |
| `nics` | array | see below |

**`hosts[].nics[]`** (names unique per host)

| Field | Type | Used by |
| --- | --- | --- |
| `name` | string, required | all |
| `vendor`, `model`, `driver` | string | `dpdk-001` (`mlx5_core`/`mlx4_core` run bifurcated, no rebind needed) |
| `sriov_capable` | bool | `hw-sriov-001` |
| `sriov_max_vfs`, `sriov_vfs_created` | int | `hw-sriov-001` (created must not exceed max) |
| `dpdk_supported` | bool | `dpdk-001` |
| `dpdk_bound_driver` | string | `dpdk-001` (`vfio-pci`, `uio_pci_generic`, `igb_uio`, `uio`) |
| `numa_node` | int | `latency-003` (must be below the host's `numa_nodes`) |
| `speed_gbps` | int | informational |

**`vnfs[]`** (names unique)

| Field | Type | Used by |
| --- | --- | --- |
| `name` | string, required | all |
| `type` | string | informational (`vEPC`, `vIMS`, `vUPF`, ...) |
| `guest_os` | string | `vnf-os-001` |
| `driver_model` | string | `vnf-guest-001`: `virtio*`, `sriov*`, `passthrough` are fine; `vmxnet3`, `pvscsi`, `e1000`, `vendor_pv`, ... are vendor paravirtual |
| `tpm`, `secure_boot` | bool | `vnf-security-001` |
| `compliance_required` | bool | turns a disabled TPM / Secure Boot into Blocked |
| `depends_on` | string[] | `vnf-deps-001`. Names of other VNFs. Absent means no dependencies. |

**`storage[]`** (names unique)

| Field | Type | Used by |
| --- | --- | --- |
| `name` | string, required | all |
| `type` | string | `storage-002/003`: `nvme`, `ceph` (`ceph-rbd`), `zfs`, `iscsi`, `fc`, `nfs`, `vmfs`, ... |
| `multipath` | bool | `storage-002` |
| `latency_class` | string | `storage-001`: `low` (or `ultra-low`), `medium`, `high` |

**`latency_targets[]`**

| Field | Type | Notes |
| --- | --- | --- |
| `name` | string, required | e.g. `urllc-slice` |
| `max_latency_us` | int > 0 | Targets of **1000 µs or less are URLLC-critical**. |
| `hosts` | string[] | Host names the target covers. Empty means every host. Must exist in `hosts`. |

## How scoring works

Each rule emits one finding for the whole estate. A finding's severity is the **worst** status of any host, NIC, VNF or backend it covers, and the offenders are listed under `affected`.

- Each finding earns points: **Ready 100, Review 50, Blocked 0**.
- The score is the average over all findings, rounded to the nearest integer (0-100).
- If any finding is **Blocked**, the score is **capped at 69**, so a single blocker can never hide behind lots of green checks.
- The summary sentence follows the worst status: blockers (with their categories), else review items, else "ready".

The JSON report keeps the original `target`, `score`, `findings[]` (`id`, `severity`, `category`, `title`, `description`, `remediation`) and `summary`, and adds `counts` (`ready`/`review`/`blocked`) and, on non-Ready findings, `affected`.

## Rules

Hosts on a URLLC-critical latency target (see above) get stricter treatment: a hard shortfall is **Blocked** there and **Review** elsewhere. Missing data is always **Review**.

| ID | Category | Ready when | Review when | Blocked when |
| --- | --- | --- | --- | --- |
| `host-001` | Hardware / Hosts | CPU model/cores, NUMA nodes, kernel, platform all reported | any of them missing | never |
| `hw-sriov-001` | Hardware / Networking | each host has an SR-IOV capable NIC with VFs created | capability or VF count not reported; capable but 0 VFs; no NICs; no capable NIC on a non-critical host | no SR-IOV capable NIC on a URLLC-critical host |
| `dpdk-001` | High-performance Networking | a DPDK-supported NIC bound to vfio/uio (or mlx5/mlx4) per host | support not reported; supported but not bound; no NICs | no DPDK-supported NIC on a URLLC-critical host |
| `hugepages-001` | High-performance Networking | 1G or 2M huge pages allocated | not reported; none allocated on a non-critical host | none allocated on a URLLC-critical host |
| `vnf-guest-001` | NFV / Guest | `virtio`, `sriov-vf` or passthrough drivers | vendor paravirtual (vmxnet3, pvscsi, e1000...), unknown or missing driver model | never |
| `vnf-os-001` | NFV / Guest | recognised Linux guest OS | missing, Windows or unrecognised OS | never |
| `vnf-security-001` | NFV / Guest | TPM and Secure Boot both on | either off or not reported | either off on a `compliance_required` VNF |
| `vnf-deps-001` | NFV / Dependencies | all `depends_on` resolve and are acyclic (suggests migration waves) | `depends_on` names a VNF not in the inventory | circular dependency |
| `latency-001` | URLLC / Latency | `isolcpus` and `nohz_full` set on hosts in scope | not reported; not configured on a non-critical host | not configured on a URLLC-critical host |
| `latency-002` | URLLC / Latency | IRQ affinity configured | not reported; not configured on a non-critical host | not configured on a URLLC-critical host |
| `latency-003` | URLLC / Latency | NUMA node count known, and NIC `numa_node` known on multi-node hosts | anything missing | never |
| `latency-004` | URLLC / Latency | `latency_targets` declared with `max_latency_us` | none declared (all hosts checked, none critical) or a target without `max_latency_us` | never |
| `ebpf-001` | Observability | kernel >= 5.10 with BTF | kernel 4.18-5.9 (vendor backports?), no BTF, or kernel/BTF not reported | kernel older than 4.18 |
| `ebpf-002` | Observability | `bpf` (or `cap_sys_admin`), `xdp` and `tc` available | any missing or capabilities not reported | never |
| `storage-001` | Storage | every backend `low` latency | `medium`/`high`, or not reported | never |
| `storage-002` | Storage | block backends (NVMe, NVMe-oF, FC, iSCSI) have multipath on; Ceph/ZFS/NFS need none | multipath off or not reported; type missing | never |
| `storage-003` | Storage | NVMe, Ceph or ZFS (natively managed by Atlas) | any other or unreported type (conversion needed) | never |

"In scope" for `latency-*` means hosts named by a latency target (or every host if a target names none, or if no targets exist).

## Development

```bash
make check      # gofmt check, go vet, go test ./...
# or without make:
gofmt -l . && go vet ./... && go test ./...
```

Layout: `internal/inventory` (schema, parser, validation), `internal/rules` (rules engine), `internal/report` (findings, scoring, output, demo), `internal/cli` (flags and exit codes).

## Limitations

- The tool reads the inventory you give it; it does not collect data from hosts yet.
- Rules are estate-level and host-granular. They do not yet model per-VNF placement (e.g. NUMA alignment of a VNF's vCPUs with its VF) or MANO descriptors.
- The URLLC threshold (1000 µs) and the eBPF kernel floor (5.10) are fixed in code for now.
- `--demo` is a static sample and does not run the rules engine.

## Status

Early public preview. The inventory parser and rules engine are in; collectors, per-VNF placement checks and MANO import are next. Contributions welcome.

Part of the Zyvor open infrastructure stack — https://zyvor.dev
