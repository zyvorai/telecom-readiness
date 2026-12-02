# Zyvor Telecom Readiness


**Know every blocker before you migrate telco workloads.**

Telecom Readiness is a lightweight, offline assessment tool for telecommunications operators planning migrations of NFV / VNF workloads (and future CNF) from proprietary platforms (VMware, legacy OpenStack, vendor appliances) to open infrastructure: **FluxVM**, **Kairon**, **Netra**, **Atlas** and the rest of the Zyvor stack.

It evaluates hardware (SR-IOV, DPDK, huge pages, CPU pinning, NUMA), networking (latency, QoS, eBPF readiness), software (existing MANO, VNF compatibility), and operational readiness. Results are Ready / Review / Blocked with clear explanations and migration wave suggestions.

**One Go binary. No agents. Files stay local. Demo mode works out of the box.**

## What it checks

- High-performance networking: SR-IOV capable NICs and VF headroom, DPDK compatibility and versions, hugepages, IOMMU, data-plane MTU
- Latency profile: URLLC readiness, CPU isolation, IRQ affinity, CPU pinning and SMT siblings, frequency governor / C-states
- NUMA awareness: VNF vCPUs on the same NUMA node as their VFs, passthrough NICs and vhost-user ports
- 5G: network slice readiness (SST, serving VNFs, URLLC placement) and PTP time sync for RAN hosts
- NFV-specific: VNF guest OS, VirtIO vs vendor drivers, TPM/SecureBoot for compliance
- eBPF / observability: Netra-ready kernel and capabilities
- Storage: low-latency volumes, multipath, Ceph/ZFS readiness (ties to Atlas), VNF-to-backend latency fit
- Estate-level: dependency mapping, migration waves, multi-site DR hints, risk scoring

## Quickstart

```bash
git clone https://github.com/zyvorai/telecom-readiness.git
cd telecom-readiness
make build

# Run a safe demo assessment (no privileges required)
./bin/telecom-readiness scan --demo

# Assess a real inventory file (JSON); try the bundled example
./bin/telecom-readiness scan --inventory examples/inventory.json --out report.json

# Shareable summaries
./bin/telecom-readiness scan --inventory examples/inventory.json --format markdown > report.md
./bin/telecom-readiness scan --inventory examples/inventory.json --out report.html

# Start from what you already have: OpenStack exports or SOL006 VNF descriptors
./bin/telecom-readiness import --from openstack --in servers.json --hypervisors hypervisors.json --out inventory.json
./bin/telecom-readiness import --from vnfd --in examples/vnfd/upf_vnfd.yaml --out vnfs.json
```

Requires Go 1.22+. No `make`? `go build -o bin/telecom-readiness .` does the same.

### CLI

```
telecom-readiness scan --demo [--out report.json]
telecom-readiness scan --inventory file.json [--out report.json] [--format text|json|markdown|html] [--fail-on blocked|review]
telecom-readiness import --from openstack --in servers.json [--hypervisors hypervisors.json] [--estate name] [--merge base.json] [--out inventory.json]
telecom-readiness import --from vnfd --in vnfd.yaml [--in more.json ...] [--estate name] [--merge base.json] [--out inventory.json]
telecom-readiness version
```

| Flag | Meaning |
| --- | --- |
| `--demo` | Built-in sample assessment (static, same output every release). |
| `--inventory file` | Assess an inventory JSON file. |
| `--out file` | Also write the report to a file. The format follows the extension: `.md`/`.markdown` Markdown, `.html`/`.htm` HTML, `.txt` text, anything else JSON (as before). |
| `--format text\|json\|markdown\|html` | Stdout format (default `text`). Non-text formats keep stdout clean for piping. |
| `--fail-on blocked\|review` | Exit 3 if any finding is at least that severe. Handy in CI. |

**Markdown** is GitHub-flavoured: a score line, a findings table and a "Findings to address" section (Blocked first) that you can paste into an issue or wiki. **HTML** is one self-contained file with inline CSS and no external assets or scripts; all report text is HTML-escaped. The `text` and `json` outputs are unchanged.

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
| `slices` | array | Optional 5G network slices (see below). |
| `sites` | array | Optional sites (`name`, `role` such as `primary`, `dr`, `edge`) for DR hints. When declared, every `site`/`dr_site`/`replication_site` reference must exist. |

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
| `site` | string | `dr-001` |
| `kernel_cmdline` | string | Contents of `/proc/cmdline`. Fills `isolcpus`, `nohz_full`, huge pages (`hugepagesz=`/`hugepages=`), `max_cstate` (`intel_idle.max_cstate`, `processor.max_cstate`, `idle=poll`) and IOMMU state (`intel_iommu=on/off`, `amd_iommu=off`; AMD defaults to on) **only when those are not reported explicitly**. A parameter missing from the cmdline stays "not reported". |
| `iommu_enabled` | bool | `hw-iommu-001` |
| `smt_enabled` | bool | `cpu-pin-001` |
| `cpu_governor` | string | `cpu-power-001` (`performance`, `powersave`, `schedutil`, ...) |
| `max_cstate` | int | `cpu-power-001` |
| `dpdk_version` | string | `dpdk-002`: host data plane (OVS-DPDK), e.g. `23.11.2` |
| `time_sync.protocol`, `.ptp_profile`, `.synced` | string, string, bool | `timing-001` (`ptp`/`linuxptp`, `ntp`, `chrony`, `none`; profile e.g. `G.8275.1`) |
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
| `mtu` | int 68-65535 | `net-mtu-001` |
| `sriov_vfs_in_use` | int | `hw-sriov-002` (if absent, counted from VNF interfaces that reference this NIC) |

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
| `host` | string | Placement: name of the host it runs on. `numa-001`, `slice-001`, `dr-001` and others. |
| `image`, `flavor` | string | informational (filled by importers) |
| `vcpus` | int | informational |
| `numa_node` | int | `numa-001`: host NUMA node of the VNF's vCPUs and memory (must be below the host's `numa_nodes`) |
| `cpu_policy` | string | `cpu-pin-001`: `dedicated` (or `static`/`pinned`) or `shared` (`dynamic`); same meaning as Nova `hw:cpu_policy` |
| `cpu_thread_policy` | string | `cpu-pin-001`: `isolate`, `require`, `prefer` (Nova `hw:cpu_thread_policy`) |
| `pinned_cpus` | string | `cpu-pin-001`: host CPU list, e.g. `"4-11"` |
| `mem_page_size` | string | informational (`1G`, `2M`, `large`, `small`) |
| `interfaces[]` | array | `numa-001`, `hw-sriov-002`, `net-mtu-001`: `name` (required, unique), `type` (`virtio`, `vhost-user`, `sriov-vf`, `pci-passthrough`, `e1000`, ...; OpenStack vnic types `normal`, `direct`, `direct-physical`, `macvtap`, `vdpa` are understood), `host_nic` (a NIC on the VNF's host), `numa_node` (overrides the NIC's), `mtu`. Absent means "not reported"; `[]` means no interfaces. |
| `slices` | string[] | `slice-001`: names from `slices[]` this VNF serves |
| `latency_sensitive` | bool | Overrides the derived value (see Rules) |
| `dpdk_version` | string | `dpdk-002`: DPDK inside the guest |
| `storage_backend` | string | `storage-004`: name from `storage[]` |
| `dr_strategy`, `dr_site` | string | `dr-001`: `active-active`, `active-standby`, `backup-restore` or `none`; DR site name |

**`storage[]`** (names unique)

| Field | Type | Used by |
| --- | --- | --- |
| `name` | string, required | all |
| `type` | string | `storage-002/003`: `nvme`, `ceph` (`ceph-rbd`), `zfs`, `iscsi`, `fc`, `nfs`, `vmfs`, ... |
| `multipath` | bool | `storage-002` |
| `latency_class` | string | `storage-001`, `storage-004`: `low` (or `ultra-low`), `medium`, `high` |
| `p99_latency_us` | int | Measured p99. Derives the class when `latency_class` is absent (<= 1000 µs low, <= 10000 medium, else high) and flags a declared `low` class that measures above 1000 µs. |
| `replication`, `replication_site` | string | `dr-001`: `sync`, `async` or `none`; target site |

**`latency_targets[]`**

| Field | Type | Notes |
| --- | --- | --- |
| `name` | string, required | e.g. `urllc-slice` |
| `max_latency_us` | int > 0 | Targets of **1000 µs or less are URLLC-critical**. |
| `hosts` | string[] | Host names the target covers. Empty means every host. Must exist in `hosts`. |

**`slices[]`** (names unique)

| Field | Type | Notes |
| --- | --- | --- |
| `name` | string, required | referenced by `vnfs[].slices` |
| `sst` | int 1-255 | Slice/Service Type (3GPP TS 23.501): 1 eMBB, 2 URLLC, 3 MIoT, 4 V2X, 5 HMTC; 128-255 operator-specific |
| `sd` | string | Slice Differentiator, informational |
| `latency_target` | string | name from `latency_targets[]` |

## Importing from OpenStack and ETSI NFV descriptors

`import` writes a regular inventory that you can scan straight away, extend by hand, or `--merge` into an existing inventory (existing hosts win; a VNF present in both is an error). Converters only map fields the source actually contains; everything else stays unreported and shows up as Review, so nothing is assumed Ready.

### `--from openstack`

| Input | Supported files |
| --- | --- |
| `--in` (servers, required) | `openstack server list --long -f json`; a JSON array of `openstack server show <id> -f json` objects; or the Nova API body of `GET /servers/detail` (`{"servers": [...]}`, microversion 2.47+ to include flavor extra specs). |
| `--hypervisors` (optional) | `openstack hypervisor list --long -f json`; an array of `openstack hypervisor show` objects; or `GET /os-hypervisors/detail` (`{"hypervisors": [...]}`). |

Mapped: server name → VNF `name`; compute host (`Host`, `OS-EXT-SRV-ATTR:host`, `compute_host`) → `host`; image and flavor names; flavor `vcpus`; extra specs `hw:cpu_policy`, `hw:cpu_thread_policy`, `hw:mem_page_size`, `hw:tpm_version` (sets `tpm: true`) and `os:secure_boot` (`required` / `disabled`). Hypervisors: service host name, hypervisor type (into `platform`) and, where `cpu_info` is present (Nova microversions before 2.88), CPU vendor/model and NUMA cell count. Deleted servers are skipped, and duplicate names get the server ID appended.

Not mapped: guest OS, NIC/VF details, port vnic types, NUMA placement and kernel settings aren't in these exports. Host and placement need admin credentials (`Host` is empty otherwise). CPU cores/sockets are not taken from `cpu_info` because libvirt reports them per NUMA cell. Availability zones are not treated as sites.

Examples: `examples/openstack/server-list.json`, `servers-detail.json`, `hypervisors.json`.

### `--from vnfd`

ETSI NFV **SOL006** VNF descriptors (YANG data) in YAML or JSON, as produced by OSM Release NINE and later. Accepted top-level shapes: `vnfd: {...}` or a list, `etsi-nfv-vnfd:vnfd`, or `nfv: {vnfd: [...]}`. `--in` can be repeated. Each VDU becomes one VNF named `<vnfd id>/<vdu id>`.

Mapped: `product-name` → `type`; `sw-image-desc` `name` → `image` and `operating-system` → `guest_os`; `virtual-compute-desc` `num-virtual-cpu` → `vcpus` and `pinning.policy` (`static` → `dedicated`, `dynamic` → `shared`); OSM `mempage-size` → `mem_page_size`; each `int-cpd` → an interface, with the OSM `virtual-interface.type` mapped (`PARAVIRT`/`VIRTIO` → `virtio`, `SR-IOV` → `sriov-vf`, `PCI-PASSTHROUGH` → `pci-passthrough`, `E1000` → `e1000`). `driver_model` is summarised from those interface types.

Not supported: SOL001 TOSCA descriptors, NSDs and pre-SOL006 OSM descriptors (`vnfd:vnfd-catalog`, rejected with a clear error). Descriptors have no placement, so host, NUMA and TPM state stay unreported.

Examples: `examples/vnfd/upf_vnfd.yaml`, `examples/vnfd/legacy_fw_vnfd.json`.

## How scoring works

Each rule emits one finding for the whole estate. A finding's severity is the **worst** status of any host, NIC, VNF or backend it covers, and the offenders are listed under `affected`.

- Each finding earns points: **Ready 100, Review 50, Blocked 0**.
- The score is the average over all findings, rounded to the nearest integer (0-100).
- If any finding is **Blocked**, the score is **capped at 69**, so a single blocker can never hide behind lots of green checks.
- The summary sentence follows the worst status: blockers (with their categories), else review items, else "ready".

The JSON report keeps the original `target`, `score`, `findings[]` (`id`, `severity`, `category`, `title`, `description`, `remediation`) and `summary`, and adds `counts` (`ready`/`review`/`blocked`) and, on non-Ready findings, `affected`.

## Rules

Hosts on a URLLC-critical latency target (see above) get stricter treatment: a hard shortfall is **Blocked** there and **Review** elsewhere. Missing data is always **Review**.

A VNF is **latency-sensitive** when `latency_sensitive` says so, or otherwise when it serves a URLLC slice (SST 2, or a slice whose latency target is 1000 µs or less). Running on a URLLC-critical host alone does not make a VNF sensitive, so control-plane functions can share those hosts. A host is a **RAN host** when it runs a VNF whose `type` names a DU, CU or RAN function (`vDU`, `O-DU`, `vCU-CP`, `vRAN`, ...).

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
| `hw-sriov-002` | Hardware / Networking | every NIC with VFs keeps at least 10% of them free | under 10% headroom (noting when already at `sriov_max_vfs`); usage unknown (no `sriov_vfs_in_use` and no VNF interfaces on that host); no VF pools at all | VF demand (reported use, or `sriov-vf` interfaces referencing the NIC) exceeds VFs created |
| `hw-iommu-001` | Hardware / Networking | IOMMU on for every host with SR-IOV capable NICs, VFs or vfio-pci | IOMMU state unknown; off on a host that only has capable NICs; NIC capability unknown everywhere | IOMMU off while VFs or vfio-pci are in use |
| `dpdk-002` | High-performance Networking | host (OVS-DPDK) and guest DPDK on an LTS release (YY.11) of 21.11 or newer | host uses DPDK (bound NIC, vhost-user VNF or version reported) but no version; older than 21.11; non-LTS release; unparsable; guest and host on different LTS lines over vhost-user; no DPDK reported anywhere | release older than 19.11 (pre-ABI stability) |
| `net-mtu-001` | High-performance Networking | every data-plane NIC (VFs created, DPDK-bound or referenced by a VNF interface) has MTU >= 1600 | MTU not reported or below 1600 (GTP-U/VXLAN fragmentation); no data-plane NICs identified | a VNF interface MTU larger than its host NIC MTU |
| `numa-001` | NUMA / Placement | each VNF's VF / passthrough / vhost-user interfaces sit on the VNF's NUMA node (or the host has one node) | placement, host NUMA count, VNF `numa_node`, interfaces or interface NUMA node not reported; misaligned non-sensitive VNF | misaligned latency-sensitive VNF |
| `cpu-pin-001` | Compute / CPU | every VNF reports a CPU policy; sensitive VNFs are dedicated, `isolate`/`require` (or SMT off), pinned inside `isolcpus`, no overlap | policy missing or unknown; sensitive VNF with `prefer` or unknown thread policy on SMT; non-sensitive VNF pinned outside `isolcpus` or overlapping another non-sensitive VNF | shared vCPUs on a sensitive VNF; sensitive VNF pinned outside `isolcpus`; dedicated CPUs overlapping with a sensitive VNF |
| `cpu-power-001` | Compute / CPU | hosts in latency scope run `performance` with `max_cstate` <= 1 | governor or C-state not reported; other governor or deep C-states on a non-critical host | other governor or deep C-states on a URLLC-critical host |
| `timing-001` | Timing / Sync | all hosts synchronised; RAN hosts on PTP with a G.8275.x profile and locked | not reported; non-RAN host with `none` or unsynced; RAN host with unknown lock state or a missing / non-telecom PTP profile | RAN host not on PTP, or PTP not locked |
| `slice-001` | Network Slicing | every slice has a valid SST and serving VNFs; sensitive VNFs of URLLC slices run inside the slice's latency target | no slices; SST missing or non-standard below 128; slice with no VNFs; URLLC slice without a <= 1000 µs target; sensitive VNF placement unknown | a sensitive VNF of a URLLC slice runs on a host outside the slice's latency target |
| `storage-004` | Storage | every VNF names a backend; sensitive VNFs use low-latency backends | backend or its class unknown; sensitive VNF on medium latency | sensitive VNF on high-latency storage |
| `dr-001` | Resilience / DR | 2+ sites, every VNF has an off-site `dr_strategy`/`dr_site`, storage replicated | sites missing or single site; strategy or DR site missing or `none`; DR site equals primary; storage replication missing or `none` | never (planning hints) |

"In scope" for `latency-*` means hosts named by a latency target (or every host if a target names none, or if no targets exist).

## Development

```bash
make check      # gofmt check, go vet, go test ./...
# or without make:
gofmt -l . && go vet ./... && go test ./...
```

Layout: `internal/inventory` (schema, parser, validation, kernel cmdline), `internal/rules` (rules engine), `internal/report` (findings, scoring, text/JSON/Markdown/HTML output, demo), `internal/importer` (OpenStack and SOL006 converters), `internal/cli` (commands, flags and exit codes).

The only third-party dependency is `gopkg.in/yaml.v3`, used to read YAML VNF descriptors.

## Limitations

- The tool reads the inventory you give it; it does not collect data from hosts yet.
- NUMA checks use one NUMA node per VNF; VNFs spanning several nodes (`hw:numa_nodes` > 1) aren't modelled yet, and huge page placement per node isn't checked.
- Importers cover OpenStack exports and SOL006 VNFDs. VMware (RVTools/govc), SOL001 TOSCA, NSDs and OpenStack port/vnic exports aren't supported yet.
- Thresholds are fixed in code for now: URLLC at 1000 µs, eBPF kernel 5.10, DPDK 21.11 LTS (19.11 blocked), MTU 1600, VF headroom 10%.
- `--demo` is a static sample and does not run the rules engine.

## Status

Early public preview. The inventory parser, rules engine, OpenStack/SOL006 import and Markdown/HTML reports are in; host collectors and more importers are next. Contributions welcome.

Part of the Zyvor open infrastructure stack — https://zyvor.dev
