package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/plan"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	vfSecSpec = spec{
		id: "hw-sriov-003", category: "Hardware / Networking",
		titleOK:    "SR-IOV VF trust and spoof checking set appropriately",
		titleIssue: "SR-IOV VF trust / spoof-check settings need attention",
		okFix:      "No action required.",
		fix:        "Keep spoofchk on for VFs by default; enable trust (ip link set <pf> vf <n> trust on) only for VFs whose guest needs it (bonding, VRRP, multicast/promiscuous, MAC changes) and mark those interfaces requires_trust. Report vf_trust and vf_spoofchk per PF.",
	}
	pmdSpec = spec{
		id: "dpdk-003", category: "High-performance Networking",
		titleOK:    "DPDK poll-mode drivers available for data-plane NICs",
		titleIssue: "DPDK poll-mode driver availability not confirmed",
		okFix:      "No action required.",
		fix:        "Use NICs with an upstream DPDK PMD (e.g. ice/i40e -> net_ice/net_i40e, mlx5 -> net_mlx5) and build host DPDK with those PMDs enabled. Report the kernel driver and dpdk_pmds.",
	}
	hpFragSpec = spec{
		id: "hugepages-002", category: "High-performance Networking",
		titleOK:    "Huge pages sized and distributed across NUMA nodes",
		titleIssue: "Huge page sizing / NUMA distribution issues",
		okFix:      "No action required.",
		fix:        "Reserve 1G pages at boot (not at runtime, where memory is already fragmented), spread them per NUMA node to match VNF placement (hugepagesz=1G hugepages=N, or /sys/devices/system/node/nodeX/hugepages), and report hugepages.per_numa.",
	}
)

// pmdByDriver maps Linux kernel NIC drivers to the upstream DPDK PMD.
var pmdByDriver = map[string]string{
	"i40e": "net_i40e", "ice": "net_ice", "ixgbe": "net_ixgbe", "igb": "net_e1000_igb", "e1000e": "net_e1000_em",
	"igc": "net_igc", "iavf": "net_iavf", "ixgbevf": "net_ixgbe_vf", "idpf": "net_idpf",
	"mlx5_core": "net_mlx5", "mlx4_core": "net_mlx4", "bnxt_en": "net_bnxt", "qede": "net_qede",
	"ena": "net_ena", "enic": "net_enic", "nfp": "net_nfp", "virtio_net": "net_virtio", "vmxnet3": "net_vmxnet3",
	"hns3": "net_hns3", "txgbe": "net_txgbe", "ngbe": "net_ngbe", "cxgb4": "net_cxgbe", "atlantic": "net_atlantic",
	"ionic": "net_ionic", "sfc": "net_sfc",
}

// PMDFor returns the DPDK PMD for a kernel driver ("" if none is known).
func PMDFor(driver string) string { return pmdByDriver[strings.ToLower(strings.TrimSpace(driver))] }

func hwAdvancedRules(c *context) []report.Finding {
	if len(c.inv.Hosts) == 0 {
		return []report.Finding{vfSecSpec.notReported("hosts and NICs"), pmdSpec.notReported("hosts and NICs"), hpFragSpec.notReported("hosts")}
	}
	return []report.Finding{vfSecurity(c), pmdAvailability(c), hugepageDistribution(c)}
}

func vfSecurity(c *context) report.Finding {
	chk := newCheck()
	needsTrust := map[string]bool{} // host/nic
	for _, v := range c.inv.VNFs {
		for _, it := range v.Interfaces {
			if isTrue(it.RequiresTrust) && it.HostNIC != "" && v.Host != "" {
				needsTrust[v.Host+"/"+it.HostNIC] = true
			}
		}
	}
	pools := 0
	for _, h := range c.inv.Hosts {
		for _, n := range h.NICs {
			if derefInt(n.SRIOVVFsCreated) == 0 {
				continue
			}
			pools++
			who := h.Name + "/" + n.Name
			need := needsTrust[who]
			switch {
			case need && n.VFTrust == nil:
				chk.flag(report.Review, who, "a guest requires VF trust but trust mode is not reported")
			case need && !*n.VFTrust:
				chk.flag(report.Blocked, who, "a guest requires VF trust (bonding/VRRP/multicast) but trust is off")
			case !need && isTrue(n.VFTrust):
				chk.flag(report.Review, who, "VF trust is on but no interface declares requires_trust")
			}
			switch {
			case n.VFSpoofchk == nil:
				chk.flag(report.Review, who, "VF spoof checking not reported")
			case !*n.VFSpoofchk && !need:
				chk.flag(report.Review, who, "VF spoof checking is off; guests can forge source MACs")
			}
		}
	}
	if pools == 0 {
		chk.flag(report.Review, estateWide, "no NIC reports created VFs; VF security not assessable")
	}
	return vfSecSpec.build(chk, fmt.Sprintf("%s: spoof checking on, trust only where a guest requires it.", plural(pools, "VF pool", "VF pools")), "")
}

func pmdAvailability(c *context) report.Finding {
	chk := newCheck()
	count := 0
	for _, h := range c.inv.Hosts {
		var pmds map[string]bool
		if h.DPDKPMDs != nil {
			pmds = map[string]bool{}
			for _, p := range h.DPDKPMDs {
				pmds[strings.ToLower(strings.TrimSpace(p))] = true
			}
		}
		for _, n := range h.NICs {
			if !isTrue(n.DPDKSupported) && !dpdkBindDrivers[strings.ToLower(n.DPDKBoundDriver)] {
				continue
			}
			count++
			who := h.Name + "/" + n.Name
			drv := strings.ToLower(strings.TrimSpace(n.Driver))
			switch {
			case drv == "":
				chk.flag(report.Review, who, "kernel driver not reported; PMD unknown")
				continue
			case dpdkBindDrivers[drv]:
				chk.flag(report.Review, who, fmt.Sprintf("driver reported as %s; report the original kernel driver to identify the PMD", drv))
				continue
			}
			pmd := PMDFor(drv)
			switch {
			case pmd == "":
				chk.flag(report.Review, who, fmt.Sprintf("no known upstream DPDK PMD for driver %s", n.Driver))
			case pmds != nil && !pmds[pmd]:
				chk.flag(report.Blocked, who, fmt.Sprintf("host DPDK build lacks %s (needed for %s)", pmd, n.Driver))
			}
		}
	}
	if count == 0 {
		chk.flag(report.Review, estateWide, "no DPDK-capable or DPDK-bound NICs reported")
	}
	return pmdSpec.build(chk, fmt.Sprintf("All %d DPDK NIC(s) have an upstream PMD available in the host build.", count), "")
}

func hugepageDistribution(c *context) report.Finding {
	chk := newCheck()
	assessed := 0
	for _, h := range c.inv.Hosts {
		pool := plan.HugepagePoolMB(h)
		if pool == nil || *pool == 0 {
			continue
		}
		assessed++
		hp := h.Hugepages
		dpdkHost := hostUsesDPDK(h)
		for _, v := range c.vnfsByHost[h.Name] {
			for _, it := range v.Interfaces {
				if classifyIface(it.Type) == ifaceVhostUser {
					dpdkHost = true
				}
			}
		}
		if derefInt(hp.Count1G) == 0 && derefInt(hp.Count2M) > 0 && dpdkHost {
			chk.flag(report.Review, h.Name, "only 2M huge pages on a DPDK host (TLB pressure; 1G pages recommended)")
		}
		if h.NUMANodes == nil || *h.NUMANodes <= 1 {
			continue
		}
		if len(hp.PerNUMA) == 0 {
			chk.flag(report.Review, h.Name, "per-NUMA huge page distribution not reported")
			continue
		}
		nodeMB := map[int]int{}
		freeMB := map[int]*int{}
		for _, pn := range hp.PerNUMA {
			nodeMB[pn.Node] = derefInt(pn.Count1G)*1024 + derefInt(pn.Count2M)*2
			if pn.Free1G != nil || pn.Free2M != nil {
				f := derefInt(pn.Free1G)*1024 + derefInt(pn.Free2M)*2
				freeMB[pn.Node] = &f
			}
		}
		minMB, maxMB := -1, 0
		for node := 0; node < *h.NUMANodes; node++ {
			mb, ok := nodeMB[node]
			if !ok {
				chk.flag(report.Review, h.Name, fmt.Sprintf("NUMA node %d missing from hugepages.per_numa", node))
				continue
			}
			if minMB < 0 || mb < minMB {
				minMB = mb
			}
			if mb > maxMB {
				maxMB = mb
			}
		}
		if minMB == 0 && maxMB > 0 {
			chk.flag(report.Review, h.Name, "huge pages are reserved on some NUMA nodes only")
		} else if minMB > 0 && maxMB > 2*minMB {
			chk.flag(report.Review, h.Name, fmt.Sprintf("uneven huge page distribution across NUMA nodes (%d vs %d MiB)", minMB, maxMB))
		}
		demand := map[int]int{}
		for _, v := range c.vnfsByHost[h.Name] {
			if v.NUMANode != nil && v.MemoryMB != nil && plan.UsesHugepages(v.MemPageSize) {
				demand[*v.NUMANode] += *v.MemoryMB
			}
		}
		for node := 0; node < *h.NUMANodes; node++ {
			if d := demand[node]; d > nodeMB[node] {
				chk.flag(report.Blocked, h.Name, fmt.Sprintf("VNF huge page demand %d MiB exceeds NUMA node %d pool %d MiB", d, node, nodeMB[node]))
			}
			if f := freeMB[node]; f != nil && *f == 0 && nodeMB[node] > 0 {
				chk.flag(report.Review, h.Name, fmt.Sprintf("NUMA node %d has no free huge pages left", node))
			}
		}
	}
	if assessed == 0 {
		chk.flag(report.Review, estateWide, "no host reports a huge page pool")
	}
	return hpFragSpec.build(chk, fmt.Sprintf("%s with huge pages: pools fit VNF demand and are spread across NUMA nodes.", plural(assessed, "host", "hosts")), "")
}

// hostUsesDPDK reports whether any NIC on h is bound to a DPDK driver.
func hostUsesDPDK(h inventory.Host) bool {
	for _, n := range h.NICs {
		if dpdkBindDrivers[strings.ToLower(n.DPDKBoundDriver)] {
			return true
		}
	}
	return false
}
