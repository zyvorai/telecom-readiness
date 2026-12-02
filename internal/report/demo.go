package report

// Demo returns the built-in sample assessment used by `scan --demo`.
// It is intentionally static: it must work with no inventory and its output
// is stable across releases.
func Demo() Report {
	fs := []Finding{
		{
			ID:          "hw-sriov-001",
			Severity:    Review,
			Category:    "Hardware / Networking",
			Title:       "SR-IOV capable NICs present but not fully configured",
			Description: "Detected Mellanox/Intel NICs supporting SR-IOV. VFs not created on all hosts.",
			Remediation: "Enable SR-IOV in BIOS, create VFs, and map to FluxVM/Kairon profiles. Netra can observe post-migration.",
		},
		{
			ID:          "dpdk-001",
			Severity:    Ready,
			Category:    "High-performance Networking",
			Title:       "DPDK and hugepages compatible",
			Description: "Kernel and CPU features support DPDK. 1G hugepages available.",
			Remediation: "No action required. FluxVM supports DPDK-accelerated paths.",
		},
		{
			ID:          "ebpf-001",
			Severity:    Ready,
			Category:    "Observability",
			Title:       "eBPF ready for Netra",
			Description: "Kernel ≥ 5.10 with BTF. Suitable for Netra real-time connection monitoring and emergency control.",
			Remediation: "Deploy Netra after migration for telco-grade observability.",
		},
		{
			ID:          "vnf-guest-001",
			Severity:    Review,
			Category:    "NFV / Guest",
			Title:       "Mixed VirtIO and vendor paravirtual drivers",
			Description: "Some VNFs still use legacy vendor tools. GuestKit can inspect offline.",
			Remediation: "Run GuestKit offline scan; convert drivers before first boot on FluxVM.",
		},
		{
			ID:          "latency-001",
			Severity:    Blocked,
			Category:    "URLLC / Latency",
			Title:       "CPU isolation and IRQ affinity not configured for URLLC slice",
			Description: "Critical 5G URLLC workloads require isolated cores and proper affinity. Current config has shared cores.",
			Remediation: "Configure isolcpus, nohz_full, and IRQ affinity. Kairon supports dedicated CPU profiles.",
		},
		{
			ID:          "storage-001",
			Severity:    Ready,
			Category:    "Storage",
			Title:       "Low-latency storage candidates available",
			Description: "NVMe and Ceph RBD present. Compatible with Atlas control plane.",
			Remediation: "Map volumes through Atlas for unified API and DR.",
		},
	}
	return Report{
		Target:   "demo-telco-estate",
		Score:    72,
		Summary:  "Demo estate is mostly ready for Zyvor open infrastructure. High-performance networking needs attention for URLLC workloads.",
		Findings: fs,
		Counts:   Count(fs),
	}
}
