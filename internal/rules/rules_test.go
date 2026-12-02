package rules

import (
	"strings"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

func b(v bool) *bool     { return &v }
func i(v int) *int       { return &v }
func s(v string) *string { return &v }

// goodHost is a fully reported, fully ready host.
func goodHost(name string) inventory.Host {
	return inventory.Host{
		Name: name, Platform: "VMware ESXi", Site: "dc1",
		CPU:       inventory.CPU{Model: "Xeon", Cores: i(32)},
		NUMANodes: i(2),
		Hugepages: &inventory.Hugepages{Count1G: i(16), PerNUMA: []inventory.HugepagesNode{{Node: 0, Count1G: i(8)}, {Node: 1, Count1G: i(8)}}},
		Isolcpus:  s("4-31"), NohzFull: s("4-31"), RCUNocbs: s("4-31"), IRQAffinityConfigured: b(true),
		LogicalCPUs: i(64), MemoryMB: i(262144),
		IOMMUEnabled: b(true), SMTEnabled: b(true), CPUGovernor: "performance", MaxCState: i(1),
		KernelVersion: "5.14.0-362.el9", BTFPresent: b(true),
		EBPFCapabilities: []string{"bpf", "xdp", "tc"},
		DPDKVersion:      "23.11.1",
		TimeSync:         &inventory.TimeSync{Protocol: "ptp", PTPProfile: "G.8275.1", Synced: b(true), ClockClass: i(6), MaxOffsetNs: i(40)},
		NICs: []inventory.NIC{{
			Name: "n0", Driver: "ice", SRIOVCapable: b(true), SRIOVMaxVFs: i(64), SRIOVVFsCreated: i(8), SRIOVVFsInUse: i(2),
			DPDKSupported: b(true), DPDKBoundDriver: "vfio-pci", NUMANode: i(0), MTU: i(9000), VFSpoofchk: b(true),
		}, {
			Name: "mgmt0", Driver: "i40e", SRIOVCapable: b(false), DPDKSupported: b(false), NUMANode: i(0), MTU: i(1500), IRQAffinity: s("0-3"),
		}},
	}
}

func goodVNF(name string) inventory.VNF {
	return inventory.VNF{Name: name, Type: "vUPF", GuestOS: "RHEL 9", GuestAgent: "qemu-guest-agent", GuestAgentRunning: b(true),
		VCPUs: i(4), MemoryMB: i(8192), MemPageSize: "1G", DriverModel: "virtio", TPM: b(true), SecureBoot: b(true),
		Host: "h1", NUMANode: i(0), CPUPolicy: "dedicated", CPUThreadPolicy: "isolate",
		Interfaces:     []inventory.Interface{{Name: "n3", Type: "sriov-vf", HostNIC: "n0", MTU: i(9000)}},
		StorageBackend: "nvme0", DRStrategy: "active-standby", DRSite: "dc2"}
}

func goodStorage() inventory.Storage {
	return inventory.Storage{Name: "nvme0", Type: "nvme", Multipath: b(true), LatencyClass: "low", Replication: "async", ReplicationSite: "dc2",
		P50LatencyUs: i(100), P99LatencyUs: i(500), P999LatencyUs: i(1500), MultipathPaths: i(2)}
}

func goodInventory() *inventory.Inventory {
	v := goodVNF("v1")
	v.PinnedCPUs = "4-7"
	v.Slices = []string{"urllc"}
	v.DPDKVersion = "23.11"
	return &inventory.Inventory{
		Estate:         "e",
		Hosts:          []inventory.Host{goodHost("h1")},
		VNFs:           []inventory.VNF{v},
		Storage:        []inventory.Storage{goodStorage()},
		LatencyTargets: []inventory.LatencyTarget{{Name: "urllc", MaxLatencyUs: i(500), Hosts: []string{"h1"}}},
		Slices:         []inventory.Slice{{Name: "urllc", SST: i(2), LatencyTarget: "urllc", Isolation: "dedicated-vf", VLANs: []int{100}}},
		Sites:          []inventory.Site{{Name: "dc1"}, {Name: "dc2", Role: "dr"}},
	}
}

func find(t *testing.T, fs []report.Finding, id string) report.Finding {
	t.Helper()
	for _, f := range fs {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no finding %s in %d findings", id, len(fs))
	return report.Finding{}
}

func sev(t *testing.T, inv *inventory.Inventory, id string) report.Finding {
	t.Helper()
	return find(t, Evaluate(inv), id)
}

func want(t *testing.T, f report.Finding, severity report.Severity, descContains string) {
	t.Helper()
	if f.Severity != severity {
		t.Errorf("%s: severity = %s, want %s (%s)", f.ID, f.Severity, severity, f.Description)
	}
	if descContains != "" && !strings.Contains(f.Description, descContains) {
		t.Errorf("%s: description %q does not contain %q", f.ID, f.Description, descContains)
	}
	if f.Severity != report.Ready && len(f.Affected) == 0 && !strings.HasPrefix(f.Description, estateWide+":") {
		t.Errorf("%s: non-Ready finding should list affected entities", f.ID)
	}
}

func TestGoodInventoryIsAllReady(t *testing.T) {
	fs := Evaluate(goodInventory())
	for _, f := range fs {
		if f.Severity != report.Ready {
			t.Errorf("%s = %s: %s", f.ID, f.Severity, f.Description)
		}
	}
	rep := Build(goodInventory(), "fallback")
	if rep.Score != 100 || rep.Target != "e" || !strings.Contains(rep.Summary, "ready") {
		t.Errorf("report = %d %q %q", rep.Score, rep.Target, rep.Summary)
	}
}

func TestFindingIDsUniqueAndComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range Evaluate(goodInventory()) {
		if seen[f.ID] {
			t.Errorf("duplicate id %s", f.ID)
		}
		seen[f.ID] = true
		if f.Title == "" || f.Description == "" || f.Remediation == "" || f.Category == "" {
			t.Errorf("%s has empty fields: %+v", f.ID, f)
		}
	}
	for _, id := range []string{"host-001", "hw-sriov-001", "dpdk-001", "hugepages-001", "vnf-guest-001", "vnf-os-001",
		"vnf-security-001", "vnf-deps-001", "latency-001", "latency-002", "latency-003", "latency-004",
		"ebpf-001", "ebpf-002", "storage-001", "storage-002", "storage-003",
		"numa-001", "cpu-pin-001", "slice-001", "hw-sriov-002", "hw-iommu-001", "dpdk-002", "net-mtu-001",
		"cpu-power-001", "timing-001", "storage-004", "dr-001"} {
		if !seen[id] {
			t.Errorf("missing rule %s", id)
		}
	}
}

func TestBuildFallbackTarget(t *testing.T) {
	inv := goodInventory()
	inv.Estate = "  "
	if got := Build(inv, "inv.json").Target; got != "inv.json" {
		t.Errorf("target = %q", got)
	}
}

// An empty (but valid) inventory with only a host name must never come out Ready.
func TestMissingDataIsReviewNeverReady(t *testing.T) {
	inv := &inventory.Inventory{Hosts: []inventory.Host{{Name: "bare"}}, VNFs: []inventory.VNF{{Name: "v"}}, Storage: []inventory.Storage{{Name: "s"}}}
	for _, f := range Evaluate(inv) {
		// An absent depends_on means "no dependencies" and an absent
		// compliance_required means "not in compliance scope", so those
		// rules are legitimately Ready.
		if f.Severity == report.Ready && f.ID != "vnf-deps-001" && f.ID != "compliance-001" {
			t.Errorf("%s is Ready on an inventory with no data", f.ID)
		}
		if f.Severity == report.Blocked {
			t.Errorf("%s is Blocked purely from missing data: %s", f.ID, f.Description)
		}
	}
}

func TestEmptySectionsAreReview(t *testing.T) {
	inv := &inventory.Inventory{Hosts: []inventory.Host{goodHost("h")}} // no VNFs, no storage
	for _, id := range []string{"vnf-guest-001", "vnf-os-001", "vnf-security-001", "vnf-deps-001", "storage-001", "storage-002", "storage-003"} {
		want(t, find(t, Evaluate(inv), id), report.Review, "not reported")
	}
	for _, id := range []string{"numa-001", "cpu-pin-001", "storage-004"} {
		want(t, find(t, Evaluate(&inventory.Inventory{Hosts: []inventory.Host{goodHost("h")}}), id), report.Review, "not reported")
	}
	v := goodVNF("v")
	v.Host, v.Interfaces = "", nil
	none := &inventory.Inventory{VNFs: []inventory.VNF{v}} // no hosts
	for _, id := range []string{"host-001", "hw-sriov-001", "dpdk-001", "hugepages-001", "latency-001", "ebpf-001", "ebpf-002",
		"hw-sriov-002", "hw-iommu-001", "dpdk-002", "net-mtu-001", "cpu-power-001", "timing-001"} {
		want(t, find(t, Evaluate(none), id), report.Review, "not reported")
	}
}

func TestHostRule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "host-001"), report.Ready, "1 host reports")

	inv.Hosts[0].CPU.Cores = nil
	inv.Hosts[0].Platform = ""
	f := sev(t, inv, "host-001")
	want(t, f, report.Review, "cpu.cores, platform")
	if len(f.Affected) != 1 || f.Affected[0] != "h1" {
		t.Errorf("affected = %v", f.Affected)
	}
}

func TestSRIOVRule(t *testing.T) {
	tests := []struct {
		name   string
		mut    func(n *inventory.NIC)
		target bool // host is URLLC-critical
		sev    report.Severity
		msg    string
	}{
		{"ready", func(n *inventory.NIC) {}, true, report.Ready, ""},
		{"no VFs created", func(n *inventory.NIC) { n.SRIOVVFsCreated = i(0) }, true, report.Review, "no VFs created"},
		{"vfs not reported", func(n *inventory.NIC) { n.SRIOVVFsCreated = nil }, true, report.Review, "VF count not reported"},
		{"capability not reported", func(n *inventory.NIC) { n.SRIOVCapable = nil }, true, report.Review, "capability not reported"},
		{"not capable, critical", func(n *inventory.NIC) { n.SRIOVCapable = b(false) }, true, report.Blocked, "no SR-IOV capable NIC"},
		{"not capable, non-critical", func(n *inventory.NIC) { n.SRIOVCapable = b(false) }, false, report.Review, "no SR-IOV capable NIC"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			tc.mut(&inv.Hosts[0].NICs[0])
			if !tc.target {
				inv.LatencyTargets[0].MaxLatencyUs = i(20000)
			}
			want(t, sev(t, inv, "hw-sriov-001"), tc.sev, tc.msg)
		})
	}

	t.Run("one ready NIC is enough", func(t *testing.T) {
		inv := goodInventory()
		inv.Hosts[0].NICs = append(inv.Hosts[0].NICs, inventory.NIC{Name: "mgmt", SRIOVCapable: b(false)})
		want(t, sev(t, inv, "hw-sriov-001"), report.Ready, "")
	})
	t.Run("no NICs", func(t *testing.T) {
		inv := goodInventory()
		inv.Hosts[0].NICs = nil
		want(t, sev(t, inv, "hw-sriov-001"), report.Review, "no NICs reported")
	})
	t.Run("one bad host among good ones", func(t *testing.T) {
		inv := goodInventory()
		bad := goodHost("h2")
		bad.NICs[0].SRIOVVFsCreated = i(0)
		inv.Hosts = append(inv.Hosts, bad)
		f := sev(t, inv, "hw-sriov-001")
		want(t, f, report.Review, "h2:")
		if len(f.Affected) != 1 || f.Affected[0] != "h2" {
			t.Errorf("affected = %v", f.Affected)
		}
	})
}

func TestDPDKRule(t *testing.T) {
	tests := []struct {
		name string
		mut  func(n *inventory.NIC)
		sev  report.Severity
		msg  string
	}{
		{"ready", func(n *inventory.NIC) {}, report.Ready, ""},
		{"bound uio", func(n *inventory.NIC) { n.DPDKBoundDriver = "uio_pci_generic" }, report.Ready, ""},
		{"mlx bifurcated", func(n *inventory.NIC) { n.DPDKBoundDriver = ""; n.Driver = "mlx5_core" }, report.Ready, ""},
		{"supported but unbound", func(n *inventory.NIC) { n.DPDKBoundDriver = "" }, report.Review, "not bound"},
		{"kernel driver bound", func(n *inventory.NIC) { n.DPDKBoundDriver = "ixgbe" }, report.Review, "not bound"},
		{"not reported", func(n *inventory.NIC) { n.DPDKSupported = nil }, report.Review, "not reported"},
		{"unsupported on critical host", func(n *inventory.NIC) { n.DPDKSupported = b(false) }, report.Blocked, "no DPDK-supported NIC"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			tc.mut(&inv.Hosts[0].NICs[0])
			want(t, sev(t, inv, "dpdk-001"), tc.sev, tc.msg)
		})
	}
}

func TestHugepagesRule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "hugepages-001"), report.Ready, "")

	inv.Hosts[0].Hugepages = &inventory.Hugepages{Count2M: i(2048)}
	want(t, sev(t, inv, "hugepages-001"), report.Ready, "")

	inv.Hosts[0].Hugepages = nil
	want(t, sev(t, inv, "hugepages-001"), report.Review, "not reported")

	inv.Hosts[0].Hugepages = &inventory.Hugepages{}
	want(t, sev(t, inv, "hugepages-001"), report.Review, "not reported")

	inv.Hosts[0].Hugepages = &inventory.Hugepages{Count1G: i(0), Count2M: i(0)}
	want(t, sev(t, inv, "hugepages-001"), report.Blocked, "no huge pages")

	inv.LatencyTargets[0].MaxLatencyUs = i(10000)
	want(t, sev(t, inv, "hugepages-001"), report.Review, "no huge pages")
}

func TestVNFDriverRule(t *testing.T) {
	for _, tc := range []struct {
		model string
		sev   report.Severity
		msg   string
	}{
		{"virtio", report.Ready, ""},
		{"virtio-net", report.Ready, ""},
		{"sriov-vf", report.Ready, ""},
		{"vmxnet3", report.Review, "vendor paravirtual"},
		{"vendor_pv", report.Review, "vendor paravirtual"},
		{"e1000", report.Review, "vendor paravirtual"},
		{"", report.Review, "not reported"},
		{"frobnicator", report.Review, "unrecognised"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			inv := goodInventory()
			inv.VNFs[0].DriverModel = tc.model
			want(t, sev(t, inv, "vnf-guest-001"), tc.sev, tc.msg)
		})
	}
}

func TestVNFGuestOSRule(t *testing.T) {
	for _, tc := range []struct {
		os  string
		sev report.Severity
	}{
		{"RHEL 9.2", report.Ready}, {"Ubuntu 22.04", report.Ready}, {"Rocky Linux 9", report.Ready},
		{"Wind River Linux 10", report.Ready}, {"Windows Server 2019", report.Review},
		{"Vendor appliance OS", report.Review}, {"", report.Review},
	} {
		t.Run(tc.os, func(t *testing.T) {
			inv := goodInventory()
			inv.VNFs[0].GuestOS = tc.os
			want(t, sev(t, inv, "vnf-os-001"), tc.sev, "")
		})
	}
}

func TestVNFSecurityRule(t *testing.T) {
	tests := []struct {
		name       string
		tpm, sb    *bool
		compliance bool
		sev        report.Severity
		msg        string
	}{
		{"ready", b(true), b(true), true, report.Ready, ""},
		{"tpm off", b(false), b(true), false, report.Review, "TPM disabled"},
		{"secure boot off", b(true), b(false), false, report.Review, "Secure Boot disabled"},
		{"not reported", nil, nil, false, report.Review, "TPM not reported, Secure Boot not reported"},
		{"not reported, compliance", nil, nil, true, report.Review, "not reported"}, // unknown is Review, not Blocked
		{"off with compliance", b(false), b(true), true, report.Blocked, "compliance required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			v := &inv.VNFs[0]
			v.TPM, v.SecureBoot, v.ComplianceRequired = tc.tpm, tc.sb, tc.compliance
			want(t, sev(t, inv, "vnf-security-001"), tc.sev, tc.msg)
		})
	}
}

func TestVNFDependencyRule(t *testing.T) {
	inv := goodInventory()
	a, bb, c := goodVNF("a"), goodVNF("b"), goodVNF("c")
	bb.DependsOn = []string{"a"}
	c.DependsOn = []string{"a", "b"}
	inv.VNFs = []inventory.VNF{c, bb, a}
	f := sev(t, inv, "vnf-deps-001")
	want(t, f, report.Ready, "Wave 1: a; Wave 2: b; Wave 3: c")

	// unknown dependency -> Review, still orders what it can
	a.DependsOn = []string{"ghost"}
	inv.VNFs = []inventory.VNF{a, bb}
	f = sev(t, inv, "vnf-deps-001")
	want(t, f, report.Review, `"ghost"`)
	if !strings.Contains(f.Description, "Wave 1: a") {
		t.Errorf("waves missing: %s", f.Description)
	}

	// cycle -> Blocked
	a.DependsOn = []string{"b"}
	bb.DependsOn = []string{"a"}
	d := goodVNF("d")
	inv.VNFs = []inventory.VNF{a, bb, d}
	f = sev(t, inv, "vnf-deps-001")
	want(t, f, report.Blocked, "circular dependency")
	if len(f.Affected) != 2 || !strings.Contains(f.Description, "Wave 1: d") {
		t.Errorf("affected = %v, desc = %s", f.Affected, f.Description)
	}

	// self dependency is a cycle
	a.DependsOn = []string{"a"}
	inv.VNFs = []inventory.VNF{a}
	want(t, sev(t, inv, "vnf-deps-001"), report.Blocked, "circular")
}

func TestLatencyIsolationRule(t *testing.T) {
	tests := []struct {
		name           string
		isolcpus, nohz *string
		critical       bool
		sev            report.Severity
		msg            string
	}{
		{"ready", s("4-31"), s("4-31"), true, report.Ready, ""},
		{"empty isolcpus, critical", s(""), s("4-31"), true, report.Blocked, "isolcpus not configured"},
		{"none, critical", s("none"), s("none"), true, report.Blocked, "isolcpus and nohz_full not configured"},
		{"none, non-critical", s("none"), s("none"), false, report.Review, "not configured"},
		{"not reported, critical", nil, nil, true, report.Review, "isolcpus and nohz_full not reported"},
		{"nohz missing", s("4-31"), nil, true, report.Review, "nohz_full not reported"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			inv.Hosts[0].Isolcpus, inv.Hosts[0].NohzFull = tc.isolcpus, tc.nohz
			if !tc.critical {
				inv.LatencyTargets[0].MaxLatencyUs = i(20000)
			}
			want(t, sev(t, inv, "latency-001"), tc.sev, tc.msg)
		})
	}
}

func TestLatencyIRQRule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "latency-002"), report.Ready, "")
	inv.Hosts[0].IRQAffinityConfigured = nil
	want(t, sev(t, inv, "latency-002"), report.Review, "not reported")
	inv.Hosts[0].IRQAffinityConfigured = b(false)
	want(t, sev(t, inv, "latency-002"), report.Blocked, "not configured")
	inv.LatencyTargets[0].MaxLatencyUs = i(5000)
	want(t, sev(t, inv, "latency-002"), report.Review, "not configured")
}

func TestLatencyNUMARule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "latency-003"), report.Ready, "")
	inv.Hosts[0].NICs[0].NUMANode = nil
	want(t, sev(t, inv, "latency-003"), report.Review, "NIC NUMA placement not reported for n0")
	inv.Hosts[0].NUMANodes = i(1) // single node: placement irrelevant
	want(t, sev(t, inv, "latency-003"), report.Ready, "")
	inv.Hosts[0].NUMANodes = nil
	want(t, sev(t, inv, "latency-003"), report.Review, "NUMA node count not reported")
}

func TestLatencyScope(t *testing.T) {
	inv := goodInventory()
	bad := goodHost("h2")
	bad.Isolcpus, bad.NohzFull, bad.IRQAffinityConfigured = s("none"), s("none"), b(false)
	inv.Hosts = append(inv.Hosts, bad)

	// h2 is not covered by any target: its missing isolation is out of scope.
	want(t, sev(t, inv, "latency-001"), report.Ready, "")

	// A target that names no hosts covers every host.
	inv.LatencyTargets = []inventory.LatencyTarget{{Name: "all", MaxLatencyUs: i(800)}}
	f := sev(t, inv, "latency-001")
	want(t, f, report.Blocked, "h2")
	if len(f.Affected) != 1 || f.Affected[0] != "h2" {
		t.Errorf("affected = %v", f.Affected)
	}
}

func TestLatencyTargetRule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "latency-004"), report.Ready, "urllc (500 µs, URLLC-critical)")

	inv.LatencyTargets[0].MaxLatencyUs = nil
	want(t, sev(t, inv, "latency-004"), report.Review, "max_latency_us not reported")

	// No targets: everything checked, nothing critical, Review noted.
	inv.LatencyTargets = nil
	inv.Hosts[0].Isolcpus = s("none")
	f := Evaluate(inv)
	want(t, find(t, f, "latency-004"), report.Review, "no latency targets declared")
	want(t, find(t, f, "latency-001"), report.Review, "not configured") // never Blocked without a URLLC target
}

func TestEBPFKernelRule(t *testing.T) {
	tests := []struct {
		name string
		kver string
		btf  *bool
		sev  report.Severity
		msg  string
	}{
		{"5.14 with btf", "5.14.0-362.el9.x86_64", b(true), report.Ready, ""},
		{"exactly 5.10", "5.10.0", b(true), report.Ready, ""},
		{"v prefix", "v6.1.0", b(true), report.Ready, ""},
		{"5.9 review", "5.9.16", b(true), report.Review, "older than 5.10"},
		{"4.18 review", "4.18.0-305.el8", b(true), report.Review, "older than 5.10"},
		{"4.9 blocked", "4.9.0", b(true), report.Blocked, "too old"},
		{"no btf", "5.15.0", b(false), report.Review, "without BTF"},
		{"btf not reported", "5.15.0", nil, report.Review, "BTF presence not reported"},
		{"version missing", "", b(true), report.Review, "kernel version not reported"},
		{"version garbage", "latest", b(true), report.Review, "not recognised"},
		{"5.100 is newer than 5.10", "5.100.1", b(true), report.Ready, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			inv.Hosts[0].KernelVersion, inv.Hosts[0].BTFPresent = tc.kver, tc.btf
			want(t, sev(t, inv, "ebpf-001"), tc.sev, tc.msg)
		})
	}
}

func TestEBPFCapabilityRule(t *testing.T) {
	for _, tc := range []struct {
		name string
		caps []string
		sev  report.Severity
		msg  string
	}{
		{"ready", []string{"bpf", "xdp", "tc"}, report.Ready, ""},
		{"cap_ prefix and case", []string{"CAP_BPF", "XDP", "TC"}, report.Ready, ""},
		{"sys_admin implies bpf", []string{"cap_sys_admin", "xdp", "tc"}, report.Ready, ""},
		{"missing xdp", []string{"bpf", "tc"}, report.Review, "missing xdp"},
		{"empty list", []string{}, report.Review, "missing bpf, xdp, tc"},
		{"not reported", nil, report.Review, "not reported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			inv.Hosts[0].EBPFCapabilities = tc.caps
			want(t, sev(t, inv, "ebpf-002"), tc.sev, tc.msg)
		})
	}
}

func TestStorageRules(t *testing.T) {
	t.Run("latency", func(t *testing.T) {
		for _, tc := range []struct {
			class string
			sev   report.Severity
		}{{"low", report.Ready}, {"ultra-low", report.Ready}, {"medium", report.Review}, {"high", report.Review}, {"", report.Review}, {"???", report.Review}} {
			inv := goodInventory()
			inv.Storage[0].LatencyClass = tc.class
			inv.Storage[0].P99LatencyUs = nil // otherwise the class is derived
			want(t, sev(t, inv, "storage-001"), tc.sev, "")
		}
	})
	t.Run("multipath", func(t *testing.T) {
		inv := goodInventory()
		want(t, sev(t, inv, "storage-002"), report.Ready, "")
		inv.Storage[0].Multipath = nil
		want(t, sev(t, inv, "storage-002"), report.Review, "multipath not reported")
		inv.Storage[0].Multipath = b(false)
		want(t, sev(t, inv, "storage-002"), report.Review, "multipath disabled")
		// Ceph is replicated by design; multipath does not apply.
		inv.Storage[0] = inventory.Storage{Name: "ceph", Type: "Ceph", LatencyClass: "low"}
		want(t, sev(t, inv, "storage-002"), report.Ready, "")
		inv.Storage[0] = inventory.Storage{Name: "san", Type: "iSCSI"}
		want(t, sev(t, inv, "storage-002"), report.Review, "multipath not reported")
	})
	t.Run("atlas", func(t *testing.T) {
		for _, tc := range []struct {
			typ string
			sev report.Severity
		}{{"NVMe", report.Ready}, {"Ceph", report.Ready}, {"ceph-rbd", report.Ready}, {"ZFS", report.Ready}, {"iscsi", report.Review}, {"vmfs", report.Review}, {"", report.Review}} {
			inv := goodInventory()
			inv.Storage[0].Type = tc.typ
			want(t, sev(t, inv, "storage-003"), tc.sev, "")
		}
	})
}
