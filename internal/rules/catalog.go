package rules

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// RuleInfo documents one rule: what it checks and when it reports each status.
// It backs `rules list`, `rules show` and docs/rules.md.
type RuleInfo struct {
	ID       string
	Category string
	Title    string
	Ready    string
	Review   string
	Blocked  string   // "" when the rule never blocks
	Inputs   []string // inventory fields read
	Example  string   // inventory JSON fragment that exercises the rule
}

// "critical" below means a host inside a latency target of 1000 µs or less
// (URLLC-critical); "sensitive" means a VNF with latency_sensitive=true or
// serving a URLLC slice.
var catalog = []RuleInfo{
	{ID: "host-001", Category: "Hardware / Hosts", Title: "Host hardware and platform inventory",
		Ready:   "Every host reports cpu.model, cpu.cores, numa_nodes, kernel_version and platform.",
		Review:  "Any of those fields is missing, or no hosts are listed.",
		Inputs:  []string{"hosts[].cpu", "hosts[].numa_nodes", "hosts[].kernel_version", "hosts[].platform"},
		Example: `{"name": "esx01", "platform": "VMware ESXi", "cpu": {"model": "Xeon Gold 6338N", "cores": 32}, "numa_nodes": 2, "kernel_version": "5.14.0-362.el9"}`},
	{ID: "hw-sriov-001", Category: "Hardware / Networking", Title: "SR-IOV capable NICs with VFs on in-scope hosts",
		Ready: "Each host has at least one SR-IOV capable NIC with VFs created.", Review: "Capability or VF count not reported, VFs not created, or no NICs listed.",
		Blocked: "A critical host has no SR-IOV capable NIC (Review on other hosts).",
		Inputs:  []string{"nics[].sriov_capable", "nics[].sriov_vfs_created"},
		Example: `{"name": "ens1f0", "sriov_capable": true, "sriov_max_vfs": 64, "sriov_vfs_created": 16}`},
	{ID: "dpdk-001", Category: "High-performance Networking", Title: "DPDK-capable NICs bound for the data plane",
		Ready: "A DPDK-supported NIC is bound to vfio-pci/uio (or uses a bifurcated mlx driver).", Review: "Support not reported, or supported but not bound.",
		Blocked: "A critical host has no DPDK-supported NIC (Review elsewhere).",
		Inputs:  []string{"nics[].dpdk_supported", "nics[].dpdk_bound_driver", "nics[].driver"},
		Example: `{"name": "ens1f1", "driver": "ice", "dpdk_supported": true, "dpdk_bound_driver": "vfio-pci"}`},
	{ID: "hugepages-001", Category: "High-performance Networking", Title: "Huge pages allocated",
		Ready: "Hosts have 1G or 2M huge pages allocated.", Review: "Huge pages not reported.",
		Blocked: "No huge pages on a critical host (Review elsewhere).",
		Inputs:  []string{"hosts[].hugepages", "hosts[].kernel_cmdline"},
		Example: `"hugepages": {"count_1g": 32}`},
	{ID: "hugepages-002", Category: "High-performance Networking", Title: "Huge page sizing and NUMA distribution",
		Ready:   "Pools are spread over every NUMA node and per-node VNF demand fits.",
		Review:  "per_numa not reported on a multi-NUMA host, a node missing, pages on some nodes only, distribution uneven (max > 2x min), a node with no free pages, or only 2M pages on a DPDK host.",
		Blocked: "VNF huge page demand pinned to a NUMA node (numa_node + memory_mb + huge-page mem_page_size) exceeds that node's pool.",
		Inputs:  []string{"hosts[].hugepages.per_numa", "vnfs[].numa_node", "vnfs[].memory_mb", "vnfs[].mem_page_size"},
		Example: `"hugepages": {"count_1g": 32, "per_numa": [{"node": 0, "count_1g": 16, "free_1g": 4}, {"node": 1, "count_1g": 16, "free_1g": 16}]}`},
	{ID: "hw-sriov-002", Category: "Hardware / Networking", Title: "SR-IOV VF pool headroom",
		Ready: "Each VF pool keeps at least 10% headroom.", Review: "VF usage not reported, or headroom below 10%.",
		Blocked: "More VFs are needed (in use or referenced by VNF interfaces) than are created.",
		Inputs:  []string{"nics[].sriov_vfs_created", "nics[].sriov_vfs_in_use", "nics[].sriov_max_vfs", "vnfs[].interfaces"},
		Example: `{"name": "ens1f0", "sriov_vfs_created": 16, "sriov_vfs_in_use": 15}`},
	{ID: "hw-sriov-003", Category: "Hardware / Networking", Title: "SR-IOV VF trust and spoof checking",
		Ready:   "spoofchk is on, and trust is on only where an interface requires it.",
		Review:  "spoofchk not reported or off without need, trust on without a declared need, trust unknown where required, or no VF pools.",
		Blocked: "An interface sets requires_trust but the PF's VFs have vf_trust=false.",
		Inputs:  []string{"nics[].vf_trust", "nics[].vf_spoofchk", "vnfs[].interfaces[].requires_trust"},
		Example: `{"name": "ens1f0", "sriov_vfs_created": 8, "vf_trust": false, "vf_spoofchk": true}`},
	{ID: "hw-iommu-001", Category: "Hardware / Networking", Title: "IOMMU enabled for device assignment",
		Ready: "IOMMU is enabled where VFs or vfio-pci are used.", Review: "IOMMU state not reported, or disabled on a host without VF use.",
		Blocked: "IOMMU disabled while VFs or vfio-pci are in use.",
		Inputs:  []string{"hosts[].iommu_enabled", "hosts[].kernel_cmdline"},
		Example: `"kernel_cmdline": "intel_iommu=on iommu=pt"`},
	{ID: "dpdk-002", Category: "High-performance Networking", Title: "DPDK version compatibility",
		Ready: "Host and guest DPDK are LTS releases (YY.11) >= 21.11.", Review: "Version not reported or unrecognised, older than 21.11, not LTS, or host/guest on different LTS lines over vhost-user.",
		Blocked: "DPDK older than 19.11 (pre ABI stability).",
		Inputs:  []string{"hosts[].dpdk_version", "vnfs[].dpdk_version"},
		Example: `"dpdk_version": "23.11.1"`},
	{ID: "dpdk-003", Category: "High-performance Networking", Title: "DPDK poll-mode driver availability",
		Ready:   "Every DPDK-capable or DPDK-bound NIC's kernel driver has an upstream PMD, present in dpdk_pmds when that is reported.",
		Review:  "Driver not reported, only the bind driver (vfio-pci) reported, no known PMD for the driver, or no DPDK NICs.",
		Blocked: "The host reports dpdk_pmds and the NIC's PMD is not in it.",
		Inputs:  []string{"nics[].driver", "nics[].dpdk_supported", "nics[].dpdk_bound_driver", "hosts[].dpdk_pmds"},
		Example: `"dpdk_pmds": ["net_ice", "net_iavf", "net_mlx5"]`},
	{ID: "net-mtu-001", Category: "High-performance Networking", Title: "Data-plane MTU",
		Ready: "Data-plane NICs have MTU >= 1600 and VNF interfaces fit their host NIC MTU.", Review: "MTU not reported or below 1600, or no data-plane NICs identified.",
		Blocked: "A VNF interface MTU exceeds its host NIC MTU.",
		Inputs:  []string{"nics[].mtu", "vnfs[].interfaces[].mtu"},
		Example: `{"name": "ens1f0", "mtu": 9000}`},
	{ID: "vnf-guest-001", Category: "NFV / Guest", Title: "VNF driver model",
		Ready: "VNFs use VirtIO or SR-IOV VF drivers.", Review: "Vendor paravirtual (vmxnet3, pvscsi, e1000) or unknown driver model.",
		Inputs: []string{"vnfs[].driver_model"}, Example: `"driver_model": "virtio"`},
	{ID: "vnf-os-001", Category: "NFV / Guest", Title: "Guest OS",
		Ready: "Guest OS is a recognised Linux distribution.", Review: "Guest OS not reported or not recognised.",
		Inputs: []string{"vnfs[].guest_os"}, Example: `"guest_os": "RHEL 9.2"`},
	{ID: "vnf-security-001", Category: "NFV / Guest", Title: "Guest TPM and Secure Boot",
		Ready: "VNFs have vTPM and Secure Boot.", Review: "Not reported, or disabled on a VNF without compliance_required.",
		Blocked: "TPM or Secure Boot disabled on a compliance_required VNF.",
		Inputs:  []string{"vnfs[].tpm", "vnfs[].secure_boot", "vnfs[].compliance_required"},
		Example: `"tpm": true, "secure_boot": true, "compliance_required": true`},
	{ID: "vnf-deps-001", Category: "NFV / Dependencies", Title: "Dependency graph and migration order",
		Ready: "All dependencies resolve and no cycle exists; the description lists the waves. An absent depends_on means no dependencies.", Review: "depends_on names a VNF not in the inventory.",
		Blocked: "A VNF is in, or depends on, a circular dependency.",
		Inputs:  []string{"vnfs[].depends_on"}, Example: `"depends_on": ["vHSS", "vDNS"]`},
	{ID: "guest-agent-001", Category: "NFV / Guest", Title: "QEMU guest agent",
		Ready: "qemu-guest-agent installed and running.", Review: "Not reported, none, VMware Tools (replace during conversion), installed but not running or running state unknown, or unrecognised.",
		Inputs: []string{"vnfs[].guest_agent", "vnfs[].guest_agent_running"}, Example: `"guest_agent": "qemu-guest-agent", "guest_agent_running": true`},
	{ID: "compliance-001", Category: "Security / Compliance", Title: "Host Secure Boot and TPM for compliance-scoped VNFs",
		Ready:   "Hosts of compliance_required VNFs have Secure Boot on and TPM 2.0 (Ready when no VNF is compliance-scoped).",
		Review:  "Host secure_boot or tpm_version not reported, TPM 1.2, unknown TPM version, or the VNF has no (known) host.",
		Blocked: "Host Secure Boot off, or no TPM.",
		Inputs:  []string{"hosts[].secure_boot", "hosts[].tpm_version", "vnfs[].compliance_required", "vnfs[].host"},
		Example: `{"name": "esx01", "secure_boot": true, "tpm_version": "2.0"}`},
	{ID: "numa-001", Category: "NUMA / Placement", Title: "NUMA alignment of VNF vCPUs and devices",
		Ready: "VNF vCPUs and VF/PF/vhost-user interfaces share a NUMA node.", Review: "Placement, NUMA node or interfaces not reported, or misaligned on a non-sensitive VNF.",
		Blocked: "A sensitive VNF's vCPUs and data-plane interfaces sit on different NUMA nodes.",
		Inputs:  []string{"vnfs[].numa_node", "vnfs[].interfaces[].numa_node", "nics[].numa_node"},
		Example: `"numa_node": 0, "interfaces": [{"name": "n3", "type": "sriov-vf", "host_nic": "ens1f0"}]`},
	{ID: "cpu-pin-001", Category: "Compute / CPU", Title: "CPU pinning quality",
		Ready: "Sensitive VNFs use dedicated CPUs inside isolcpus, isolated from SMT siblings, without overlap.", Review: "cpu_policy or cpu_thread_policy not reported, unrecognised or weak on an SMT host; pinned CPUs outside isolcpus or overlapping between non-sensitive VNFs.",
		Blocked: "A sensitive VNF uses shared (floating) vCPUs, pins CPUs outside isolcpus, or overlaps pinned CPUs with another VNF (either side sensitive).",
		Inputs:  []string{"vnfs[].cpu_policy", "vnfs[].cpu_thread_policy", "vnfs[].pinned_cpus", "hosts[].isolcpus", "hosts[].smt_enabled"},
		Example: `"cpu_policy": "dedicated", "cpu_thread_policy": "isolate", "pinned_cpus": "4-11"`},
	{ID: "latency-001", Category: "URLLC / Latency", Title: "CPU isolation (isolcpus, nohz_full)",
		Ready: "In-scope hosts set isolcpus and nohz_full.", Review: "Not reported, or not configured on a non-critical host.",
		Blocked: "isolcpus or nohz_full not configured on a critical host.",
		Inputs:  []string{"hosts[].isolcpus", "hosts[].nohz_full", "hosts[].kernel_cmdline"},
		Example: `"kernel_cmdline": "isolcpus=managed_irq,domain,4-31 nohz_full=4-31 rcu_nocbs=4-31"`},
	{ID: "latency-002", Category: "URLLC / Latency", Title: "Host IRQ affinity",
		Ready: "IRQ affinity configured on in-scope hosts.", Review: "Not reported, or not configured on a non-critical host.",
		Blocked: "Not configured on a critical host.",
		Inputs:  []string{"hosts[].irq_affinity_configured"}, Example: `"irq_affinity_configured": true`},
	{ID: "latency-003", Category: "URLLC / Latency", Title: "NUMA topology reported",
		Ready: "NUMA node count and NIC NUMA placement reported.", Review: "Either is missing.",
		Inputs: []string{"hosts[].numa_nodes", "nics[].numa_node"}, Example: `"numa_nodes": 2`},
	{ID: "latency-004", Category: "URLLC / Latency", Title: "Latency targets declared",
		Ready: "Latency targets declared with max_latency_us.", Review: "No targets, or a target without max_latency_us.",
		Inputs: []string{"latency_targets[]"}, Example: `"latency_targets": [{"name": "urllc-edge", "max_latency_us": 500, "hosts": ["edge01"]}]`},
	{ID: "latency-005", Category: "URLLC / Latency", Title: "CPU isolation completeness",
		Ready:   "isolcpus, nohz_full and rcu_nocbs cover the same CPUs, CPU 0 stays housekeeping, and at least two housekeeping CPUs remain.",
		Review:  "isolcpus/rcu_nocbs not reported, isolation not configured, nohz_full or rcu_nocbs missing isolated CPUs, CPU 0 isolated, only one housekeeping CPU, or rcu_nocbs not configured on a non-critical host.",
		Blocked: "Every logical CPU is isolated (no housekeeping), or rcu_nocbs not configured on a critical host.",
		Inputs:  []string{"hosts[].isolcpus", "hosts[].nohz_full", "hosts[].rcu_nocbs", "hosts[].logical_cpus", "hosts[].kernel_cmdline"},
		Example: `"isolcpus": "4-31", "nohz_full": "4-31", "rcu_nocbs": "4-31", "logical_cpus": 64`},
	{ID: "latency-006", Category: "URLLC / Latency", Title: "Kernel NIC IRQ affinity vs isolated CPUs",
		Ready:   "Kernel-driver NICs on hosts with isolcpus pin IRQs to housekeeping CPUs (DPDK-bound NICs are skipped).",
		Review:  "irq_affinity not reported, no kernel NICs to assess, or IRQs unpinned / overlapping isolated CPUs on a non-critical host.",
		Blocked: "IRQs unpinned or pinned to isolated CPUs on a critical host.",
		Inputs:  []string{"nics[].irq_affinity", "hosts[].isolcpus"},
		Example: `{"name": "eno1", "driver": "i40e", "irq_affinity": "0-3"}`},
	{ID: "cpu-power-001", Category: "Compute / CPU", Title: "CPU power management on in-scope hosts",
		Ready: "performance governor and max_cstate <= 1.", Review: "Not reported, or deeper states on a non-critical host.",
		Blocked: "Non-performance governor or C-states > C1 on a critical host.",
		Inputs:  []string{"hosts[].cpu_governor", "hosts[].max_cstate"}, Example: `"cpu_governor": "performance", "max_cstate": 1`},
	{ID: "ran-power-001", Category: "RAN", Title: "RAN host power management",
		Ready:   "RAN hosts (running a vDU/vCU/vRAN VNF) use the performance governor, C-states <= C1 and turbo off; or there are no RAN hosts and every VNF has a type.",
		Review:  "Governor, max_cstate or turbo not reported, turbo on, or no RAN hosts identified while some VNFs have no type.",
		Blocked: "A RAN host has a non-performance governor or C-states deeper than C1.",
		Inputs:  []string{"vnfs[].type", "hosts[].cpu_governor", "hosts[].max_cstate", "hosts[].turbo_enabled"},
		Example: `"cpu_governor": "performance", "max_cstate": 1, "turbo_enabled": false`},
	{ID: "ran-rt-001", Category: "RAN", Title: "Real-time kernel on RAN hosts",
		Ready:   "RAN hosts run PREEMPT_RT (realtime_kernel=true, or an rt/realtime marker in kernel_version).",
		Review:  "Kernel type unknown, or no RAN hosts identified while some VNFs have no type.",
		Blocked: "A RAN host runs a non-RT kernel.",
		Inputs:  []string{"hosts[].realtime_kernel", "hosts[].kernel_version", "vnfs[].type"},
		Example: `"kernel_version": "5.14.0-362.8.1.rt14.343.el9_3.x86_64"`},
	{ID: "timing-001", Category: "Timing / Sync", Title: "Time synchronisation",
		Ready: "Hosts are synchronised; RAN hosts run locked PTP with a G.8275.x profile.", Review: "Not reported, unsynchronised non-RAN hosts, or RAN PTP lock/profile unknown or non-telecom.",
		Blocked: "A RAN host is not on PTP, or PTP is not locked.",
		Inputs:  []string{"hosts[].time_sync"}, Example: `"time_sync": {"protocol": "ptp", "ptp_profile": "G.8275.1", "synced": true}`},
	{ID: "timing-002", Category: "Timing / Sync", Title: "PTP clock quality",
		Ready:   "PTP hosts see clockClass 6 and |offset| <= 1100 ns; RAN hosts report a telecom role.",
		Review:  "clockClass, offset or (RAN) role not reported, time sync not reported for a host, holdover classes (7, 135-160), other non-locked classes, out-of-budget offset or untraceable class on non-RAN hosts, or an ordinary clock with the default profile on a RAN host.",
		Blocked: "On a RAN host: |offset| > 1100 ns, or clockClass 52/165/187/248/255 (not traceable to a PRTC).",
		Inputs:  []string{"hosts[].time_sync.clock_class", "hosts[].time_sync.max_offset_ns", "hosts[].time_sync.role"},
		Example: `"time_sync": {"protocol": "ptp", "ptp_profile": "G.8275.1", "synced": true, "role": "T-TSC", "clock_class": 6, "max_offset_ns": 35}`},
	{ID: "slice-001", Category: "Network Slicing", Title: "Slice mapping and latency targets",
		Ready: "Slices have an SST and serving VNFs; sensitive URLLC VNFs run on hosts within the slice latency target.", Review: "SST missing or invalid, unserved slice, URLLC slice without a <= 1000 µs target, or placement unknown.",
		Blocked: "A sensitive VNF of a URLLC slice runs outside the slice's latency target hosts.",
		Inputs:  []string{"slices[]", "vnfs[].slices"}, Example: `"slices": [{"name": "urllc-1", "sst": 2, "latency_target": "urllc-edge"}]`},
	{ID: "slice-002", Category: "Network Slicing", Title: "Slice data-plane isolation",
		Ready:   "Slices have non-overlapping VLANs and an isolation mode matching their type.",
		Review:  "Isolation not reported or unrecognised, shared isolation on a non-URLLC slice, vlan isolation without VLANs, URLLC isolated by VLAN only, dedicated VFs sharing a PF with other slices on a URLLC slice, or an interface VLAN outside its slice's VLANs.",
		Blocked: "Two slices share a VLAN, a URLLC slice is shared/none, or a dedicated-pf slice's NIC also carries other slices.",
		Inputs:  []string{"slices[].isolation", "slices[].vlans", "vnfs[].interfaces[].vlan", "vnfs[].interfaces[].host_nic"},
		Example: `{"name": "urllc-1", "sst": 2, "isolation": "dedicated-vf", "vlans": [310, 311]}`},
	{ID: "ebpf-001", Category: "Observability", Title: "Kernel and BTF for Netra eBPF",
		Ready: "Kernel >= 5.10 with BTF.", Review: "Kernel not reported, 4.18-5.9, or BTF missing/unknown.",
		Blocked: "Kernel older than 4.18.",
		Inputs:  []string{"hosts[].kernel_version", "hosts[].btf_present"}, Example: `"kernel_version": "5.14.0-362.el9", "btf_present": true`},
	{ID: "ebpf-002", Category: "Observability", Title: "eBPF capabilities",
		Ready: "bpf (or sys_admin), xdp and tc available.", Review: "Not reported or a capability missing.",
		Inputs: []string{"hosts[].ebpf_capabilities"}, Example: `"ebpf_capabilities": ["bpf", "xdp", "tc"]`},
	{ID: "storage-001", Category: "Storage", Title: "Storage latency class",
		Ready: "Backends are low latency (declared or p99 <= 1000 µs).", Review: "Class unknown, medium/high, unrecognised, or declared low but measured p99 higher.",
		Inputs: []string{"storage[].latency_class", "storage[].p99_latency_us"}, Example: `{"name": "nvme-pool", "type": "nvme", "latency_class": "low", "p99_latency_us": 250}`},
	{ID: "storage-002", Category: "Storage", Title: "Storage multipath",
		Ready: "Multipath-capable backends (nvme, fc, iscsi, san) have multipath on.", Review: "Not reported, disabled, or type unknown.",
		Inputs: []string{"storage[].type", "storage[].multipath"}, Example: `"multipath": true`},
	{ID: "storage-003", Category: "Storage", Title: "Atlas-native backends",
		Ready: "Backends are nvme, ceph/rbd or zfs.", Review: "Type unknown or not Atlas-native (volume conversion needed).",
		Inputs: []string{"storage[].type"}, Example: `"type": "ceph"`},
	{ID: "storage-004", Category: "Storage", Title: "VNF storage latency fit",
		Ready: "Every VNF reports a backend and sensitive VNFs use low-latency storage.", Review: "Backend not reported, class unknown, or a sensitive VNF on medium latency.",
		Blocked: "A sensitive VNF on a high-latency backend.",
		Inputs:  []string{"vnfs[].storage_backend"}, Example: `"storage_backend": "nvme-pool"`},
	{ID: "storage-005", Category: "Storage", Title: "Storage tail latency and path redundancy",
		Ready:   "Backends report p50/p99/p99.9, p99.9 <= 10x p99, and multipath backends have >= 2 active paths.",
		Review:  "A percentile not reported, p99.9 > 10x p99, fewer than 2 active paths, or multipath on with the path count unknown.",
		Blocked: "p99.9 above 5000 µs on a backend used by a sensitive VNF.",
		Inputs:  []string{"storage[].p50_latency_us", "storage[].p99_latency_us", "storage[].p999_latency_us", "storage[].multipath_paths"},
		Example: `{"name": "nvme-pool", "type": "nvme", "p50_latency_us": 90, "p99_latency_us": 250, "p999_latency_us": 900, "multipath": true, "multipath_paths": 2}`},
	{ID: "capacity-001", Category: "Capacity", Title: "Target host capacity headroom",
		Ready:   "Hosts with VNFs keep >= 10% CPU and memory headroom and enough huge pages.",
		Review:  "logical_cpus/memory_mb or VNF sizing not reported, huge page pool unknown while VNFs need it, headroom < 10%, or no VNF placement at all.",
		Blocked: "Dedicated vCPUs exceed pinnable CPUs (isolcpus, else logical_cpus), VNF memory exceeds host memory, or huge page demand exceeds the pool.",
		Inputs:  []string{"hosts[].logical_cpus", "hosts[].memory_mb", "hosts[].hugepages", "vnfs[].vcpus", "vnfs[].memory_mb", "vnfs[].cpu_policy", "vnfs[].mem_page_size"},
		Example: `{"name": "esx01", "logical_cpus": 64, "memory_mb": 524288}`},
	{ID: "dr-001", Category: "Resilience / DR", Title: "Multi-site DR hints",
		Ready: "At least two sites, every VNF has an off-site DR strategy, storage replicated.", Review: "Sites, strategy, DR site or replication not reported, single site, no DR, or DR site equal to primary. Never blocks.",
		Inputs: []string{"sites[]", "vnfs[].dr_strategy", "vnfs[].dr_site", "storage[].replication"}, Example: `"dr_strategy": "active-standby", "dr_site": "dc2"`},
	{ID: "site-affinity-001", Category: "Resilience / DR", Title: "Multi-site affinity of dependent VNFs",
		Ready:   "Dependent VNFs share a site.",
		Review:  "Site of a VNF or its dependency unknown, a cross-site dependency, a URLLC slice served from several sites, or no host sites at all.",
		Blocked: "A sensitive VNF depends on a VNF at another site.",
		Inputs:  []string{"hosts[].site", "vnfs[].depends_on", "vnfs[].host"},
		Example: `"hosts": [{"name": "edge01", "site": "edge-a"}], "vnfs": [{"name": "vDU-1", "host": "edge01", "depends_on": ["vCU-1"]}]`},
}

// Catalog returns every rule's documentation, ordered by ID.
func Catalog() []RuleInfo {
	out := append([]RuleInfo(nil), catalog...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Lookup returns the documentation for id (case-insensitive).
func Lookup(id string) (RuleInfo, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, r := range catalog {
		if r.ID == id {
			return r, true
		}
	}
	return RuleInfo{}, false
}

// WriteRuleText prints one rule in human-readable form.
func WriteRuleText(w io.Writer, r RuleInfo) {
	fmt.Fprintf(w, "%s — %s\nCategory: %s\n\nReady:   %s\nReview:  %s\n", r.ID, r.Title, r.Category, r.Ready, r.Review)
	if r.Blocked != "" {
		fmt.Fprintf(w, "Blocked: %s\n", r.Blocked)
	} else {
		fmt.Fprintln(w, "Blocked: never")
	}
	fmt.Fprintf(w, "\nInputs:  %s\nExample: %s\n", strings.Join(r.Inputs, ", "), r.Example)
}

// WriteCatalogMarkdown renders docs/rules.md.
func WriteCatalogMarkdown(w io.Writer) error {
	var b strings.Builder
	b.WriteString("# Rule catalog\n\n<!-- Generated by `telecom-readiness rules docs`; do not edit by hand. -->\n\n")
	b.WriteString("Every rule returns exactly one finding: **Ready**, **Review** or **Blocked**. Missing data is always Review, never Ready.\n")
	b.WriteString("\"Critical\" hosts are inside a latency target of 1000 µs or less; \"sensitive\" VNFs set `latency_sensitive: true` or serve a URLLC (SST 2) slice; RAN hosts run a VNF whose type matches vDU/vCU/vRAN/O-DU/O-CU.\n\n")
	b.WriteString("| ID | Category | Title | Can block |\n| --- | --- | --- | --- |\n")
	cat := Catalog()
	for _, r := range cat {
		blocks := "yes"
		if r.Blocked == "" {
			blocks = "no"
		}
		fmt.Fprintf(&b, "| [%s](#%s) | %s | %s | %s |\n", r.ID, r.ID, r.Category, r.Title, blocks)
	}
	for _, r := range cat {
		fmt.Fprintf(&b, "\n## %s\n\n**%s** · %s\n\n- **Ready:** %s\n- **Review:** %s\n", r.ID, r.Title, r.Category, r.Ready, r.Review)
		if r.Blocked != "" {
			fmt.Fprintf(&b, "- **Blocked:** %s\n", r.Blocked)
		} else {
			b.WriteString("- **Blocked:** never\n")
		}
		fmt.Fprintf(&b, "- **Inputs:** `%s`\n\nExample:\n\n```json\n%s\n```\n", strings.Join(r.Inputs, "`, `"), r.Example)
	}
	_, err := io.WriteString(w, b.String())
	return err
}
