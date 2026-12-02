package rules

import (
	"fmt"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var sliceSpec = spec{
	id: "slice-001", category: "Network Slicing",
	titleOK:    "Network slices mapped to VNFs and latency targets",
	titleIssue: "Network slicing readiness gaps",
	okFix:      "No action required. Carry the S-NSSAI to VNF mapping into Kairon placement profiles.",
	fix:        "Declare each slice with its SST/SD, map serving VNFs via vnfs[].slices, give URLLC slices (SST 2) a latency target of 1000 µs or less, and place their VNFs only on hosts that target covers.",
}

var sstNames = map[int]string{1: "eMBB", 2: "URLLC", 3: "MIoT", 4: "V2X", 5: "HMTC"}

func sliceRules(c *context) []report.Finding {
	if len(c.inv.Slices) == 0 {
		return []report.Finding{sliceSpec.notReported("network slices")}
	}
	chk := newCheck()
	targetMax := map[string]*int{}
	for _, t := range c.inv.LatencyTargets {
		targetMax[t.Name] = t.MaxLatencyUs
	}
	var desc []string
	for _, sl := range c.inv.Slices {
		kind := "unknown SST"
		if sl.SST != nil {
			kind = fmt.Sprintf("SST %d", *sl.SST)
			if n, ok := sstNames[*sl.SST]; ok {
				kind += " " + n
			} else if *sl.SST >= 128 {
				kind += " operator-specific"
			}
		}
		var served []string
		for _, v := range c.inv.VNFs {
			for _, s := range v.Slices {
				if s == sl.Name {
					served = append(served, v.Name)
				}
			}
		}
		desc = append(desc, fmt.Sprintf("%s (%s, %d VNF(s))", sl.Name, kind, len(served)))

		if sl.SST == nil {
			chk.flag(report.Review, sl.Name, "sst not reported")
		} else if _, std := sstNames[*sl.SST]; !std && *sl.SST < 128 {
			chk.flag(report.Review, sl.Name, fmt.Sprintf("SST %d is neither standardised (1-5) nor operator-specific (128-255)", *sl.SST))
		}
		if len(served) == 0 {
			chk.flag(report.Review, sl.Name, "no VNF serves this slice")
		}
		if !c.urllcSlices[sl.Name] {
			continue
		}
		max := targetMax[sl.LatencyTarget]
		if sl.LatencyTarget == "" || max == nil || *max > urllcMaxLatencyUs {
			chk.flag(report.Review, sl.Name, "URLLC slice has no latency target of 1000 µs or less")
			continue
		}
		cov := c.targetHosts[sl.LatencyTarget]
		for _, vn := range served {
			v := c.vnf(vn)
			if !c.sensitive(v) {
				continue // e.g. control-plane functions marked latency_sensitive=false
			}
			switch {
			case v.Host == "":
				chk.flag(report.Review, sl.Name, fmt.Sprintf("placement of %s not reported", vn))
			case !cov[v.Host]:
				chk.flag(report.Blocked, sl.Name, fmt.Sprintf("%s runs on %s, outside latency target %s", vn, v.Host, sl.LatencyTarget))
			}
		}
	}
	return []report.Finding{sliceSpec.build(chk,
		"Every slice has an SST and serving VNFs; latency-sensitive VNFs of URLLC slices run only on hosts within the slice latency target.",
		"Slices: "+joinOr(desc, "none")+".")}
}
