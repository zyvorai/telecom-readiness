package rules

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var sliceIsoSpec = spec{
	id: "slice-002", category: "Network Slicing",
	titleOK:    "Slices isolated on the data plane (VLAN / SR-IOV)",
	titleIssue: "Slice data-plane isolation gaps",
	okFix:      "No action required.",
	fix:        "Give every slice its own VLAN set (no overlap), and URLLC slices a dedicated PF or dedicated VFs with rate limits; tag VNF interfaces with the slice VLAN. Report slices[].isolation, slices[].vlans and interfaces[].vlan.",
}

func sliceIsolationRules(c *context) []report.Finding {
	if len(c.inv.Slices) == 0 {
		return []report.Finding{sliceIsoSpec.notReported("network slices")}
	}
	chk := newCheck()

	// VLAN overlap between slices.
	owner := map[int]string{}
	for _, sl := range c.inv.Slices {
		for _, vl := range sl.VLANs {
			if o, ok := owner[vl]; ok && o != sl.Name {
				chk.flag(report.Blocked, sl.Name, fmt.Sprintf("VLAN %d also used by slice %s", vl, o))
				continue
			}
			owner[vl] = sl.Name
		}
	}

	// Which slices use each host NIC (host/nic -> set of slices).
	nicSlices := map[string]map[string]bool{}
	for _, v := range c.inv.VNFs {
		if v.Host == "" {
			continue
		}
		for _, it := range v.Interfaces {
			if it.HostNIC == "" {
				continue
			}
			key := v.Host + "/" + it.HostNIC
			if nicSlices[key] == nil {
				nicSlices[key] = map[string]bool{}
			}
			for _, s := range v.Slices {
				nicSlices[key][s] = true
			}
		}
	}

	for _, sl := range c.inv.Slices {
		urllc := c.urllcSlices[sl.Name]
		hard := report.Review
		if urllc {
			hard = report.Blocked
		}
		iso := strings.ToLower(strings.TrimSpace(sl.Isolation))
		switch iso {
		case "":
			chk.flag(report.Review, sl.Name, "isolation not reported")
		case "shared", "none":
			chk.flag(hard, sl.Name, fmt.Sprintf("isolation %q: slice traffic shares the data plane with other slices", sl.Isolation))
		case "vlan":
			if len(sl.VLANs) == 0 {
				chk.flag(report.Review, sl.Name, "VLAN isolation declared but no VLANs reported")
			}
			if urllc {
				chk.flag(report.Review, sl.Name, "URLLC slice isolated by VLAN only; consider dedicated VFs/PF for bandwidth guarantees")
			}
		case "dedicated-pf", "dedicated-vf":
		default:
			chk.flag(report.Review, sl.Name, fmt.Sprintf("unrecognised isolation %q (dedicated-pf, dedicated-vf, vlan, shared)", sl.Isolation))
		}

		vlans := map[int]bool{}
		for _, vl := range sl.VLANs {
			vlans[vl] = true
		}
		for _, vn := range c.sliceVNFs[sl.Name] {
			v := c.vnf(vn)
			for _, it := range v.Interfaces {
				if it.HostNIC != "" && v.Host != "" && (iso == "dedicated-pf" || iso == "dedicated-vf") {
					var others []string
					for s := range nicSlices[v.Host+"/"+it.HostNIC] {
						if s != sl.Name {
							others = append(others, s)
						}
					}
					sort.Strings(others)
					if len(others) > 0 {
						msg := fmt.Sprintf("%s/%s (used by %s) also carries slice(s) %s", v.Host, it.HostNIC, vn, strings.Join(others, ", "))
						if iso == "dedicated-pf" {
							chk.flag(report.Blocked, sl.Name, msg+"; PF is not dedicated")
						} else if urllc {
							chk.flag(report.Review, sl.Name, msg+"; set VF rate limits / QoS")
						}
					}
				}
				if it.VLAN != nil && len(vlans) > 0 && len(v.Slices) == 1 && !vlans[*it.VLAN] && *it.VLAN != 0 {
					chk.flag(report.Review, sl.Name, fmt.Sprintf("%s interface %s uses VLAN %d, not one of the slice VLANs", vn, it.Name, *it.VLAN))
				}
			}
		}
	}
	return []report.Finding{sliceIsoSpec.build(chk, fmt.Sprintf("%s have non-overlapping VLANs and isolation matching their service type.", plural(len(c.inv.Slices), "slice", "slices")), "")}
}
