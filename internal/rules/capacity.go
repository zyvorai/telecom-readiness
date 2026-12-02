package rules

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	vfSpec = spec{
		id: "hw-sriov-002", category: "Hardware / Networking",
		titleOK:    "SR-IOV VF pools have headroom",
		titleIssue: "SR-IOV VF pools exhausted or near exhaustion",
		okFix:      "No action required.",
		fix:        "Create more VFs (up to sriov_max_vfs), add NICs, or spread VF consumers across hosts so each pool keeps at least 10% headroom for scale-out and failover. Report sriov_vfs_in_use or VNF interfaces with host_nic.",
	}
	iommuSpec = spec{
		id: "hw-iommu-001", category: "Hardware / Networking",
		titleOK:    "IOMMU enabled where SR-IOV / VFIO is used",
		titleIssue: "IOMMU not confirmed for SR-IOV / VFIO hosts",
		okFix:      "No action required. iommu=pt is recommended on DPDK hosts for performance.",
		fix:        "Enable VT-d/AMD-Vi in BIOS and boot with intel_iommu=on iommu=pt (AMD enables it by default). Report iommu_enabled or kernel_cmdline.",
	}
	dpdkVerSpec = spec{
		id: "dpdk-002", category: "High-performance Networking",
		titleOK:    "DPDK versions on supported LTS releases",
		titleIssue: "DPDK version compatibility needs attention",
		okFix:      "No action required.",
		fix:        "Move host (OVS-DPDK) and guest DPDK to an LTS release (YY.11) of 21.11 or newer and keep host and guest within the same LTS line where vhost-user is used. Report dpdk_version on hosts and DPDK VNFs.",
	}
	mtuSpec = spec{
		id: "net-mtu-001", category: "High-performance Networking",
		titleOK:    "Data-plane MTU supports encapsulation overhead",
		titleIssue: "Data-plane MTU problems",
		okFix:      "No action required.",
		fix:        "Set data-plane NIC MTU to at least 1600 (9000 recommended) so GTP-U/VXLAN/Geneve encapsulation does not fragment, and never give a VNF interface a larger MTU than its host NIC. Report mtu for data-plane NICs.",
	}
)

// DPDK thresholds: releases older than 19.11 predate ABI stability and are
// Blocked; anything older than 21.11, or a non-LTS (non-.11) release, is Review.
const (
	dpdkBlockedBelow = 1911
	dpdkMinLTS       = 2111
	mtuMin           = 1600
	vfHeadroomPct    = 10
)

func networkCapacityRules(c *context) []report.Finding {
	if len(c.inv.Hosts) == 0 {
		return []report.Finding{vfSpec.notReported("hosts and NICs"), iommuSpec.notReported("hosts"),
			dpdkVerSpec.notReported("hosts"), mtuSpec.notReported("hosts and NICs")}
	}
	return []report.Finding{vfExhaustion(c), iommu(c), dpdkVersions(c), mtu(c)}
}

func vfExhaustion(c *context) report.Finding {
	chk := newCheck()
	demand := map[string]int{}         // host/nic -> VF interfaces
	reportsIfaces := map[string]bool{} // hosts with at least one VNF reporting interfaces
	for _, v := range c.inv.VNFs {
		if v.Host == "" || v.Interfaces == nil {
			continue
		}
		reportsIfaces[v.Host] = true
		for _, it := range v.Interfaces {
			if classifyIface(it.Type) == ifaceVF && it.HostNIC != "" {
				demand[v.Host+"/"+it.HostNIC]++
			}
		}
	}
	pools := 0
	for _, h := range c.inv.Hosts {
		for _, n := range h.NICs {
			if n.SRIOVVFsCreated == nil || *n.SRIOVVFsCreated == 0 {
				continue
			}
			pools++
			who := h.Name + "/" + n.Name
			created := *n.SRIOVVFsCreated
			var used int
			switch {
			case n.SRIOVVFsInUse != nil:
				used = *n.SRIOVVFsInUse
				if d := demand[who]; d > used {
					used = d
				}
			case reportsIfaces[h.Name]:
				used = demand[who]
			default:
				chk.flag(report.Review, who, "VF usage not reported")
				continue
			}
			atMax := n.SRIOVMaxVFs != nil && created >= *n.SRIOVMaxVFs
			switch {
			case used > created:
				msg := fmt.Sprintf("%d VFs needed but only %d created", used, created)
				if n.SRIOVMaxVFs != nil && used > *n.SRIOVMaxVFs {
					msg += fmt.Sprintf(" (exceeds hardware max %d)", *n.SRIOVMaxVFs)
				}
				chk.flag(report.Blocked, who, msg)
			case (created-used)*100 < created*vfHeadroomPct:
				msg := fmt.Sprintf("%d of %d VFs in use (<%d%% headroom)", used, created, vfHeadroomPct)
				if atMax {
					msg += ", already at sriov_max_vfs"
				}
				chk.flag(report.Review, who, msg)
			}
		}
	}
	if pools == 0 {
		chk.flag(report.Review, "inventory", "no NIC reports created VFs; no VF pools to assess")
		f := vfSpec.build(chk, "", "")
		f.Affected = nil
		return f
	}
	return vfSpec.build(chk, fmt.Sprintf("All %d VF pool(s) keep at least %d%% headroom.", pools, vfHeadroomPct), "")
}

func iommu(c *context) report.Finding {
	chk := newCheck()
	needing, unknown := 0, 0
	for _, h := range c.inv.Hosts {
		capable, inUse := false, false
		if len(h.NICs) == 0 {
			unknown++
		}
		for _, n := range h.NICs {
			if n.SRIOVCapable == nil {
				unknown++
			}
			if isTrue(n.SRIOVCapable) {
				capable = true
			}
			if derefInt(n.SRIOVVFsCreated) > 0 || strings.HasPrefix(strings.ToLower(n.DPDKBoundDriver), "vfio") {
				inUse = true
			}
		}
		if !capable && !inUse {
			continue
		}
		needing++
		switch {
		case h.IOMMUEnabled == nil:
			chk.flag(report.Review, h.Name, "IOMMU state not reported (set iommu_enabled or kernel_cmdline)")
		case !*h.IOMMUEnabled && inUse:
			chk.flag(report.Blocked, h.Name, "IOMMU disabled while VFs / vfio-pci are in use")
		case !*h.IOMMUEnabled:
			chk.flag(report.Review, h.Name, "IOMMU disabled; SR-IOV VFs cannot be assigned to guests")
		}
	}
	if needing == 0 && unknown > 0 {
		chk.flag(report.Review, estateWide, "NIC SR-IOV capability not reported; IOMMU requirement unknown")
	}
	return iommuSpec.build(chk, fmt.Sprintf("IOMMU enabled on all %d host(s) with SR-IOV or VFIO devices.", needing), "")
}

// parseDPDK returns YYMM (e.g. 2211) for "22.11.4", "v23.11", "dpdk-21.11".
func parseDPDK(v string) (int, bool) {
	m := kernelRe.FindStringSubmatch(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(v)), "dpdk-"))
	if m == nil {
		return 0, false
	}
	yy, _ := strconv.Atoi(m[1])
	mm, _ := strconv.Atoi(m[2])
	if mm < 1 || mm > 12 {
		return 0, false
	}
	return yy*100 + mm, true
}

func dpdkVersionIssue(v string) (report.Severity, string) {
	n, ok := parseDPDK(v)
	switch {
	case !ok:
		return report.Review, fmt.Sprintf("DPDK version %q not recognised", v)
	case n < dpdkBlockedBelow:
		return report.Blocked, fmt.Sprintf("DPDK %s predates ABI stability (19.11) and is unsupported", v)
	case n < dpdkMinLTS:
		return report.Review, fmt.Sprintf("DPDK %s is older than 21.11 LTS", v)
	case n%100 != 11:
		return report.Review, fmt.Sprintf("DPDK %s is not an LTS (YY.11) release", v)
	}
	return report.Ready, ""
}

func dpdkVersions(c *context) report.Finding {
	chk := newCheck()
	checked := 0
	vhostHosts := map[string]bool{}
	for _, v := range c.inv.VNFs {
		for _, it := range v.Interfaces {
			if classifyIface(it.Type) == ifaceVhostUser && v.Host != "" {
				vhostHosts[v.Host] = true
			}
		}
	}
	hostVer := map[string]int{}
	for _, h := range c.inv.Hosts {
		uses := vhostHosts[h.Name] || h.DPDKVersion != ""
		for _, n := range h.NICs {
			if dpdkBindDrivers[strings.ToLower(n.DPDKBoundDriver)] {
				uses = true
			}
		}
		if !uses {
			continue
		}
		checked++
		if h.DPDKVersion == "" {
			chk.flag(report.Review, h.Name, "host uses DPDK but dpdk_version not reported")
			continue
		}
		sev, msg := dpdkVersionIssue(h.DPDKVersion)
		chk.flag(sev, h.Name, msg)
		if n, ok := parseDPDK(h.DPDKVersion); ok {
			hostVer[h.Name] = n
		}
	}
	for _, v := range c.inv.VNFs {
		if v.DPDKVersion == "" {
			continue
		}
		checked++
		sev, msg := dpdkVersionIssue(v.DPDKVersion)
		chk.flag(sev, v.Name, msg)
		if !vhostHosts[v.Host] {
			continue
		}
		if g, ok := parseDPDK(v.DPDKVersion); ok {
			if hv, ok := hostVer[v.Host]; ok && ltsLine(g) != ltsLine(hv) {
				chk.flag(report.Review, v.Name, fmt.Sprintf("guest DPDK %s and host %s DPDK are on different LTS lines over vhost-user; validate virtio feature negotiation", v.DPDKVersion, v.Host))
			}
		}
	}
	if checked == 0 {
		chk.flag(report.Review, "inventory", "no DPDK data plane or dpdk_version reported")
		f := dpdkVerSpec.build(chk, "", "")
		f.Affected = nil
		return f
	}
	return dpdkVerSpec.build(chk, fmt.Sprintf("All %d DPDK deployment(s) run an LTS release of 21.11 or newer.", checked), "")
}

// ltsLine maps a YYMM release to the LTS line it belongs to (22.03 -> 22.11).
func ltsLine(yymm int) int {
	if yymm%100 > 11 {
		return (yymm/100+1)*100 + 11
	}
	return (yymm/100)*100 + 11
}

func dataPlaneNICs(c *context, h inventory.Host) map[string]bool {
	dp := map[string]bool{}
	for _, n := range h.NICs {
		if derefInt(n.SRIOVVFsCreated) > 0 || dpdkBindDrivers[strings.ToLower(n.DPDKBoundDriver)] {
			dp[n.Name] = true
		}
	}
	for _, v := range c.inv.VNFs {
		if v.Host != h.Name {
			continue
		}
		for _, it := range v.Interfaces {
			if it.HostNIC != "" {
				dp[it.HostNIC] = true
			}
		}
	}
	return dp
}

func mtu(c *context) report.Finding {
	chk := newCheck()
	count := 0
	for _, h := range c.inv.Hosts {
		dp := dataPlaneNICs(c, h)
		for _, n := range h.NICs {
			if !dp[n.Name] {
				continue
			}
			count++
			who := h.Name + "/" + n.Name
			switch {
			case n.MTU == nil:
				chk.flag(report.Review, who, "MTU not reported")
			case *n.MTU < mtuMin:
				chk.flag(report.Review, who, fmt.Sprintf("MTU %d is below %d; GTP-U/VXLAN encapsulation will fragment", *n.MTU, mtuMin))
			}
		}
		for _, v := range c.inv.VNFs {
			if v.Host != h.Name {
				continue
			}
			for _, it := range v.Interfaces {
				n := h.NIC(it.HostNIC)
				if n == nil || n.MTU == nil || it.MTU == nil {
					continue
				}
				if *it.MTU > *n.MTU {
					chk.flag(report.Blocked, v.Name, fmt.Sprintf("interface %s MTU %d exceeds host NIC %s MTU %d; large frames will be dropped", it.Name, *it.MTU, n.Name, *n.MTU))
				}
			}
		}
	}
	if count == 0 {
		chk.flag(report.Review, "inventory", "no data-plane NICs identified (no VFs, DPDK bindings or VNF host_nic references)")
		f := mtuSpec.build(chk, "", "")
		f.Affected = nil
		return f
	}
	return mtuSpec.build(chk, fmt.Sprintf("All %d data-plane NIC(s) have MTU of at least %d.", count, mtuMin), "")
}
