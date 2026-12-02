package rules

import (
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

type invCase struct {
	name string
	mod  func(*inventory.Inventory)
	sev  report.Severity
	msg  string
}

func runCases(t *testing.T, id string, cases []invCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inv := goodInventory()
			tc.mod(inv)
			want(t, sev(t, inv, id), tc.sev, tc.msg)
		})
	}
}

// ranInventory turns the good inventory into a RAN (vDU) estate.
func ranInventory(inv *inventory.Inventory) {
	inv.VNFs[0].Type = "vDU"
	inv.Hosts[0].KernelVersion = "5.14.0-362.8.1.rt14.343.el9_3.x86_64"
	inv.Hosts[0].TurboEnabled = b(false)
	inv.Hosts[0].TimeSync.Role = "T-TSC"
}

func TestIsolationCompleteness(t *testing.T) {
	runCases(t, "latency-005", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"rcu not reported", func(inv *inventory.Inventory) { inv.Hosts[0].RCUNocbs = nil }, report.Review, "rcu_nocbs not reported"},
		{"rcu off on critical host", func(inv *inventory.Inventory) { inv.Hosts[0].RCUNocbs = s("") }, report.Blocked, "RCU callbacks"},
		{"rcu partial", func(inv *inventory.Inventory) { inv.Hosts[0].RCUNocbs = s("8-31") }, report.Review, "rcu_nocbs does not cover isolated CPUs 4-7"},
		{"nohz partial", func(inv *inventory.Inventory) { inv.Hosts[0].NohzFull = s("4-15,20") }, report.Review, "16-19,21-31"},
		{"cpu0 isolated", func(inv *inventory.Inventory) {
			inv.Hosts[0].Isolcpus, inv.Hosts[0].NohzFull, inv.Hosts[0].RCUNocbs = s("0-31"), s("0-31"), s("0-31")
		}, report.Review, "CPU 0 is isolated"},
		{"no housekeeping", func(inv *inventory.Inventory) { inv.Hosts[0].LogicalCPUs = i(28) }, report.Blocked, "no housekeeping CPU"},
		{"isolcpus not reported", func(inv *inventory.Inventory) { inv.Hosts[0].Isolcpus = nil }, report.Review, "not reported"},
	})
}

func TestNICIRQAffinity(t *testing.T) {
	runCases(t, "latency-006", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"overlap critical", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[1].IRQAffinity = s("0-5") }, report.Blocked, "isolated CPUs 4-5"},
		{"not reported", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[1].IRQAffinity = nil }, report.Review, "IRQ affinity not reported"},
		{"not pinned", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[1].IRQAffinity = s("none") }, report.Blocked, "irqbalance"},
		{"non-critical overlap is review", func(inv *inventory.Inventory) {
			inv.Slices = nil
			inv.VNFs[0].Slices = nil
			inv.LatencyTargets[0].MaxLatencyUs = i(5000) // in scope, not URLLC-critical
			inv.Hosts[0].NICs[1].IRQAffinity = s("4")
		}, report.Review, "isolated CPUs 4"},
	})
}

func TestHugepageDistribution(t *testing.T) {
	runCases(t, "hugepages-002", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"per-numa missing", func(inv *inventory.Inventory) { inv.Hosts[0].Hugepages.PerNUMA = nil }, report.Review, "per-NUMA"},
		{"one node empty", func(inv *inventory.Inventory) {
			inv.Hosts[0].Hugepages.PerNUMA = []inventory.HugepagesNode{{Node: 0, Count1G: i(16)}, {Node: 1, Count1G: i(0)}}
		}, report.Review, "some NUMA nodes only"},
		{"demand exceeds node", func(inv *inventory.Inventory) { inv.VNFs[0].MemoryMB = i(16384) }, report.Blocked, "exceeds NUMA node 0 pool 8192 MiB"},
		{"only 2M on dpdk host", func(inv *inventory.Inventory) {
			inv.Hosts[0].Hugepages = &inventory.Hugepages{Count2M: i(4096), PerNUMA: []inventory.HugepagesNode{{Node: 0, Count2M: i(2048)}, {Node: 1, Count2M: i(2048)}}}
			inv.VNFs[0].MemoryMB = i(2048)
		}, report.Review, "only 2M"},
		{"node missing", func(inv *inventory.Inventory) {
			inv.Hosts[0].Hugepages.PerNUMA = inv.Hosts[0].Hugepages.PerNUMA[:1]
		}, report.Review, "NUMA node 1 missing"},
		{"no free pages", func(inv *inventory.Inventory) { inv.Hosts[0].Hugepages.PerNUMA[1].Free1G = i(0) }, report.Review, "no free huge pages"},
	})
}

func TestVFSecurity(t *testing.T) {
	runCases(t, "hw-sriov-003", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"spoofchk unknown", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].VFSpoofchk = nil }, report.Review, "spoof checking not reported"},
		{"spoofchk off", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].VFSpoofchk = b(false) }, report.Review, "forge"},
		{"trust required but off", func(inv *inventory.Inventory) {
			inv.VNFs[0].Interfaces[0].RequiresTrust = b(true)
			inv.Hosts[0].NICs[0].VFTrust = b(false)
		}, report.Blocked, "requires VF trust"},
		{"trust required unknown", func(inv *inventory.Inventory) { inv.VNFs[0].Interfaces[0].RequiresTrust = b(true) }, report.Review, "not reported"},
		{"trust required and on", func(inv *inventory.Inventory) {
			inv.VNFs[0].Interfaces[0].RequiresTrust = b(true)
			inv.Hosts[0].NICs[0].VFTrust = b(true)
			inv.Hosts[0].NICs[0].VFSpoofchk = b(false)
		}, report.Ready, ""},
		{"trust without need", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].VFTrust = b(true) }, report.Review, "no interface declares"},
		{"no VF pools", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].SRIOVVFsCreated = i(0) }, report.Review, "inventory:"},
	})
}

func TestPMDAvailability(t *testing.T) {
	runCases(t, "dpdk-003", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"pmd in build", func(inv *inventory.Inventory) { inv.Hosts[0].DPDKPMDs = []string{"net_ice", "net_mlx5"} }, report.Ready, ""},
		{"pmd missing from build", func(inv *inventory.Inventory) { inv.Hosts[0].DPDKPMDs = []string{"net_mlx5"} }, report.Blocked, "lacks net_ice"},
		{"unknown driver", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].Driver = "foo" }, report.Review, "no known upstream DPDK PMD"},
		{"driver missing", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].Driver = "" }, report.Review, "kernel driver not reported"},
		{"bound driver only", func(inv *inventory.Inventory) { inv.Hosts[0].NICs[0].Driver = "vfio-pci" }, report.Review, "original kernel driver"},
	})
	if PMDFor("MLX5_CORE") != "net_mlx5" || PMDFor("nope") != "" {
		t.Error("PMDFor mapping")
	}
}

func TestPTPQuality(t *testing.T) {
	runCases(t, "timing-002", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"holdover", func(inv *inventory.Inventory) { inv.Hosts[0].TimeSync.ClockClass = i(7) }, report.Review, "holdover"},
		{"free-running non-RAN", func(inv *inventory.Inventory) { inv.Hosts[0].TimeSync.ClockClass = i(248) }, report.Review, "clockClass 248"},
		{"free-running RAN", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].TimeSync.ClockClass = i(248) }, report.Blocked, "clockClass 248"},
		{"offset RAN", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].TimeSync.MaxOffsetNs = i(-2000) }, report.Blocked, "2000 ns"},
		{"offset non-RAN", func(inv *inventory.Inventory) { inv.Hosts[0].TimeSync.MaxOffsetNs = i(2000) }, report.Review, "2000 ns"},
		{"missing", func(inv *inventory.Inventory) {
			inv.Hosts[0].TimeSync.ClockClass, inv.Hosts[0].TimeSync.MaxOffsetNs = nil, nil
		}, report.Review, "clockClass not reported"},
		{"RAN role missing", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].TimeSync.Role = "" }, report.Review, "role not reported"},
		{"RAN ordinary default profile", func(inv *inventory.Inventory) {
			ranInventory(inv)
			inv.Hosts[0].TimeSync.Role, inv.Hosts[0].TimeSync.PTPProfile = "OC", "default"
		}, report.Review, "ordinary clock"},
	})
}

func TestSliceIsolation(t *testing.T) {
	embb := func(inv *inventory.Inventory, iso string, vlans ...int) {
		inv.Slices = append(inv.Slices, inventory.Slice{Name: "embb", SST: i(1), Isolation: iso, VLANs: vlans})
	}
	runCases(t, "slice-002", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"not reported", func(inv *inventory.Inventory) { inv.Slices[0].Isolation = "" }, report.Review, "isolation not reported"},
		{"urllc shared", func(inv *inventory.Inventory) { inv.Slices[0].Isolation = "shared" }, report.Blocked, "shares the data plane"},
		{"embb shared", func(inv *inventory.Inventory) { embb(inv, "shared", 200) }, report.Review, "embb"},
		{"vlan overlap", func(inv *inventory.Inventory) { embb(inv, "vlan", 100) }, report.Blocked, "VLAN 100 also used by slice urllc"},
		{"vlan without vlans", func(inv *inventory.Inventory) { embb(inv, "vlan") }, report.Review, "no VLANs reported"},
		{"dedicated pf shared", func(inv *inventory.Inventory) {
			inv.Slices[0].Isolation = "dedicated-pf"
			embb(inv, "vlan", 200)
			v := goodVNF("v2")
			v.Slices = []string{"embb"}
			inv.VNFs = append(inv.VNFs, v)
		}, report.Blocked, "PF is not dedicated"},
		{"interface VLAN mismatch", func(inv *inventory.Inventory) { inv.VNFs[0].Interfaces[0].VLAN = i(300) }, report.Review, "VLAN 300"},
		{"unknown isolation", func(inv *inventory.Inventory) { inv.Slices[0].Isolation = "magic" }, report.Review, "unrecognised"},
	})
}

func TestStorageTail(t *testing.T) {
	runCases(t, "storage-005", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"percentiles missing", func(inv *inventory.Inventory) { inv.Storage[0].P50LatencyUs = nil }, report.Review, "p50 latency not reported"},
		{"long tail", func(inv *inventory.Inventory) {
			inv.Storage[0].P999LatencyUs = i(4000)
			inv.Storage[0].P99LatencyUs = i(300)
		}, report.Review, "long latency tail"},
		{"sensitive tail", func(inv *inventory.Inventory) { inv.Storage[0].P999LatencyUs = i(9000) }, report.Blocked, "serves latency-sensitive v1"},
		{"single path", func(inv *inventory.Inventory) { inv.Storage[0].MultipathPaths = i(1) }, report.Review, "only 1 active path"},
		{"paths unknown", func(inv *inventory.Inventory) { inv.Storage[0].MultipathPaths = nil }, report.Review, "active path count"},
	})
}

func TestRANPower(t *testing.T) {
	runCases(t, "ran-power-001", []invCase{
		{"no RAN typed estate", func(*inventory.Inventory) {}, report.Ready, ""},
		{"untyped VNF", func(inv *inventory.Inventory) { inv.VNFs[0].Type = "" }, report.Review, "no type"},
		{"RAN ready", ranInventory, report.Ready, ""},
		{"RAN powersave", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].CPUGovernor = "powersave" }, report.Blocked, "powersave"},
		{"RAN deep cstates", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].MaxCState = i(6) }, report.Blocked, "C6"},
		{"RAN turbo", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].TurboEnabled = b(true) }, report.Review, "turbo enabled"},
		{"RAN turbo unknown", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].TurboEnabled = nil }, report.Review, "turbo state not reported"},
	})
}

func TestRANRealtimeKernel(t *testing.T) {
	runCases(t, "ran-rt-001", []invCase{
		{"RAN rt kernel", ranInventory, report.Ready, ""},
		{"RAN non-rt", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].KernelVersion = "5.14.0-362.el9" }, report.Blocked, "non-RT kernel"},
		{"RAN explicit flag wins", func(inv *inventory.Inventory) {
			ranInventory(inv)
			inv.Hosts[0].KernelVersion = "5.14.0-362.el9"
			inv.Hosts[0].RealtimeKernel = b(true)
		}, report.Ready, ""},
		{"RAN unknown", func(inv *inventory.Inventory) { ranInventory(inv); inv.Hosts[0].KernelVersion = "" }, report.Review, "kernel type not reported"},
	})
	for k, want := range map[string]bool{
		"6.1.0-18-rt-amd64": true, "5.15.0-1032-realtime": true, "4.18.0-305.rt7.72.el8.x86_64": true,
		"5.14.0-362.el9": false, "6.8.0-31-generic": false, "5.10.0-28-cloud-amd64": false,
	} {
		got := IsRTKernel(inventory.Host{KernelVersion: k})
		if got == nil || *got != want {
			t.Errorf("IsRTKernel(%q) = %v, want %v", k, got, want)
		}
	}
}

func TestHostCompliance(t *testing.T) {
	comp := func(inv *inventory.Inventory) {
		inv.VNFs[0].ComplianceRequired = true
		inv.Hosts[0].SecureBoot = b(true)
		inv.Hosts[0].TPMVersion = "2.0"
	}
	runCases(t, "compliance-001", []invCase{
		{"none in scope", func(*inventory.Inventory) {}, report.Ready, ""},
		{"ready", comp, report.Ready, ""},
		{"secure boot off", func(inv *inventory.Inventory) { comp(inv); inv.Hosts[0].SecureBoot = b(false) }, report.Blocked, "Secure Boot off"},
		{"secure boot unknown", func(inv *inventory.Inventory) { comp(inv); inv.Hosts[0].SecureBoot = nil }, report.Review, "not reported"},
		{"no tpm", func(inv *inventory.Inventory) { comp(inv); inv.Hosts[0].TPMVersion = "none" }, report.Blocked, "no TPM"},
		{"tpm 1.2", func(inv *inventory.Inventory) { comp(inv); inv.Hosts[0].TPMVersion = "1.2" }, report.Review, "TPM 1.2"},
		{"unplaced", func(inv *inventory.Inventory) { comp(inv); inv.VNFs[0].Host = "" }, report.Review, "no host placement"},
	})
}

func TestGuestAgent(t *testing.T) {
	runCases(t, "guest-agent-001", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"not running", func(inv *inventory.Inventory) { inv.VNFs[0].GuestAgentRunning = b(false) }, report.Review, "not running"},
		{"running unknown", func(inv *inventory.Inventory) { inv.VNFs[0].GuestAgentRunning = nil }, report.Review, "running state"},
		{"vmware tools", func(inv *inventory.Inventory) { inv.VNFs[0].GuestAgent = "vmware-tools" }, report.Review, "replace with qemu-guest-agent"},
		{"none", func(inv *inventory.Inventory) { inv.VNFs[0].GuestAgent = "none" }, report.Review, "no guest agent"},
		{"not reported", func(inv *inventory.Inventory) { inv.VNFs[0].GuestAgent = "" }, report.Review, "not reported"},
	})
}

func TestCapacityRule(t *testing.T) {
	runCases(t, "capacity-001", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"dedicated exceeds pinnable", func(inv *inventory.Inventory) { inv.VNFs[0].VCPUs = i(40) }, report.Blocked, "40 dedicated vCPUs exceed 28 pinnable"},
		{"memory exceeds", func(inv *inventory.Inventory) { inv.Hosts[0].MemoryMB = i(4096) }, report.Blocked, "exceeds host memory"},
		{"memory headroom", func(inv *inventory.Inventory) { inv.Hosts[0].MemoryMB = i(8500) }, report.Review, "memory headroom 3%"},
		{"hugepages exceed", func(inv *inventory.Inventory) {
			inv.Hosts[0].Hugepages = &inventory.Hugepages{Count1G: i(4)}
		}, report.Blocked, "huge page demand 8192 MiB exceeds pool 4096 MiB"},
		{"unknown sizing", func(inv *inventory.Inventory) { inv.VNFs[0].VCPUs = nil }, report.Review, "without vcpus or memory_mb"},
		{"host size unknown", func(inv *inventory.Inventory) { inv.Hosts[0].LogicalCPUs = nil }, report.Review, "logical_cpus not reported"},
		{"no placement", func(inv *inventory.Inventory) { inv.VNFs[0].Host = "" }, report.Review, "inventory:"},
	})
}

func TestSiteAffinity(t *testing.T) {
	twoSites := func(inv *inventory.Inventory) {
		h2 := goodHost("h2")
		h2.Site = "dc2"
		inv.Hosts = append(inv.Hosts, h2)
		v2 := goodVNF("db")
		v2.Host, v2.Slices = "h2", nil
		inv.VNFs = append(inv.VNFs, v2)
	}
	runCases(t, "site-affinity-001", []invCase{
		{"ready", func(*inventory.Inventory) {}, report.Ready, ""},
		{"sensitive cross-site", func(inv *inventory.Inventory) { twoSites(inv); inv.VNFs[0].DependsOn = []string{"db"} }, report.Blocked, "latency-sensitive VNF at dc1 depends on db at dc2"},
		{"cross-site", func(inv *inventory.Inventory) { twoSites(inv); inv.VNFs[1].DependsOn = []string{"v1"} }, report.Review, "another site"},
		{"site unknown", func(inv *inventory.Inventory) {
			twoSites(inv)
			inv.Hosts[1].Site = ""
			inv.VNFs[0].DependsOn = []string{"db"}
		}, report.Review, "unknown"},
		{"urllc over two sites", func(inv *inventory.Inventory) { twoSites(inv); inv.VNFs[1].Slices = []string{"urllc"} }, report.Review, "several sites"},
	})
}

func TestParallelEvaluateMatchesSerial(t *testing.T) {
	inv := benchInventory(150, 300)
	if len(inv.Hosts)+len(inv.VNFs) < parallelThreshold {
		t.Fatal("bench inventory below parallel threshold")
	}
	par := Evaluate(inv)
	ctx := newContext(inv)
	var ser []report.Finding
	for _, g := range groups {
		ser = append(ser, g(ctx)...)
	}
	if len(par) != len(ser) {
		t.Fatalf("parallel %d findings, serial %d", len(par), len(ser))
	}
	for k := range par {
		if par[k].ID != ser[k].ID || par[k].Severity != ser[k].Severity || par[k].Description != ser[k].Description {
			t.Fatalf("finding %d differs: %s vs %s", k, par[k].ID, ser[k].ID)
		}
	}
}
