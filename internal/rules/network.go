package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	sriovSpec = spec{
		id: "hw-sriov-001", category: "Hardware / Networking",
		titleOK:    "SR-IOV configured on all hosts",
		titleIssue: "SR-IOV capable NICs present but not fully configured",
		okFix:      "No action required. Map VFs to FluxVM/Kairon profiles; Netra can observe post-migration.",
		fix:        "Enable SR-IOV in BIOS/firmware, create VFs (sriov_numvfs), and map them to FluxVM/Kairon profiles. Report sriov_capable and sriov_vfs_created for every NIC.",
	}
	dpdkSpec = spec{
		id: "dpdk-001", category: "High-performance Networking",
		titleOK:    "DPDK-capable NICs ready on all hosts",
		titleIssue: "DPDK not ready on some hosts",
		okFix:      "No action required. FluxVM supports DPDK-accelerated paths.",
		fix:        "Use DPDK-supported NICs and bind data-plane ports to vfio-pci (or run a bifurcated mlx5 driver). Report dpdk_supported and dpdk_bound_driver for every NIC.",
	}
	hugepagesSpec = spec{
		id: "hugepages-001", category: "High-performance Networking",
		titleOK:    "Huge pages allocated on all hosts",
		titleIssue: "Huge pages missing or not reported",
		okFix:      "No action required.",
		fix:        "Allocate 1G (preferred) or 2M huge pages at boot (default_hugepagesz=1G hugepagesz=1G hugepages=N) and report hugepages.count_1g / count_2m.",
	}
)

// Drivers that DPDK binds NICs to.
var dpdkBindDrivers = map[string]bool{"vfio-pci": true, "vfio": true, "uio_pci_generic": true, "igb_uio": true, "uio": true}

// Mellanox/NVIDIA mlx PMDs run on top of the kernel driver (bifurcated), no rebind needed.
var bifurcatedDrivers = map[string]bool{"mlx5_core": true, "mlx4_core": true}

func networkRules(c *context) []report.Finding {
	if len(c.inv.Hosts) == 0 {
		return []report.Finding{
			sriovSpec.notReported("hosts and NICs"),
			dpdkSpec.notReported("hosts and NICs"),
			hugepagesSpec.notReported("hosts"),
		}
	}
	sriov, dpdk, huge := newCheck(), newCheck(), newCheck()
	var sriovHosts, dpdkHosts, hugeHosts int
	for _, h := range c.inv.Hosts {
		s, msg := hostSRIOV(h, c.gapSeverity(h.Name))
		sriov.flag(s, h.Name, msg)
		if s == report.Ready {
			sriovHosts++
		}
		s, msg = hostDPDK(h, c.gapSeverity(h.Name))
		dpdk.flag(s, h.Name, msg)
		if s == report.Ready {
			dpdkHosts++
		}
		s, msg = hostHugepages(h, c.gapSeverity(h.Name))
		huge.flag(s, h.Name, msg)
		if s == report.Ready {
			hugeHosts++
		}
	}
	n := len(c.inv.Hosts)
	return []report.Finding{
		sriovSpec.build(sriov, fmt.Sprintf("All %d host(s) have an SR-IOV capable NIC with VFs created.", n), ""),
		dpdkSpec.build(dpdk, fmt.Sprintf("All %d host(s) have a DPDK-supported NIC bound to a DPDK-compatible driver.", n), ""),
		hugepagesSpec.build(huge, fmt.Sprintf("All %d host(s) have huge pages allocated.", n), ""),
	}
}

func hostSRIOV(h inventory.Host, gap report.Severity) (report.Severity, string) {
	if len(h.NICs) == 0 {
		return report.Review, "no NICs reported"
	}
	var noVF, vfUnknown, unknown, incapable []string
	for _, n := range h.NICs {
		switch {
		case n.SRIOVCapable == nil:
			unknown = append(unknown, n.Name)
		case !*n.SRIOVCapable:
			incapable = append(incapable, n.Name)
		case n.SRIOVVFsCreated == nil:
			vfUnknown = append(vfUnknown, n.Name)
		case *n.SRIOVVFsCreated == 0:
			noVF = append(noVF, n.Name)
		default:
			return report.Ready, ""
		}
	}
	switch {
	case len(noVF) > 0:
		return report.Review, "SR-IOV capable but no VFs created on " + strings.Join(noVF, ", ")
	case len(vfUnknown) > 0:
		return report.Review, "VF count not reported for " + strings.Join(vfUnknown, ", ")
	case len(unknown) > 0:
		return report.Review, "SR-IOV capability not reported for " + strings.Join(unknown, ", ")
	}
	return gap, "no SR-IOV capable NIC (" + strings.Join(incapable, ", ") + ")"
}

func hostDPDK(h inventory.Host, gap report.Severity) (report.Severity, string) {
	if len(h.NICs) == 0 {
		return report.Review, "no NICs reported"
	}
	var unbound, unknown, unsupported []string
	for _, n := range h.NICs {
		switch {
		case n.DPDKSupported == nil:
			unknown = append(unknown, n.Name)
		case !*n.DPDKSupported:
			unsupported = append(unsupported, n.Name)
		case dpdkBindDrivers[strings.ToLower(n.DPDKBoundDriver)] || bifurcatedDrivers[strings.ToLower(n.Driver)]:
			return report.Ready, ""
		default:
			unbound = append(unbound, n.Name)
		}
	}
	switch {
	case len(unbound) > 0:
		return report.Review, "DPDK supported but not bound to vfio-pci/uio on " + strings.Join(unbound, ", ")
	case len(unknown) > 0:
		return report.Review, "DPDK support not reported for " + strings.Join(unknown, ", ")
	}
	return gap, "no DPDK-supported NIC (" + strings.Join(unsupported, ", ") + ")"
}

func hostHugepages(h inventory.Host, gap report.Severity) (report.Severity, string) {
	hp := h.Hugepages
	if hp == nil || (hp.Count1G == nil && hp.Count2M == nil) {
		return report.Review, "huge pages not reported"
	}
	if derefInt(hp.Count1G) > 0 || derefInt(hp.Count2M) > 0 {
		return report.Ready, ""
	}
	return gap, "no huge pages allocated"
}
