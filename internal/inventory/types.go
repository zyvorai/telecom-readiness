package inventory

// Inventory is the root document.
type Inventory struct {
	SchemaVersion  int             `json:"schema_version,omitempty"`
	Estate         string          `json:"estate"`
	SourcePlatform string          `json:"source_platform,omitempty"` // e.g. VMware, OpenStack
	Hosts          []Host          `json:"hosts"`
	VNFs           []VNF           `json:"vnfs"`
	Storage        []Storage       `json:"storage"`
	LatencyTargets []LatencyTarget `json:"latency_targets,omitempty"`
	Slices         []Slice         `json:"slices,omitempty"`
	Sites          []Site          `json:"sites,omitempty"`
}

// Host is a hypervisor / compute node.
type Host struct {
	Name     string `json:"name"`
	Platform string `json:"platform,omitempty"` // source platform, e.g. VMware ESXi, OpenStack Nova
	Site     string `json:"site,omitempty"`

	CPU       CPU        `json:"cpu"`
	NUMANodes *int       `json:"numa_nodes,omitempty"`
	Hugepages *Hugepages `json:"hugepages,omitempty"`

	// Kernel cmdline / scheduling. A nil pointer means "not reported"; an
	// empty string, "none" or "-" means "reported as not configured".
	// KernelCmdline (/proc/cmdline) fills Isolcpus, NohzFull, Hugepages,
	// MaxCState and IOMMU state when they are not reported explicitly.
	KernelCmdline         string  `json:"kernel_cmdline,omitempty"`
	Isolcpus              *string `json:"isolcpus,omitempty"`
	NohzFull              *string `json:"nohz_full,omitempty"`
	IRQAffinityConfigured *bool   `json:"irq_affinity_configured,omitempty"`
	IOMMUEnabled          *bool   `json:"iommu_enabled,omitempty"`
	SMTEnabled            *bool   `json:"smt_enabled,omitempty"`
	CPUGovernor           string  `json:"cpu_governor,omitempty"` // performance, powersave, schedutil, ...
	MaxCState             *int    `json:"max_cstate,omitempty"`

	// eBPF readiness for Netra.
	KernelVersion    string   `json:"kernel_version,omitempty"`
	BTFPresent       *bool    `json:"btf_present,omitempty"`
	EBPFCapabilities []string `json:"ebpf_capabilities,omitempty"` // e.g. bpf, xdp, tc, kprobe

	DPDKVersion string    `json:"dpdk_version,omitempty"` // host data plane, e.g. OVS-DPDK
	TimeSync    *TimeSync `json:"time_sync,omitempty"`

	// Added in v0.4 (all optional).
	RCUNocbs       *string  `json:"rcu_nocbs,omitempty"`       // same conventions as isolcpus
	LogicalCPUs    *int     `json:"logical_cpus,omitempty"`    // online logical CPUs (threads)
	MemoryMB       *int     `json:"memory_mb,omitempty"`       // physical memory
	TurboEnabled   *bool    `json:"turbo_enabled,omitempty"`   // Intel Turbo Boost / AMD Core Performance Boost
	RealtimeKernel *bool    `json:"realtime_kernel,omitempty"` // PREEMPT_RT; derived from kernel_version when absent
	SecureBoot     *bool    `json:"secure_boot,omitempty"`     // host UEFI Secure Boot
	TPMVersion     string   `json:"tpm_version,omitempty"`     // host TPM: "2.0", "1.2" or "none"
	DPDKPMDs       []string `json:"dpdk_pmds,omitempty"`       // PMDs in the host DPDK build, e.g. net_ice

	NICs []NIC `json:"nics,omitempty"`
}

// CPU describes the host processor.
type CPU struct {
	Model   string `json:"model,omitempty"`
	Cores   *int   `json:"cores,omitempty"`
	Sockets *int   `json:"sockets,omitempty"`
}

// Hugepages holds the number of pre-allocated huge pages per size.
type Hugepages struct {
	Count2M *int            `json:"count_2m,omitempty"`
	Count1G *int            `json:"count_1g,omitempty"`
	PerNUMA []HugepagesNode `json:"per_numa,omitempty"`
}

// HugepagesNode is the huge page pool of one NUMA node
// (/sys/devices/system/node/nodeN/hugepages).
type HugepagesNode struct {
	Node    int  `json:"node"`
	Count2M *int `json:"count_2m,omitempty"`
	Count1G *int `json:"count_1g,omitempty"`
	Free2M  *int `json:"free_2m,omitempty"`
	Free1G  *int `json:"free_1g,omitempty"`
}

// TimeSync describes host time synchronisation.
type TimeSync struct {
	Protocol    string `json:"protocol,omitempty"`    // ptp, ntp, chrony, none
	PTPProfile  string `json:"ptp_profile,omitempty"` // e.g. G.8275.1
	Synced      *bool  `json:"synced,omitempty"`
	Role        string `json:"role,omitempty"`          // T-GM, T-BC, T-TSC, OC
	ClockClass  *int   `json:"clock_class,omitempty"`   // IEEE 1588 clockClass seen by the host (6 = locked to PRTC, 248 = free-running)
	MaxOffsetNs *int   `json:"max_offset_ns,omitempty"` // worst observed |offset| from master, ns
}

// NIC is a physical network adapter (or port) on a host.
type NIC struct {
	Name   string `json:"name"`
	Vendor string `json:"vendor,omitempty"`
	Model  string `json:"model,omitempty"`
	Driver string `json:"driver,omitempty"`

	SRIOVCapable    *bool `json:"sriov_capable,omitempty"`
	SRIOVMaxVFs     *int  `json:"sriov_max_vfs,omitempty"`
	SRIOVVFsCreated *int  `json:"sriov_vfs_created,omitempty"`
	SRIOVVFsInUse   *int  `json:"sriov_vfs_in_use,omitempty"`

	DPDKSupported   *bool   `json:"dpdk_supported,omitempty"`
	DPDKBoundDriver string  `json:"dpdk_bound_driver,omitempty"` // vfio-pci, uio_pci_generic, ...
	NUMANode        *int    `json:"numa_node,omitempty"`
	SpeedGbps       *int    `json:"speed_gbps,omitempty"`
	MTU             *int    `json:"mtu,omitempty"`
	IRQAffinity     *string `json:"irq_affinity,omitempty"` // CPU list that the NIC's IRQs are pinned to
	VFTrust         *bool   `json:"vf_trust,omitempty"`     // trust mode on the PF's VFs
	VFSpoofchk      *bool   `json:"vf_spoofchk,omitempty"`  // MAC spoof checking on the PF's VFs
}

// VNF is a virtual network function (a guest VM, or later a CNF).
type VNF struct {
	Name               string   `json:"name"`
	Type               string   `json:"type,omitempty"` // vEPC, vIMS, vUPF, vDU, vFW, ...
	GuestOS            string   `json:"guest_os,omitempty"`
	DriverModel        string   `json:"driver_model,omitempty"` // virtio, sriov-vf, vendor_pv (vmxnet3, pvscsi, ...)
	TPM                *bool    `json:"tpm,omitempty"`
	SecureBoot         *bool    `json:"secure_boot,omitempty"`
	ComplianceRequired bool     `json:"compliance_required,omitempty"`
	DependsOn          []string `json:"depends_on,omitempty"`

	// Placement and sizing.
	Host            string      `json:"host,omitempty"`
	Image           string      `json:"image,omitempty"`  // informational
	Flavor          string      `json:"flavor,omitempty"` // informational
	VCPUs           *int        `json:"vcpus,omitempty"`
	NUMANode        *int        `json:"numa_node,omitempty"`         // host NUMA node of vCPUs and memory
	CPUPolicy       string      `json:"cpu_policy,omitempty"`        // dedicated, shared (hw:cpu_policy)
	CPUThreadPolicy string      `json:"cpu_thread_policy,omitempty"` // isolate, require, prefer (hw:cpu_thread_policy)
	PinnedCPUs      string      `json:"pinned_cpus,omitempty"`       // host CPU list, e.g. "4-7"
	MemPageSize     string      `json:"mem_page_size,omitempty"`     // 1G, 2M, large, small (hw:mem_page_size)
	Interfaces      []Interface `json:"interfaces,omitempty"`

	Slices           []string `json:"slices,omitempty"`            // names from slices[]
	LatencySensitive *bool    `json:"latency_sensitive,omitempty"` // overrides the derived value
	DPDKVersion      string   `json:"dpdk_version,omitempty"`      // DPDK inside the guest
	StorageBackend   string   `json:"storage_backend,omitempty"`   // name from storage[]
	DRStrategy       string   `json:"dr_strategy,omitempty"`       // active-active, active-standby, backup-restore, none
	DRSite           string   `json:"dr_site,omitempty"`

	MemoryMB          *int   `json:"memory_mb,omitempty"`
	GuestAgent        string `json:"guest_agent,omitempty"` // qemu-guest-agent, vmware-tools, none
	GuestAgentRunning *bool  `json:"guest_agent_running,omitempty"`
}

// Interface is a VNF virtual NIC.
type Interface struct {
	Name          string `json:"name"`
	Type          string `json:"type,omitempty"`     // virtio, vhost-user, sriov-vf, pci-passthrough, e1000, vmxnet3
	HostNIC       string `json:"host_nic,omitempty"` // NIC name on the VNF's host
	NUMANode      *int   `json:"numa_node,omitempty"`
	MTU           *int   `json:"mtu,omitempty"`
	VLAN          *int   `json:"vlan,omitempty"`
	RequiresTrust *bool  `json:"requires_trust,omitempty"` // guest needs VF trust (bonding, VRRP, multicast, MAC changes)
}

// Storage is a storage backend used by the estate.
type Storage struct {
	Name            string `json:"name"`
	Type            string `json:"type,omitempty"` // nvme, ceph, zfs, fc, iscsi, nfs, vmfs, ...
	Multipath       *bool  `json:"multipath,omitempty"`
	LatencyClass    string `json:"latency_class,omitempty"`  // low, medium, high
	P99LatencyUs    *int   `json:"p99_latency_us,omitempty"` // measured; derives the class when latency_class is absent
	Replication     string `json:"replication,omitempty"`    // sync, async, none
	ReplicationSite string `json:"replication_site,omitempty"`
	P50LatencyUs    *int   `json:"p50_latency_us,omitempty"`
	P999LatencyUs   *int   `json:"p999_latency_us,omitempty"`
	MultipathPaths  *int   `json:"multipath_paths,omitempty"` // active paths per LUN/namespace
}

// LatencyTarget declares a latency objective (e.g. a URLLC slice).
type LatencyTarget struct {
	Name         string   `json:"name"`
	MaxLatencyUs *int     `json:"max_latency_us,omitempty"`
	Hosts        []string `json:"hosts,omitempty"` // empty means every host
}

// Slice is a 5G network slice (S-NSSAI).
type Slice struct {
	Name string `json:"name"`
	// SST is the Slice/Service Type (3GPP TS 23.501): 1 eMBB, 2 URLLC,
	// 3 MIoT, 4 V2X, 5 HMTC; 128-255 operator specific.
	SST           *int   `json:"sst,omitempty"`
	SD            string `json:"sd,omitempty"`
	LatencyTarget string `json:"latency_target,omitempty"` // name from latency_targets[]
	Isolation     string `json:"isolation,omitempty"`      // dedicated-pf, dedicated-vf, vlan, shared
	VLANs         []int  `json:"vlans,omitempty"`
}

// Site is a data centre / edge location, used for DR hints.
type Site struct {
	Name string `json:"name"`
	Role string `json:"role,omitempty"` // primary, dr, edge, regional, ...
}
