package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	numaPlaceSpec = spec{
		id: "numa-001", category: "NUMA / Placement",
		titleOK:    "VNF vCPUs and NICs share a NUMA node",
		titleIssue: "VNF vCPU / NIC NUMA alignment not confirmed",
		okFix:      "No action required. Keep hw:numa_nodes=1 and hw:pci_numa_affinity_policy=required in FluxVM/Kairon profiles.",
		fix:        "Place each VNF's vCPUs and memory on the NUMA node of its SR-IOV VF / passthrough NIC / vhost-user PMD (e.g. hw:numa_nodes=1, hw:pci_numa_affinity_policy=required). Report host, numa_node and interfaces[].host_nic for every VNF.",
	}
	pinSpec = spec{
		id: "cpu-pin-001", category: "Compute / CPU",
		titleOK:    "CPU pinning appropriate for every VNF",
		titleIssue: "CPU pinning quality issues",
		okFix:      "No action required.",
		fix:        "Give latency-sensitive VNFs dedicated pCPUs (hw:cpu_policy=dedicated) drawn from isolcpus, with hw:cpu_thread_policy=isolate (or require) on SMT hosts, and never pin two VNFs to the same core.",
	}
)

func placementRules(c *context) []report.Finding {
	if len(c.inv.VNFs) == 0 {
		return []report.Finding{numaPlaceSpec.notReported("VNFs"), pinSpec.notReported("VNFs")}
	}
	return []report.Finding{numaPlacement(c), cpuPinning(c)}
}

func numaPlacement(c *context) report.Finding {
	chk := newCheck()
	for _, v := range c.inv.VNFs {
		if v.Host == "" {
			chk.flag(report.Review, v.Name, "placement (host) not reported")
			continue
		}
		h := c.hosts[v.Host]
		switch {
		case h == nil:
			chk.flag(report.Review, v.Name, fmt.Sprintf("host %q not in inventory", v.Host))
			continue
		case h.NUMANodes == nil:
			chk.flag(report.Review, v.Name, fmt.Sprintf("NUMA node count of host %s not reported", h.Name))
			continue
		case *h.NUMANodes <= 1:
			continue // single NUMA node: nothing to misalign
		case v.NUMANode == nil:
			chk.flag(report.Review, v.Name, "vCPU NUMA node not reported")
			continue
		case v.Interfaces == nil:
			chk.flag(report.Review, v.Name, "interfaces not reported")
			continue
		}
		for _, it := range v.Interfaces {
			if !classifyIface(it.Type).localityMatters() {
				continue
			}
			node := it.NUMANode
			if node == nil && it.HostNIC != "" {
				if n := h.NIC(it.HostNIC); n != nil {
					node = n.NUMANode
				}
			}
			switch {
			case node == nil:
				chk.flag(report.Review, v.Name, fmt.Sprintf("NUMA node of interface %s not reported", it.Name))
			case *node != *v.NUMANode:
				chk.flag(c.sensitiveSeverity(v), v.Name, fmt.Sprintf("interface %s is on NUMA node %d but vCPUs are on node %d (cross-NUMA traffic)", it.Name, *node, *v.NUMANode))
			}
		}
	}
	return numaPlaceSpec.build(chk, fmt.Sprintf("All %d VNF(s) have vCPUs on the same NUMA node as their VF, passthrough or vhost-user interfaces (or run on single-node hosts).", len(c.inv.VNFs)), "")
}

func cpuPinning(c *context) report.Finding {
	chk := newCheck()
	type owner struct {
		vnf       string
		sensitive bool
	}
	claimed := map[string]map[int]owner{} // host -> cpu -> owner
	for _, v := range c.inv.VNFs {
		sens := c.sensitive(v)
		h := c.hosts[v.Host]
		switch strings.ToLower(strings.TrimSpace(v.CPUPolicy)) {
		case "":
			chk.flag(report.Review, v.Name, "cpu_policy not reported")
			continue
		case "shared", "dynamic", "floating", "mixed":
			if sens {
				chk.flag(report.Blocked, v.Name, fmt.Sprintf("latency-sensitive VNF uses %s (floating) vCPUs", v.CPUPolicy))
			}
			continue
		case "dedicated", "static", "pinned", "realtime":
		default:
			chk.flag(report.Review, v.Name, fmt.Sprintf("unrecognised cpu_policy %q", v.CPUPolicy))
			continue
		}

		if sens {
			switch tp := strings.ToLower(strings.TrimSpace(v.CPUThreadPolicy)); {
			case tp == "isolate" || tp == "require":
			case h != nil && h.SMTEnabled != nil && !*h.SMTEnabled:
			case tp == "":
				chk.flag(report.Review, v.Name, "cpu_thread_policy not reported; SMT siblings may be shared with other workloads")
			case h != nil && h.SMTEnabled != nil && *h.SMTEnabled:
				chk.flag(report.Review, v.Name, fmt.Sprintf("cpu_thread_policy %q on an SMT host; siblings may be shared", v.CPUThreadPolicy))
			default:
				chk.flag(report.Review, v.Name, fmt.Sprintf("cpu_thread_policy %q and host SMT state not reported", v.CPUThreadPolicy))
			}
		}

		if v.PinnedCPUs == "" || h == nil {
			continue
		}
		pinned, err := inventory.ParseCPUList(v.PinnedCPUs)
		if err != nil {
			continue // rejected by validation
		}
		if h.Isolcpus != nil && !inventory.IsUnset(*h.Isolcpus) {
			iso, err := inventory.ParseCPUList(*h.Isolcpus)
			if err == nil {
				set := map[int]bool{}
				for _, x := range iso {
					set[x] = true
				}
				var outside []string
				for _, x := range pinned {
					if !set[x] {
						outside = append(outside, fmt.Sprint(x))
					}
				}
				if len(outside) > 0 {
					sev := report.Review
					if sens {
						sev = report.Blocked
					}
					chk.flag(sev, v.Name, fmt.Sprintf("pinned CPUs %s on %s are not in isolcpus (shared with host housekeeping)", strings.Join(outside, ","), h.Name))
				}
			}
		}
		if claimed[h.Name] == nil {
			claimed[h.Name] = map[int]owner{}
		}
		reported := map[string]bool{}
		for _, x := range pinned {
			if o, ok := claimed[h.Name][x]; ok && o.vnf != v.Name {
				if !reported[o.vnf] {
					reported[o.vnf] = true
					sev := report.Review
					if sens || o.sensitive {
						sev = report.Blocked
					}
					chk.flag(sev, v.Name, fmt.Sprintf("dedicated CPUs overlap with %s on %s (from CPU %d)", o.vnf, h.Name, x))
				}
				continue
			}
			claimed[h.Name][x] = owner{v.Name, sens}
		}
	}
	return pinSpec.build(chk, fmt.Sprintf("All %d VNF(s) report a CPU policy; latency-sensitive VNFs use dedicated, isolated, non-overlapping cores.", len(c.inv.VNFs)), "")
}
