package rules

import (
	"strings"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

func TestNUMAPlacementRule(t *testing.T) {
	tests := []struct {
		name string
		mut  func(inv *inventory.Inventory)
		sev  report.Severity
		msg  string
	}{
		{"aligned", func(*inventory.Inventory) {}, report.Ready, ""},
		{"no host", func(inv *inventory.Inventory) { inv.VNFs[0].Host = ""; inv.VNFs[0].Interfaces[0].HostNIC = "" }, report.Review, "placement (host) not reported"},
		{"host numa unknown", func(inv *inventory.Inventory) { inv.Hosts[0].NUMANodes = nil }, report.Review, "NUMA node count of host h1"},
		{"single node host", func(inv *inventory.Inventory) {
			inv.Hosts[0].NUMANodes = i(1)
			inv.VNFs[0].NUMANode = nil
		}, report.Ready, ""},
		{"vcpu node unknown", func(inv *inventory.Inventory) { inv.VNFs[0].NUMANode = nil }, report.Review, "vCPU NUMA node not reported"},
		{"interfaces unknown", func(inv *inventory.Inventory) { inv.VNFs[0].Interfaces = nil }, report.Review, "interfaces not reported"},
		{"nic node unknown", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].NUMANode = nil }, report.Review, "NUMA node of interface n3"},
		{"interface override wins", func(inv *inventory.Inventory) {
			inv.Hosts[0].NICs[0].NUMANode = nil
			inv.VNFs[0].Interfaces[0].NUMANode = i(0)
		}, report.Ready, ""},
		{"misaligned sensitive", func(inv *inventory.Inventory) { inv.VNFs[0].NUMANode = i(1) }, report.Blocked, "cross-NUMA"},
		{"misaligned non-sensitive", func(inv *inventory.Inventory) {
			inv.VNFs[0].NUMANode = i(1)
			inv.VNFs[0].LatencySensitive = b(false)
		}, report.Review, "cross-NUMA"},
		{"virtio ignored", func(inv *inventory.Inventory) {
			inv.VNFs[0].NUMANode = i(1)
			inv.VNFs[0].Interfaces[0].Type = "virtio"
		}, report.Ready, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			tc.mut(inv)
			want(t, sev(t, inv, "numa-001"), tc.sev, tc.msg)
		})
	}
}

func TestCPUPinningRule(t *testing.T) {
	tests := []struct {
		name string
		mut  func(inv *inventory.Inventory)
		sev  report.Severity
		msg  string
	}{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"policy missing", func(inv *inventory.Inventory) { inv.VNFs[0].CPUPolicy = "" }, report.Review, "cpu_policy not reported"},
		{"shared sensitive", func(inv *inventory.Inventory) { inv.VNFs[0].CPUPolicy = "shared" }, report.Blocked, "floating"},
		{"shared non-sensitive is fine", func(inv *inventory.Inventory) {
			inv.VNFs[0].CPUPolicy = "shared"
			inv.VNFs[0].Slices = nil
		}, report.Ready, ""},
		{"unknown policy", func(inv *inventory.Inventory) { inv.VNFs[0].CPUPolicy = "turbo" }, report.Review, "unrecognised"},
		{"thread policy prefer on SMT", func(inv *inventory.Inventory) { inv.VNFs[0].CPUThreadPolicy = "prefer" }, report.Review, "siblings may be shared"},
		{"thread policy missing", func(inv *inventory.Inventory) { inv.VNFs[0].CPUThreadPolicy = "" }, report.Review, "cpu_thread_policy not reported"},
		{"no SMT makes thread policy moot", func(inv *inventory.Inventory) {
			inv.VNFs[0].CPUThreadPolicy = ""
			inv.Hosts[0].SMTEnabled = b(false)
		}, report.Ready, ""},
		{"pinned outside isolcpus", func(inv *inventory.Inventory) { inv.VNFs[0].PinnedCPUs = "0-5" }, report.Blocked, "0,1,2,3 on h1 are not in isolcpus"},
		{"pinned outside isolcpus non-sensitive", func(inv *inventory.Inventory) {
			inv.VNFs[0].PinnedCPUs = "0-5"
			inv.VNFs[0].Slices = nil
		}, report.Review, "not in isolcpus"},
		{"isolcpus with flags", func(inv *inventory.Inventory) { inv.Hosts[0].Isolcpus = s("managed_irq,domain,4-31") }, report.Ready, ""},
		{"overlap", func(inv *inventory.Inventory) {
			w := goodVNF("w")
			w.PinnedCPUs = "6-9"
			inv.VNFs = append(inv.VNFs, w)
		}, report.Blocked, "overlap with v1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			tc.mut(inv)
			want(t, sev(t, inv, "cpu-pin-001"), tc.sev, tc.msg)
		})
	}
}

func TestSliceRule(t *testing.T) {
	inv := goodInventory()
	f := sev(t, inv, "slice-001")
	want(t, f, report.Ready, "urllc (SST 2 URLLC, 1 VNF(s))")

	inv = goodInventory()
	inv.Slices = append(inv.Slices, inventory.Slice{Name: "iot", SST: i(3)})
	want(t, sev(t, inv, "slice-001"), report.Review, "iot: no VNF serves this slice")

	inv = goodInventory()
	inv.Slices[0].SST = nil
	want(t, sev(t, inv, "slice-001"), report.Review, "sst not reported")

	inv = goodInventory()
	inv.Slices[0].SST = i(42)
	inv.Slices[0].LatencyTarget = ""
	want(t, sev(t, inv, "slice-001"), report.Review, "neither standardised")

	inv = goodInventory()
	inv.Slices[0].LatencyTarget = ""
	want(t, sev(t, inv, "slice-001"), report.Review, "no latency target of 1000")

	// URLLC VNF placed outside the slice's target hosts.
	inv = goodInventory()
	inv.Hosts = append(inv.Hosts, goodHost("h2"))
	inv.VNFs[0].Host = "h2"
	want(t, sev(t, inv, "slice-001"), report.Blocked, "outside latency target urllc")

	// ...unless it is explicitly not latency-sensitive (control plane).
	inv.VNFs[0].LatencySensitive = b(false)
	want(t, sev(t, inv, "slice-001"), report.Ready, "")

	inv = goodInventory()
	inv.VNFs[0].Host = ""
	inv.VNFs[0].Interfaces[0].HostNIC = ""
	want(t, sev(t, inv, "slice-001"), report.Review, "placement of v1 not reported")
}

func TestVFExhaustionRule(t *testing.T) {
	tests := []struct {
		name string
		mut  func(inv *inventory.Inventory)
		sev  report.Severity
		msg  string
	}{
		{"headroom", func(*inventory.Inventory) {}, report.Ready, ""},
		{"near exhaustion", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].SRIOVVFsInUse = i(8) }, report.Review, "8 of 8 VFs in use"},
		{"at max", func(inv *inventory.Inventory) {
			n := &inv.Hosts[0].NICs[0]
			n.SRIOVMaxVFs, n.SRIOVVFsInUse = i(8), i(8)
		}, report.Review, "already at sriov_max_vfs"},
		{"oversubscribed by interfaces", func(inv *inventory.Inventory) {
			inv.Hosts[0].NICs[0].SRIOVVFsCreated = i(1)
			inv.Hosts[0].NICs[0].SRIOVVFsInUse = nil
			inv.VNFs[0].Interfaces = append(inv.VNFs[0].Interfaces, inventory.Interface{Name: "n6", Type: "direct", HostNIC: "n0"})
		}, report.Blocked, "2 VFs needed but only 1 created"},
		{"beyond hardware max", func(inv *inventory.Inventory) {
			n := &inv.Hosts[0].NICs[0]
			n.SRIOVMaxVFs, n.SRIOVVFsCreated, n.SRIOVVFsInUse = i(8), i(8), i(9)
		}, report.Blocked, "exceeds hardware max 8"},
		{"usage unknown", func(inv *inventory.Inventory) {
			inv.Hosts[0].NICs[0].SRIOVVFsInUse = nil
			inv.VNFs[0].Interfaces = nil
		}, report.Review, "VF usage not reported"},
		{"no pools", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].SRIOVVFsCreated = i(0) }, report.Review, "no VF pools"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			tc.mut(inv)
			want(t, sev(t, inv, "hw-sriov-002"), tc.sev, tc.msg)
		})
	}
}

func TestIOMMURule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "hw-iommu-001"), report.Ready, "")
	inv.Hosts[0].IOMMUEnabled = nil
	want(t, sev(t, inv, "hw-iommu-001"), report.Review, "IOMMU state not reported")
	inv.Hosts[0].IOMMUEnabled = b(false)
	want(t, sev(t, inv, "hw-iommu-001"), report.Blocked, "IOMMU disabled while VFs")

	inv = goodInventory()
	n := &inv.Hosts[0].NICs[0]
	n.SRIOVVFsCreated, n.DPDKBoundDriver = i(0), ""
	inv.Hosts[0].IOMMUEnabled = b(false)
	want(t, sev(t, inv, "hw-iommu-001"), report.Review, "cannot be assigned")

	inv = goodInventory()
	inv.Hosts[0].NICs = []inventory.NIC{{Name: "mgmt", SRIOVCapable: b(false)}}
	inv.Hosts[0].IOMMUEnabled = nil
	want(t, sev(t, inv, "hw-iommu-001"), report.Ready, "")
}

func TestDPDKVersionRule(t *testing.T) {
	for _, tc := range []struct {
		host, guest string
		sev         report.Severity
		msg         string
	}{
		{"23.11.1", "23.11", report.Ready, ""},
		{"v22.11.4", "", report.Ready, ""},
		{"dpdk-21.11", "", report.Ready, ""},
		{"", "", report.Review, "dpdk_version not reported"},
		{"21.08", "", report.Review, "older than 21.11"},
		{"23.07", "", report.Review, "not an LTS"},
		{"18.11.2", "", report.Blocked, "predates ABI stability"},
		{"23.11", "17.05", report.Blocked, "predates"},
		{"banana", "", report.Review, "not recognised"},
	} {
		t.Run(tc.host+"/"+tc.guest, func(t *testing.T) {
			inv := goodInventory()
			inv.Hosts[0].DPDKVersion = tc.host
			inv.VNFs[0].DPDKVersion = tc.guest
			want(t, sev(t, inv, "dpdk-002"), tc.sev, tc.msg)
		})
	}

	t.Run("vhost-user LTS mismatch", func(t *testing.T) {
		inv := goodInventory()
		inv.VNFs[0].Interfaces = append(inv.VNFs[0].Interfaces, inventory.Interface{Name: "vh", Type: "vhost-user"})
		inv.VNFs[0].DPDKVersion = "21.11"
		want(t, sev(t, inv, "dpdk-002"), report.Review, "different LTS lines")
	})
	t.Run("no dpdk at all", func(t *testing.T) {
		inv := goodInventory()
		inv.Hosts[0].DPDKVersion = ""
		inv.Hosts[0].NICs[0].DPDKBoundDriver = ""
		inv.VNFs[0].DPDKVersion = ""
		want(t, sev(t, inv, "dpdk-002"), report.Review, "no DPDK data plane")
	})
	if ltsLine(2203) != 2211 || ltsLine(2211) != 2211 || ltsLine(2112) != 2211 {
		t.Error("ltsLine")
	}
}

func TestMTURule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "net-mtu-001"), report.Ready, "")
	inv.VNFs[0].Interfaces[0].MTU = nil
	inv.Hosts[0].NICs[0].MTU = nil
	want(t, sev(t, inv, "net-mtu-001"), report.Review, "MTU not reported")
	inv.Hosts[0].NICs[0].MTU = i(1500)
	want(t, sev(t, inv, "net-mtu-001"), report.Review, "below 1600")
	inv.Hosts[0].NICs[0].MTU = i(1600)
	want(t, sev(t, inv, "net-mtu-001"), report.Ready, "")
	inv.VNFs[0].Interfaces[0].MTU = i(9000)
	want(t, sev(t, inv, "net-mtu-001"), report.Blocked, "exceeds host NIC n0 MTU 1600")

	inv = goodInventory()
	n := &inv.Hosts[0].NICs[0]
	n.SRIOVVFsCreated, n.DPDKBoundDriver, n.MTU = i(0), "", nil
	inv.VNFs[0].Interfaces = nil
	want(t, sev(t, inv, "net-mtu-001"), report.Review, "no data-plane NICs")
}

func TestCPUPowerRule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "cpu-power-001"), report.Ready, "")
	inv.Hosts[0].CPUGovernor = "powersave"
	want(t, sev(t, inv, "cpu-power-001"), report.Blocked, "powersave")
	inv.LatencyTargets[0].MaxLatencyUs = i(10000)
	want(t, sev(t, inv, "cpu-power-001"), report.Review, "powersave")

	inv = goodInventory()
	inv.Hosts[0].CPUGovernor, inv.Hosts[0].MaxCState = "", nil
	want(t, sev(t, inv, "cpu-power-001"), report.Review, "governor not reported")
	inv.Hosts[0].CPUGovernor, inv.Hosts[0].MaxCState = "performance", i(6)
	want(t, sev(t, inv, "cpu-power-001"), report.Blocked, "max_cstate=6")

	// Hosts outside every latency target are not assessed.
	inv = goodInventory()
	inv.LatencyTargets[0].Hosts = []string{"h2"}
	inv.Hosts = append(inv.Hosts, goodHost("h2"))
	inv.Hosts[0].CPUGovernor = "powersave"
	want(t, sev(t, inv, "cpu-power-001"), report.Ready, "")
}

func TestTimingRule(t *testing.T) {
	ran := func() *inventory.Inventory {
		inv := goodInventory()
		inv.VNFs[0].Type = "vDU"
		return inv
	}
	tests := []struct {
		name string
		inv  *inventory.Inventory
		mut  func(ts *inventory.TimeSync)
		sev  report.Severity
		msg  string
	}{
		{"ran ptp ok", ran(), func(*inventory.TimeSync) {}, report.Ready, ""},
		{"ran on ntp", ran(), func(ts *inventory.TimeSync) { ts.Protocol = "ntp" }, report.Blocked, "fronthaul needs PTP"},
		{"ran ptp unlocked", ran(), func(ts *inventory.TimeSync) { ts.Synced = b(false) }, report.Blocked, "PTP not locked"},
		{"ran lock unknown", ran(), func(ts *inventory.TimeSync) { ts.Synced = nil }, report.Review, "lock state not reported"},
		{"ran profile unknown", ran(), func(ts *inventory.TimeSync) { ts.PTPProfile = "" }, report.Review, "PTP profile not reported"},
		{"ran default profile", ran(), func(ts *inventory.TimeSync) { ts.PTPProfile = "default" }, report.Review, "not a telecom profile"},
		{"core on chrony", goodInventory(), func(ts *inventory.TimeSync) { ts.Protocol = "chrony"; ts.PTPProfile = "" }, report.Ready, ""},
		{"core unsynced", goodInventory(), func(ts *inventory.TimeSync) { ts.Protocol = "ntp"; ts.Synced = b(false) }, report.Review, "not synchronised"},
		{"core none", goodInventory(), func(ts *inventory.TimeSync) { ts.Protocol = "none" }, report.Review, "no time synchronisation"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.mut(tc.inv.Hosts[0].TimeSync)
			want(t, sev(t, tc.inv, "timing-001"), tc.sev, tc.msg)
		})
	}
	inv := goodInventory()
	inv.Hosts[0].TimeSync = nil
	want(t, sev(t, inv, "timing-001"), report.Review, "time synchronisation not reported")

	for typ, isRAN := range map[string]bool{"vDU": true, "O-DU": true, "vCU-CP": true, "vRAN": true, "vUDM": false, "vSecurity": false, "Druid": false} {
		if ranTypeRe.MatchString(typ) != isRAN {
			t.Errorf("ranTypeRe(%q) = %v", typ, !isRAN)
		}
	}
}

func TestStorageVNFRule(t *testing.T) {
	inv := goodInventory()
	want(t, sev(t, inv, "storage-004"), report.Ready, "")

	inv.VNFs[0].StorageBackend = ""
	want(t, sev(t, inv, "storage-004"), report.Review, "storage_backend not reported")

	for _, tc := range []struct {
		class string
		p99   *int
		sens  bool
		sev   report.Severity
	}{
		{"high", nil, true, report.Blocked},
		{"medium", nil, true, report.Review},
		{"high", nil, false, report.Ready},
		{"", i(800), true, report.Ready},
		{"", i(5000), true, report.Review},
		{"", i(50000), true, report.Blocked},
		{"", nil, true, report.Review},
	} {
		inv := goodInventory()
		inv.Storage[0].LatencyClass, inv.Storage[0].P99LatencyUs = tc.class, tc.p99
		inv.VNFs[0].LatencySensitive = b(tc.sens)
		want(t, sev(t, inv, "storage-004"), tc.sev, "")
	}

	// storage-001 uses measured latency.
	inv = goodInventory()
	inv.Storage[0].P99LatencyUs = i(4000)
	want(t, sev(t, inv, "storage-001"), report.Review, "measured p99 is 4000")
	inv.Storage[0].LatencyClass = ""
	want(t, sev(t, inv, "storage-001"), report.Review, "medium latency class")
	inv.Storage[0].P99LatencyUs = i(300)
	want(t, sev(t, inv, "storage-001"), report.Ready, "")
}

func TestDRRule(t *testing.T) {
	inv := goodInventory()
	f := sev(t, inv, "dr-001")
	want(t, f, report.Ready, "Sites: dc1, dc2")

	tests := []struct {
		name string
		mut  func(inv *inventory.Inventory)
		msg  string
	}{
		{"no sites", func(inv *inventory.Inventory) { inv.Sites = nil; inv.Hosts[0].Site = "" }, "sites not reported"},
		{"single site", func(inv *inventory.Inventory) { inv.Sites = inv.Sites[:1]; inv.VNFs[0].DRSite = "" }, "single site dc1"},
		{"no strategy", func(inv *inventory.Inventory) { inv.VNFs[0].DRStrategy = "" }, "dr_strategy not reported"},
		{"none", func(inv *inventory.Inventory) { inv.VNFs[0].DRStrategy = "none" }, "no DR protection"},
		{"same site", func(inv *inventory.Inventory) { inv.VNFs[0].DRSite = "dc1" }, "same as the primary site"},
		{"no dr site", func(inv *inventory.Inventory) { inv.VNFs[0].DRSite = "" }, "dr_site not reported"},
		{"storage", func(inv *inventory.Inventory) { inv.Storage[0].Replication = "none" }, "not replicated"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			tc.mut(inv)
			f := sev(t, inv, "dr-001")
			if f.Severity != report.Review || !strings.Contains(f.Description, tc.msg) {
				t.Errorf("%s: %s", f.Severity, f.Description)
			}
			for _, a := range f.Affected {
				if a == estateWide {
					t.Error("estate-wide pseudo entity must not be listed as affected")
				}
			}
		})
	}
	// Never Blocked, even when everything is missing.
	bad := goodInventory()
	bad.Sites, bad.Hosts[0].Site = nil, ""
	bad.VNFs[0].DRStrategy = "none"
	if f := sev(t, bad, "dr-001"); f.Severity == report.Blocked {
		t.Error("dr-001 must never block")
	}
}

func TestKernelCmdlineFeedsRules(t *testing.T) {
	inv := goodInventory()
	h := &inv.Hosts[0]
	h.Isolcpus, h.NohzFull, h.Hugepages, h.MaxCState, h.IOMMUEnabled = nil, nil, nil, nil, nil
	h.KernelCmdline = "intel_iommu=on iommu=pt default_hugepagesz=1G hugepagesz=1G hugepages=8 isolcpus=4-31 nohz_full=4-31 processor.max_cstate=1"
	inv.ApplyKernelCmdline()
	for _, id := range []string{"latency-001", "hugepages-001", "cpu-power-001", "hw-iommu-001", "cpu-pin-001"} {
		want(t, sev(t, inv, id), report.Ready, "")
	}
}
