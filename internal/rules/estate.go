package rules

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/plan"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	capacitySpec = spec{
		id: "capacity-001", category: "Capacity",
		titleOK:    "Target hosts have CPU, memory and huge page headroom",
		titleIssue: "Target host capacity exceeded or unknown",
		okFix:      "No action required.",
		fix:        "Rebalance VNFs so dedicated vCPUs fit the isolated CPU set, VNF memory fits host memory and huge page demand fits the reserved pool, keeping ≥10% headroom for host services and failover. Report logical_cpus and memory_mb for hosts and vcpus/memory_mb for VNFs.",
	}
	affinitySpec = spec{
		id: "site-affinity-001", category: "Resilience / DR",
		titleOK:    "Dependent VNFs co-located per site",
		titleIssue: "Multi-site affinity concerns",
		okFix:      "No action required.",
		fix:        "Keep latency-sensitive VNFs in the same site as the functions they depend on (or provide a local instance), migrate cross-site dependency chains in the same wave, and report host sites.",
	}
)

// capacityHeadroomPct is the minimum headroom before a host is flagged.
const capacityHeadroomPct = 10

func estateRules(c *context) []report.Finding {
	return []report.Finding{capacityRule(c), siteAffinity(c)}
}

func capacityRule(c *context) report.Finding {
	if len(c.inv.Hosts) == 0 {
		return capacitySpec.notReported("hosts")
	}
	chk := newCheck()
	loaded := 0
	for _, row := range plan.Capacity(c.inv) {
		if len(c.vnfsByHost[row.Host]) == 0 {
			continue
		}
		loaded++
		h := row.Host
		if row.UnknownVNFs > 0 {
			chk.flag(report.Review, h, fmt.Sprintf("%s without vcpus or memory_mb", plural(row.UnknownVNFs, "VNF", "VNFs")))
		}
		switch {
		case row.LogicalCPUs == nil:
			chk.flag(report.Review, h, "logical_cpus not reported")
		case row.PinnableCPUs != nil && row.DedicatedVCPUs > *row.PinnableCPUs:
			chk.flag(report.Blocked, h, fmt.Sprintf("%d dedicated vCPUs exceed %d pinnable CPUs", row.DedicatedVCPUs, *row.PinnableCPUs))
		case row.CPUHeadroomPct != nil && *row.CPUHeadroomPct < capacityHeadroomPct && row.SharedVCPUs == 0:
			chk.flag(report.Review, h, fmt.Sprintf("CPU headroom %d%%", *row.CPUHeadroomPct))
		}
		switch {
		case row.MemoryMB == nil:
			chk.flag(report.Review, h, "memory_mb not reported")
		case row.VNFMemoryMB > *row.MemoryMB:
			chk.flag(report.Blocked, h, fmt.Sprintf("VNF memory %d MiB exceeds host memory %d MiB", row.VNFMemoryMB, *row.MemoryMB))
		case row.MemoryHeadroomPct != nil && *row.MemoryHeadroomPct < capacityHeadroomPct:
			chk.flag(report.Review, h, fmt.Sprintf("memory headroom %d%%", *row.MemoryHeadroomPct))
		}
		if row.HugepageDemandMB > 0 {
			switch {
			case row.HugepageMB == nil:
				chk.flag(report.Review, h, fmt.Sprintf("VNFs need %d MiB of huge pages; pool not reported", row.HugepageDemandMB))
			case row.HugepageDemandMB > *row.HugepageMB:
				chk.flag(report.Blocked, h, fmt.Sprintf("huge page demand %d MiB exceeds pool %d MiB", row.HugepageDemandMB, *row.HugepageMB))
			}
		}
	}
	if loaded == 0 {
		chk.flag(report.Review, estateWide, "no VNF placement reported; capacity not assessable")
	}
	return capacitySpec.build(chk, fmt.Sprintf("%s with VNFs keep ≥%d%% CPU and memory headroom and enough huge pages.", plural(loaded, "host", "hosts"), capacityHeadroomPct), "")
}

func siteAffinity(c *context) report.Finding {
	chk := newCheck()
	siteOf := func(vnf string) string {
		v := c.vnfByName[vnf]
		if v == nil {
			return ""
		}
		if h := c.hosts[v.Host]; h != nil {
			return h.Site
		}
		return ""
	}
	deps, sites := 0, map[string]bool{}
	for _, h := range c.inv.Hosts {
		if h.Site != "" {
			sites[h.Site] = true
		}
	}
	for _, v := range c.inv.VNFs {
		for _, d := range v.DependsOn {
			if c.vnfByName[d] == nil {
				continue // reported by vnf-deps-001
			}
			deps++
			a, b := siteOf(v.Name), siteOf(d)
			switch {
			case a == "" || b == "":
				chk.flag(report.Review, v.Name, fmt.Sprintf("site of %s or its dependency %s unknown", v.Name, d))
			case a != b && c.sensitive(v):
				chk.flag(report.Blocked, v.Name, fmt.Sprintf("latency-sensitive VNF at %s depends on %s at %s", a, d, b))
			case a != b:
				chk.flag(report.Review, v.Name, fmt.Sprintf("depends on %s at another site (%s -> %s); migrate together", d, a, b))
			}
		}
	}
	// URLLC slices served from more than one site.
	for _, sl := range c.inv.Slices {
		if !c.urllcSlices[sl.Name] {
			continue
		}
		ss := map[string]bool{}
		for _, vn := range c.sliceVNFs[sl.Name] {
			if s := siteOf(vn); s != "" {
				ss[s] = true
			}
		}
		if len(ss) > 1 {
			var l []string
			for s := range ss {
				l = append(l, s)
			}
			sort.Strings(l)
			chk.flag(report.Review, sl.Name, "URLLC slice served from several sites ("+strings.Join(l, ", ")+"); confirm each site is self-contained")
		}
	}
	if deps == 0 && len(sites) == 0 && len(c.inv.Hosts) > 0 {
		chk.flag(report.Review, estateWide, "host sites not reported")
	}
	return affinitySpec.build(chk, fmt.Sprintf("%s checked: dependent VNFs share a site.", plural(deps, "dependency", "dependencies")), "")
}
