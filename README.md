# Zyvor Telecom Readiness


**Know every blocker before you migrate telco workloads.**

Telecom Readiness is a lightweight, offline assessment tool for telecommunications operators planning migrations of NFV / VNF workloads (and future CNF) from proprietary platforms (VMware, legacy OpenStack, vendor appliances) to open infrastructure: **FluxVM**, **Kairon**, **Netra**, **Atlas** and the rest of the Zyvor stack.

It evaluates hardware (SR-IOV, DPDK, huge pages, CPU pinning, NUMA), networking (latency, QoS, eBPF readiness), software (existing MANO, VNF compatibility), and operational readiness. Results are Ready / Review / Blocked with clear explanations and migration wave suggestions.

**One Go binary. No agents. Files stay local. Demo mode works out of the box.**

## What it checks

42 rules ([full catalog](docs/rules.md), or `telecom-readiness rules list`):

- High-performance networking: SR-IOV capable NICs, VF headroom, VF trust / spoof checking, DPDK binding, versions and poll-mode driver availability, huge pages and their NUMA distribution, IOMMU, data-plane MTU
- Latency profile: URLLC readiness, CPU isolation and its completeness (`isolcpus` / `nohz_full` / `rcu_nocbs`, housekeeping CPUs), host and per-NIC IRQ affinity, CPU pinning and SMT siblings, frequency governor / C-states
- RAN: real-time kernel, fixed-frequency power management (governor, C-states, turbo), PTP profile, clock class and offset
- NUMA awareness: VNF vCPUs on the same NUMA node as their VFs, passthrough NICs and vhost-user ports
- 5G: network slice readiness (SST, serving VNFs, URLLC placement) and slice data-plane isolation (VLAN overlap, dedicated PF/VF)
- NFV-specific: VNF guest OS, VirtIO vs vendor drivers, guest agent, guest TPM/Secure Boot and host Secure Boot / TPM 2.0 for compliance-scoped VNFs
- eBPF / observability: Netra-ready kernel and capabilities
- Storage: latency class and p50/p99/p99.9 tail latency, multipath and active path count, Ceph/ZFS readiness (ties to Atlas), VNF-to-backend latency fit
- Estate-level: dependency graph and migration waves (with cycle handling and a per-wave risk score), capacity headroom per host, multi-site affinity and DR hints, executive summary, per-host drill-down and inventory-to-inventory diff

## Architecture

```mermaid
flowchart LR
  subgraph Sources
    OS[OpenStack exports]
    VNFD[SOL006 VNFDs]
    RV[RVTools CSV]
    KV[KubeVirt / Kubernetes YAML]
    AN[Ansible facts]
    CSV[Host list CSV]
    HAND[Hand-written JSON]
  end
  OS & VNFD & RV & KV & AN & CSV -->|import| INV[(inventory.json)]
  HAND --> INV
  INV -->|parse, validate, lint| ENG[Rules engine<br/>42 rules, parallel]
  ENG --> FIND[Findings + score]
  FIND --> PLAN[Estate planner<br/>waves, risk, capacity, drill-down]
  PLAN --> OUT{Outputs}
  OUT --> TXT[text / JSON / Markdown / HTML]
  OUT --> EXP[Integration export<br/>GuestKit, Scout, Kairon, Netra, Atlas]
  OUT --> DIFF[diff old vs new]
  OUT --> WEB[serve: local dashboard]
  FIND -.tags.-> PB[examples/ansible playbook]
```

| Package | Role |
| --- | --- |
| `internal/inventory` | schema, JSON parser, validation, kernel cmdline derivation, unknown-field lint |
| `internal/importer` | OpenStack, SOL006, RVTools, KubeVirt, Ansible and CSV converters |
| `internal/rules` | the rules (one finding per rule, read-only shared context, evaluated in parallel for large estates) and the rule catalog |
| `internal/plan` | dependency ordering (Kahn, O(V+E)), migration waves and risk, capacity, per-host views, executive summary |
| `internal/report` | report types, scoring, text/JSON/Markdown/HTML rendering, diff |
| `internal/export` | the versioned integration document |
| `internal/cli` | commands, flags, exit codes, `serve` |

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

# Start from what you already have
./bin/telecom-readiness import --from openstack --in servers.json --hypervisors hypervisors.json --out inventory.json
./bin/telecom-readiness import --from vnfd --in examples/vnfd/upf_vnfd.yaml --out vnfs.json
./bin/telecom-readiness import --from rvtools --in examples/rvtools/RVTools_tabvInfo.csv --in examples/rvtools/RVTools_tabvHost.csv --out vmware.json
./bin/telecom-readiness import --from kubevirt --in examples/kubevirt/vms.yaml --in examples/kubevirt/nodes.json --out kubevirt.json
./bin/telecom-readiness import --from ansible --in examples/ansible/facts/kvm-edge-01.json --out hosts.json
./bin/telecom-readiness import --from csv --in examples/csv/hosts.csv --out hosts.json

# Compare two assessments, explore the rules, or browse the report locally
./bin/telecom-readiness diff before.json after.json
./bin/telecom-readiness rules show latency-005
./bin/telecom-readiness serve --inventory examples/inventory.json   # http://127.0.0.1:8080/
```

Requires Go 1.22+. No `make`? `go build -o bin/telecom-readiness .` does the same.

### CLI

```
telecom-readiness scan --demo [--out report.json]
telecom-readiness scan --inventory file.json [--out report.json] [--format text|json|markdown|html|integration]
                       [--export findings.json] [--fail-on blocked|review] [--no-lint]
telecom-readiness import --from openstack --in servers.json [--hypervisors hypervisors.json] [--estate name] [--merge base.json] [--out inventory.json]
telecom-readiness import --from vnfd|rvtools|kubevirt|ansible|csv --in file [--in more ...] [--estate name] [--merge base.json] [--out inventory.json]
telecom-readiness diff [--format text|json|markdown] [--fail-on-regression] old.json new.json
telecom-readiness rules list | rules show <id> | rules docs
telecom-readiness serve --inventory file.json [--addr 127.0.0.1:8080]
telecom-readiness version
```

| Flag | Meaning |
| --- | --- |
| `--demo` | Built-in sample assessment (static, same output every release). |
| `--inventory file` | Assess an inventory JSON file. |
| `--out file` | Also write the report to a file. The format follows the extension: `.md`/`.markdown` Markdown, `.html`/`.htm` HTML, `.txt` text, anything else JSON (as before). |
| `--format text\|json\|markdown\|html` | Stdout format (default `text`). Non-text formats keep stdout clean for piping. |
| `--format integration` | Print the versioned integration export instead of the report (see [docs/integration.md](docs/integration.md)). |
| `--export file` | Also write the integration export to a file. |
| `--fail-on blocked\|review` | Exit 3 if any finding is at least that severe. Handy in CI. |
| `--no-lint` | Don't warn about unknown inventory fields. |

For an inventory scan every format carries the **executive summary** (score, host/VNF/wave counts, top five blockers by affected entities, headline risks), the **migration waves** with their risk, the findings, a **per-host drill-down** (worst status, blocking and review rule IDs, VNFs on the host) and the **capacity headroom** table. `--demo` output is unchanged.

**Markdown** is GitHub-flavoured, ready to paste into an issue or wiki. **HTML** is one self-contained file with inline CSS and no external assets or scripts; all report text is HTML-escaped. It has a print stylesheet (`@media print`: no navigation, no page breaks inside cards or table rows, 15 mm margins), so **"Print → Save as PDF" in any browser gives the PDF report**. A native PDF writer was left out on purpose: it would need a third-party PDF library, and the print-friendly HTML gives the same result.

Unknown inventory fields are reported as warnings on stderr with a "did you mean" hint (`hosts[0] (esx01): unknown field "isolcpu" ignored (did you mean isolcpus?)`), because a typo would otherwise silently read as "not reported". Keys starting with `x_` are yours and never warned about. Unknown commands, flags, `--from` formats and rule IDs get the same kind of hint.

`scan` needs `--demo` or `--inventory` (it no longer silently runs the demo). Exit codes: `0` ok, `1` unreadable or invalid inventory / output error, `2` usage error, `3` `--fail-on` threshold reached or `diff --fail-on-regression` found a regression.

### `diff`

`diff old new` compares two assessments rule by rule. Each side can be an inventory (assessed on the fly) or a report JSON written by `scan --out x.json`, so you can compare today's inventory with last quarter's saved report. Output lists the score change and three groups: **regressed** (severity got worse, including rules that are new), **improved** (better, including resolved), and **affected entities changed** (same severity, different hosts/VNFs), each with the entities added and removed. `--format json|markdown` for machines and wikis; `--fail-on-regression` exits 3 when the score dropped or any rule got worse, for CI gates.

### `rules`

`rules list` prints every rule ID, category, whether it can block, and its title. `rules show <id>` prints when the rule is Ready, Review and Blocked, the inventory fields it reads and an example. `rules docs` regenerates [docs/rules.md](docs/rules.md) (a test fails if the committed file is stale).

### `serve`

`serve --inventory file.json` starts a small read-only dashboard using only the Go standard library. It re-reads and re-assesses the inventory on every request, so you can edit the file and reload. Routes: `/` (HTML report), `/report.json`, `/report.md`, `/report.txt`, `/export.json`, `/healthz`. It listens on `127.0.0.1:8080` by default and has **no authentication**: only bind it to another address (`--addr 0.0.0.0:8080`) on a trusted network. Ctrl-C shuts it down cleanly.

## Inventory format

The inventory is a single JSON object describing the estate. Everything except at least one host, VNF or storage entry is optional, and **anything you leave out is reported as "not reported" (Review), never as Ready**. A field set to `false`/`0` is a real answer; an absent field means "unknown". Unknown extra fields are ignored (with a lint warning; prefix your own metadata with `x_` to silence it). Malformed JSON, wrong types, negative counts, duplicate names and dangling host references are rejected with a message naming the line or field, and a non-zero exit.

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
| `kernel_cmdline` | string | Contents of `/proc/cmdline`. Fills `isolcpus`, `nohz_full`, `rcu_nocbs`, `smt_enabled` (`nosmt`), huge pages (`hugepagesz=`/`hugepages=`), `max_cstate` (`intel_idle.max_cstate`, `processor.max_cstate`, `idle=poll`) and IOMMU state (`intel_iommu=on/off`, `amd_iommu=off`; AMD defaults to on) **only when those are not reported explicitly**. A parameter missing from the cmdline stays "not reported". |
| `iommu_enabled` | bool | `hw-iommu-001` |
| `smt_enabled` | bool | `cpu-pin-001` |
| `cpu_governor` | string | `cpu-power-001` (`performance`, `powersave`, `schedutil`, ...) |
| `max_cstate` | int | `cpu-power-001` |
| `dpdk_version` | string | `dpdk-002`: host data plane (OVS-DPDK), e.g. `23.11.2` |
| `time_sync.protocol`, `.ptp_profile`, `.synced` | string, string, bool | `timing-001` (`ptp`/`linuxptp`, `ntp`, `chrony`, `none`; profile e.g. `G.8275.1`) |
| `time_sync.role`, `.clock_class`, `.max_offset_ns` | string, int 0-255, int | `timing-002`: PTP role (`T-GM`, `T-BC`, `T-TSC`, `OC`), IEEE 1588 clockClass seen by the host (6 = locked to a PRTC, 7/135-160 holdover, 248 free-running), worst observed offset in ns (from `pmc` / ptp4l logs) |
| `rcu_nocbs` | string | `latency-005`. CPU list, same conventions as `isolcpus`; filled from `kernel_cmdline` |
| `logical_cpus` | int | `latency-005` (housekeeping CPUs left), `capacity-001` |
| `memory_mb` | int | `capacity-001` |
| `turbo_enabled` | bool | `ran-power-001` |
| `realtime_kernel` | bool | `ran-rt-001`. When absent, derived from `kernel_version` (`.rt14.`, `-rt-`, `-realtime`) |
| `secure_boot`, `tpm_version` | bool, string | `compliance-001`: host UEFI Secure Boot; TPM `2.0`, `1.2` or `none` |
| `dpdk_pmds` | string[] | `dpdk-003`: PMDs compiled into the host DPDK (`dpdk-testpmd --help` / `meson configure`), e.g. `net_ice` |
| `hugepages.per_numa[]` | array | `hugepages-002`: `node`, `count_1g`, `count_2m`, `free_1g`, `free_2m` per NUMA node (`/sys/devices/system/node/nodeN/hugepages`). Nodes must be below `numa_nodes`, unique, free <= count |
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
| `irq_affinity` | string | `latency-006`: CPU list the NIC's IRQs are pinned to (`none` = not pinned) |
| `vf_trust`, `vf_spoofchk` | bool | `hw-sriov-003`: trust mode and MAC spoof checking on the PF's VFs (`ip link show`) |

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
| `vcpus` | int | `capacity-001` |
| `memory_mb` | int | `capacity-001`, `hugepages-002` |
| `guest_agent`, `guest_agent_running` | string, bool | `guest-agent-001`: `qemu-guest-agent`, `vmware-tools`, `none` |
| `numa_node` | int | `numa-001`: host NUMA node of the VNF's vCPUs and memory (must be below the host's `numa_nodes`) |
| `cpu_policy` | string | `cpu-pin-001`: `dedicated` (or `static`/`pinned`) or `shared` (`dynamic`); same meaning as Nova `hw:cpu_policy` |
| `cpu_thread_policy` | string | `cpu-pin-001`: `isolate`, `require`, `prefer` (Nova `hw:cpu_thread_policy`) |
| `pinned_cpus` | string | `cpu-pin-001`: host CPU list, e.g. `"4-11"` |
| `mem_page_size` | string | `capacity-001`, `hugepages-002`: `1G`, `2M`, `large` count as huge page demand; `small`, `any` or absent don't |
| `interfaces[]` | array | `numa-001`, `hw-sriov-002`, `net-mtu-001`: `name` (required, unique), `type` (`virtio`, `vhost-user`, `sriov-vf`, `pci-passthrough`, `e1000`, ...; OpenStack vnic types `normal`, `direct`, `direct-physical`, `macvtap`, `vdpa` are understood), `host_nic` (a NIC on the VNF's host), `numa_node` (overrides the NIC's), `mtu`, `vlan` (0-4094, `slice-002`), `requires_trust` (`hw-sriov-003`: the guest needs VF trust for bonding, VRRP, multicast or MAC changes). Absent means "not reported"; `[]` means no interfaces. |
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
| `p50_latency_us`, `p999_latency_us` | int | `storage-005`: with `p99_latency_us`, the measured latency percentiles |
| `multipath_paths` | int | `storage-005`: active paths per LUN / namespace |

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
| `isolation` | string | `slice-002`: `dedicated-pf`, `dedicated-vf`, `vlan`, `shared` (or `none`) |
| `vlans` | int[] | `slice-002`: VLAN IDs 1-4094; must not overlap between slices |

## Importing existing data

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

All importers follow the same rule: **only fields the source really contains are mapped**. Everything else stays unreported, which the rules treat as Review, never Ready. Warnings (skipped rows, ambiguous values, renamed duplicates) go to stderr. `--merge base.json` folds imported hosts/VNFs into an existing inventory, replacing entries with the same name.

### `--from rvtools`

[RVTools](https://www.robware.net/) CSV exports, one file per tab (`--in` repeated). The tab is recognised from its header row (the file name, e.g. `RVTools_tabvHost.csv`, is a fallback); comma, semicolon and tab delimiters and a UTF-8 BOM are handled. At least vInfo or vHost is needed. Templates are skipped.

| Tab | Mapped |
| --- | --- |
| vInfo | `VM` → VNF `name`, `Host` → `host`, `CPUs` → `vcpus`, `Memory` (MiB) → `memory_mb`, OS (from VMware Tools, else config file) → `guest_os`, `Firmware` `bios` → `secure_boot: false`, `EFI Secure boot` → `secure_boot` |
| vHost | `Host` → host `name`, `Datacenter` → `site`, `CPU Model`, `# CPU` → `sockets`, `# Cores` → `cores`, `HT Active` → `smt_enabled`, cores × (2 if HT) → `logical_cpus`, `# Memory` → `memory_mb`, platform `VMware ESXi` |
| vNetwork | one interface per adapter: `VMXNET3` → `vmxnet3`, `E1000`/`E1000E` → `e1000`, SR-IOV → `sriov-vf`, passthrough → `pci-passthrough`; `driver_model` summarised |
| vCPU | `CPUs` → `vcpus` when vInfo lacks it |
| vTools | tools status → `guest_agent` `vmware-tools` / `none` and `guest_agent_running` |

Limitations: CSV only (export each tab with *Export all to csv*; the `.xlsx` workbook isn't read, to stay dependency-free). RVTools has no NIC capability, NUMA, kernel, huge page or latency data, so host-level telco checks stay in Review until you add them (for example with `--from csv` or `--from ansible` and `--merge`). Column names follow RVTools 4.x; localised headers aren't recognised. Example: `examples/rvtools/`.

### `--from kubevirt`

KubeVirt / Kubernetes objects in JSON or YAML, multi-document and `List` objects allowed, e.g. `kubectl get vm,vmi,nodes -A -o yaml`. Aliases: `k8s`, `kubernetes`.

- **VirtualMachine / VirtualMachineInstance** → VNF: domain CPU sockets × cores × threads → `vcpus`; `dedicatedCpuPlacement` → `cpu_policy: dedicated` (else `shared`); `memory.guest` or `resources.requests.memory` → `memory_mb`; `memory.hugepages.pageSize` → `mem_page_size`; firmware `efi.secureBoot` (KubeVirt's default is true) / `bios` or no firmware (BIOS default) → `secure_boot`; `devices.tpm` → `tpm`; interfaces (`sriov` binding → `sriov-vf`, else the model, default `virtio`) → `interfaces` and `driver_model`.
- **VMI only:** `status.nodeName` → `host`; `AgentConnected` condition → `guest_agent: qemu-guest-agent` and `guest_agent_running`; `status.guestOSInfo` → `guest_os`. A VMI overrides its VM.
- **Node** → host: capacity `cpu` → `logical_cpus`, `memory` → `memory_mb`, `hugepages-1Gi` / `hugepages-2Mi` → huge page counts; `nodeInfo.kernelVersion`; label `topology.kubernetes.io/zone` → `site`; platform `KubeVirt`.

Limitations: Kubernetes doesn't expose NIC capabilities, NUMA layout or kernel parameters through these objects, so those stay unreported. The same VM name in two namespaces is renamed `name.namespace` (with a warning). Example: `examples/kubevirt/`.

### `--from ansible`

Facts from the `setup` module: `ansible all -m setup --tree DIR` files, a single facts object (with or without the `ansible_facts` wrapper), a hostvars-style map, or saved ad-hoc output (`host | SUCCESS => {...}` blocks). For tree, ad-hoc and hostvars input the Ansible inventory name is the host name.

Mapped: hostname, processor model, `processor_count` → `sockets`, `processor_count` × `processor_cores` → `cores`, `processor_threads_per_core` → `smt_enabled`, `processor_vcpus` → `logical_cpus`, `memtotal_mb` → `memory_mb`, `kernel` → `kernel_version`, `proc_cmdline` → `kernel_cmdline` (which fills `isolcpus`, `nohz_full`, `rcu_nocbs`, huge pages, C-states, IOMMU and `nosmt`), and physical interfaces (those with a `pciid`) → NICs with `driver` (module), `mtu` and speed.

Limitations: facts carry no SR-IOV, DPDK, NUMA or PTP details. `proc_cmdline` is a dict in facts, so parameter order is lost: huge page pools are only rebuilt when there is a single `hugepagesz`/`hugepages` pair (otherwise they're left unreported, with a warning). Example: `examples/ansible/facts/`.

### `--from csv`

A simple host list, one row per host, for data you collect yourself (CMDB export, spreadsheet). Header names are case-insensitive and may use spaces or dashes for underscores; comma, semicolon or tab delimited. An **empty cell means not reported**; `none` in a CPU list column means "explicitly off". Errors name the line and column; unknown columns are ignored with a did-you-mean warning; duplicate host names across files are rejected.

Columns: `name` (required), `platform`, `site`, `cpu_model`, `cpu_cores`, `cpu_sockets`, `logical_cpus`, `memory_mb`, `numa_nodes`, `kernel_version`, `kernel_cmdline`, `isolcpus`, `nohz_full`, `rcu_nocbs`, `irq_affinity_configured`, `iommu_enabled`, `smt_enabled`, `cpu_governor`, `max_cstate`, `turbo_enabled`, `realtime_kernel`, `secure_boot`, `tpm_version`, `hugepages_1g`, `hugepages_2m`, `dpdk_version`, `btf_present`, `time_sync`, `ptp_profile`. NICs and VNFs need JSON (or another importer). Example: `examples/csv/hosts.csv`.

## Estate planning

Computed for every inventory scan and included in all output formats (JSON adds the optional `executive`, `waves`, `hosts` and `capacity` fields; existing fields are unchanged).

- **Migration waves.** VNFs are ordered by `depends_on` with Kahn's algorithm (O(V+E)): wave 1 has no dependencies, wave *n* depends only on earlier waves. VNFs on a **dependency cycle** (and anything depending on them) can't be ordered; they go into a final wave flagged as a cycle with its members, and `vnf-deps-001` reports the cycle. Unknown dependencies are ignored for ordering and reported by `vnf-deps-001`.
- **Risk per wave.** A wave counts the distinct Blocked and Review findings that affect its VNFs or their hosts. Risk score = `round(100 × (1 − 0.75^blocked × 0.95^review))`: one blocker ≈ 25, four ≈ 68; it approaches but never quite reaches 100, so big waves still rank. Level is **high** with any Blocked or a cycle, **medium** with any Review, else **low**.
- **Capacity headroom.** Per host: dedicated vCPUs against pinnable CPUs (`isolcpus`, else `logical_cpus`), total vCPUs and memory against the host, and huge page demand against the pool. Dedicated vCPUs over pinnable CPUs, or memory or huge pages oversubscribed, is Blocked; under 10% headroom is Review (`capacity-001`).
- **Multi-site affinity.** `site-affinity-001` flags dependencies that cross sites (Blocked when the dependent VNF is latency-sensitive) and URLLC slices served from several sites.
- **Executive summary.** Score, counts, top five blockers by number of affected entities, and headline risks (hosts with blockers, high-risk waves, dependency cycles).
- **Per-host drill-down.** Each host's worst status, blocking and review rule IDs, and VNFs.
- **Comparison.** `diff old new` (see [CLI](#diff)).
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

| `hw-sriov-003` | Hardware / Networking | spoofchk on; trust only where `requires_trust` | spoofchk unknown or off without need; trust on without need; trust unknown where required | `requires_trust` interface on a PF with `vf_trust: false` |
| `dpdk-003` | High-performance Networking | each DPDK NIC's kernel driver has an upstream PMD, present in `dpdk_pmds` if reported | driver unknown, only `vfio-pci` reported, no known PMD | host reports `dpdk_pmds` without the NIC's PMD |
| `hugepages-002` | High-performance Networking | pools spread over every NUMA node, per-node demand fits | `per_numa` missing on multi-NUMA host, uneven (max > 2× min), node with no free pages, only 2M pages on a DPDK host | VNF demand pinned to a node exceeds that node's pool |
| `latency-005` | URLLC / Latency | `isolcpus` = `nohz_full` = `rcu_nocbs`, CPU 0 and 2+ CPUs housekeeping | lists missing/mismatched, CPU 0 isolated, one housekeeping CPU, `rcu_nocbs` off (non-critical) | no housekeeping CPU left, or `rcu_nocbs` off on a critical host |
| `latency-006` | URLLC / Latency | kernel-driver NIC IRQs pinned to housekeeping CPUs (DPDK-bound NICs skipped) | `irq_affinity` unknown; unpinned/overlapping isolated CPUs (non-critical) | same on a critical host |
| `ran-power-001` | RAN | RAN hosts: `performance`, C-states ≤ C1, turbo off | not reported, turbo on, VNFs without type | RAN host with another governor or deeper C-states |
| `ran-rt-001` | RAN | RAN hosts run PREEMPT_RT | kernel type unknown | RAN host on a non-RT kernel |
| `timing-002` | Timing / Sync | clockClass 6, \|offset\| ≤ 1100 ns, RAN hosts report a telecom role | class/offset/role missing, holdover (7, 135-160), out of budget on non-RAN hosts | RAN host with \|offset\| > 1100 ns or clockClass 52/165/187/248/255 |
| `guest-agent-001` | NFV / Guest | `qemu-guest-agent` running | missing, `none`, VMware Tools, not running | never |
| `compliance-001` | Security / Compliance | hosts of `compliance_required` VNFs have Secure Boot and TPM 2.0 | not reported, TPM 1.2 or unknown | Secure Boot off or no TPM |
| `slice-002` | Network Slicing | non-overlapping VLANs, isolation suits the slice | isolation unknown, `shared` on non-URLLC, URLLC on VLAN only, interface VLAN outside its slice | shared VLAN, URLLC `shared`/`none`, `dedicated-pf` NIC carrying other slices |
| `storage-005` | Storage | p50/p99/p99.9 reported, p99.9 ≤ 10× p99, 2+ active paths | percentile missing, heavy tail, < 2 paths or count unknown | p99.9 > 5000 µs for a sensitive VNF |
| `capacity-001` | Capacity | ≥ 10% CPU and memory headroom, huge pages fit | sizing unknown, < 10% headroom | dedicated vCPUs > pinnable CPUs, memory or huge pages oversubscribed |
| `site-affinity-001` | Resilience / DR | dependent VNFs share a site | site unknown, cross-site dependency, URLLC slice across sites | sensitive VNF depends on another site |

"In scope" for `latency-*` means hosts named by a latency target (or every host if a target names none, or if no targets exist).

`telecom-readiness rules show <id>` and [docs/rules.md](docs/rules.md) give each rule's full conditions, inputs and an example. [`examples/ansible/remediate-host.yml`](examples/ansible/remediate-host.yml) is a sample playbook whose tasks are tagged with rule IDs (`--tags latency-005,ran-power-001`); it's a starting point to review, not something to run blind, and it only reboots with `-e allow_reboot=true`.

## Integration export (proposed)

`scan --format integration` (or `--export file.json`) writes a versioned JSON document for the other Zyvor tools: each non-Ready finding becomes items with a typed target (`host`, `nic`, `vnf`, `storage`, `slice`, `latency_target`), a remediation and the tool expected to act on it (GuestKit for guest-side fixes, Kairon for host and platform tuning, Scout for missing data, Netra for eBPF, Atlas for storage and DR). **The format is a proposal (`format` `zyvor.telecom-readiness.findings`, `version` `1.0`, `status` `proposed`)** and may change before those tools consume it; see [docs/integration.md](docs/integration.md).

## Performance

Lookups are map-based (VNFs by host and name, storage by name, slice members), dependency ordering is linear, and rule groups run in parallel goroutines once an inventory has 200+ hosts and VNFs (results are collected by index, so output order is deterministic and identical to a serial run; a test checks this). Measured on an 8-CPU box (`go test -bench . -benchtime 5x -cpu 1,8 ./internal/rules`):

| Benchmark (hosts × VNFs) | 1 CPU | 8 CPUs | Memory / op |
| --- | --- | --- | --- |
| Evaluate 100 × 500 | 5.5 ms | 3.3 ms | |
| Evaluate 1000 × 5000 | 54.6 ms | 23.6 ms | 33 MB |
| Evaluate 5000 × 20000 | 261 ms | 90 ms | 152 MB |
| Full report with estate plan, 1000 × 5000 | 64.8 ms | 35.4 ms | |
| Parse + validate JSON, 1000 × 5000 (`./internal/inventory`) | | 26 ms (~32 MB/s) | |

Time grows linearly with estate size. Inventories are capped at 64 MiB.

## Development

```bash
make check      # gofmt check, go vet, go test ./...
make race       # go test -race ./...
make bench      # rule engine and parser benchmarks
make docs       # regenerate docs/rules.md from the rule catalog
# or without make:
gofmt -l . && go vet ./... && go test ./...
go run . rules docs > docs/rules.md
go test -run xxx -bench . -benchtime 5x ./internal/rules ./internal/inventory
```

See [Architecture](#architecture) for the package layout and [CONTRIBUTING.md](CONTRIBUTING.md) for how to add a rule or importer.

The only third-party dependency is `gopkg.in/yaml.v3`, used to read YAML VNF descriptors.

## Limitations

- The tool reads the inventory you give it; it does not collect data from hosts yet.
- NUMA checks use one NUMA node per VNF; VNFs spanning several nodes (`hw:numa_nodes` > 1) aren't modelled yet. Huge page NUMA checks need `hugepages.per_numa`.
- Importers cover OpenStack, SOL006 VNFDs, RVTools CSV (not `.xlsx`), KubeVirt objects, Ansible facts and a host CSV. govc, SOL001 TOSCA, NSDs and OpenStack port/vnic exports aren't supported yet. None of them yields NIC SR-IOV/DPDK or NUMA detail except hand-written JSON.
- Thresholds are fixed in code for now: URLLC at 1000 µs, eBPF kernel 5.10, DPDK 21.11 LTS (19.11 blocked), MTU 1600, VF headroom 10%, capacity headroom 10%, PTP offset 1100 ns (ITU-T G.8271.1 class C-style budget), storage tail ratio 10× and 5 ms p99.9.
- The driver → DPDK PMD table covers common upstream drivers (Intel, Mellanox/NVIDIA, Broadcom, Marvell, Amazon ENA, virtio...); others are Review.
- RAN hosts are recognised from VNF `type` names only.
- No native PDF output: print the HTML report to PDF from a browser.
- `serve` has no authentication or TLS; keep it on localhost or a trusted network.
- The integration export is a proposed format and may change.
- `--demo` is a static sample and does not run the rules engine.

## Status

Early public preview (v0.4.0). 42 rules, six importers, estate planning (waves, risk, capacity, site affinity), text/JSON/Markdown/HTML reports, `diff`, `rules` and `serve`, and a proposed integration export are in; host collectors are next. Contributions welcome, see [CONTRIBUTING.md](CONTRIBUTING.md).

Part of the Zyvor open infrastructure stack — https://zyvor.dev
