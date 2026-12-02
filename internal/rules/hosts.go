package rules

import (
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var hostSpec = spec{
	id: "host-001", category: "Hardware / Hosts",
	titleOK:    "Host hardware inventory complete",
	titleIssue: "Host hardware details missing from inventory",
	okFix:      "No action required.",
	fix:        "Collect CPU model/cores, NUMA node count, kernel version and source platform for each host (lscpu, numactl -H, uname -r) and add them to the inventory.",
}

// hostRules checks that each host reports the basics needed for any other
// rule to be trusted.
func hostRules(c *context) []report.Finding {
	if len(c.inv.Hosts) == 0 {
		return []report.Finding{hostSpec.notReported("hosts")}
	}
	chk := newCheck()
	platforms := map[string]bool{}
	var platformList []string
	for _, h := range c.inv.Hosts {
		var missing []string
		if strings.TrimSpace(h.CPU.Model) == "" {
			missing = append(missing, "cpu.model")
		}
		if h.CPU.Cores == nil {
			missing = append(missing, "cpu.cores")
		}
		if h.NUMANodes == nil {
			missing = append(missing, "numa_nodes")
		}
		if strings.TrimSpace(h.KernelVersion) == "" {
			missing = append(missing, "kernel_version")
		}
		if strings.TrimSpace(h.Platform) == "" {
			missing = append(missing, "platform")
		} else if !platforms[h.Platform] {
			platforms[h.Platform] = true
			platformList = append(platformList, h.Platform)
		}
		if len(missing) > 0 {
			chk.flag(report.Review, h.Name, "not reported: "+strings.Join(missing, ", "))
		}
	}
	ok := plural(len(c.inv.Hosts), "host reports", "hosts report") +
		" CPU, NUMA, kernel and platform details (source platform: " + joinOr(platformList, "n/a") + ")."
	return []report.Finding{hostSpec.build(chk, ok, "")}
}
