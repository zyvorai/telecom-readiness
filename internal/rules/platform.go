package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	powerSpec = spec{
		id: "cpu-power-001", category: "Compute / CPU",
		titleOK:    "CPU power management tuned for low latency",
		titleIssue: "CPU frequency / C-state settings add latency jitter",
		okFix:      "No action required.",
		fix:        "Use the performance governor and limit C-states (intel_idle.max_cstate=1 processor.max_cstate=1, or a tuned realtime/cpu-partitioning profile) on latency-sensitive hosts. Report cpu_governor and max_cstate (or kernel_cmdline).",
	}
	timingSpec = spec{
		id: "timing-001", category: "Timing / Sync",
		titleOK:    "Time synchronisation in place",
		titleIssue: "Time synchronisation gaps",
		okFix:      "No action required.",
		fix:        "Run PTP (linuxptp ptp4l/phc2sys, ITU-T G.8275.1 telecom profile) on hosts carrying vDU/vCU/RAN functions and NTP/chrony elsewhere. Report time_sync for every host.",
	}
)

func platformRules(c *context) []report.Finding {
	if len(c.inv.Hosts) == 0 {
		return []report.Finding{powerSpec.notReported("hosts"), timingSpec.notReported("hosts")}
	}
	return []report.Finding{cpuPower(c), timing(c)}
}

func cpuPower(c *context) report.Finding {
	chk := newCheck()
	n := 0
	for _, h := range c.inv.Hosts {
		if !c.inScope[h.Name] {
			continue
		}
		n++
		gap := c.gapSeverity(h.Name)
		switch g := strings.ToLower(strings.TrimSpace(h.CPUGovernor)); g {
		case "":
			chk.flag(report.Review, h.Name, "CPU frequency governor not reported")
		case "performance":
		default:
			chk.flag(gap, h.Name, fmt.Sprintf("CPU governor %q scales frequency under load", h.CPUGovernor))
		}
		switch {
		case h.MaxCState == nil:
			chk.flag(report.Review, h.Name, "max C-state not reported")
		case *h.MaxCState > 1:
			chk.flag(gap, h.Name, fmt.Sprintf("deep C-states allowed (max_cstate=%d) add wake-up latency", *h.MaxCState))
		}
	}
	if n == 0 {
		chk.flag(report.Review, "inventory", "no hosts in latency scope")
		f := powerSpec.build(chk, "", "")
		f.Affected = nil
		return f
	}
	return powerSpec.build(chk, fmt.Sprintf("%s in latency scope run the performance governor with C-states limited to C1.", plural(n, "host", "hosts")), "")
}

func timing(c *context) report.Finding {
	chk := newCheck()
	for _, h := range c.inv.Hosts {
		ts := h.TimeSync
		if ts == nil || strings.TrimSpace(ts.Protocol) == "" {
			chk.flag(report.Review, h.Name, "time synchronisation not reported")
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ts.Protocol))
		isPTP := proto == "ptp" || proto == "linuxptp" || proto == "ptp4l" || proto == "gptp"
		if c.ranHosts[h.Name] {
			switch {
			case !isPTP:
				chk.flag(report.Blocked, h.Name, fmt.Sprintf("RAN host uses %s; fronthaul needs PTP (ITU-T G.8275.x)", ts.Protocol))
				continue
			case ts.Synced != nil && !*ts.Synced:
				chk.flag(report.Blocked, h.Name, "PTP not locked on a RAN host")
				continue
			case ts.Synced == nil:
				chk.flag(report.Review, h.Name, "PTP lock state not reported")
			}
			p := strings.ToUpper(ts.PTPProfile)
			switch {
			case p == "":
				chk.flag(report.Review, h.Name, "PTP profile not reported")
			case !strings.Contains(p, "8275"):
				chk.flag(report.Review, h.Name, fmt.Sprintf("PTP profile %q is not a telecom profile (G.8275.1/.2)", ts.PTPProfile))
			}
			continue
		}
		switch {
		case proto == "none" || proto == "off":
			chk.flag(report.Review, h.Name, "no time synchronisation")
		case ts.Synced != nil && !*ts.Synced:
			chk.flag(report.Review, h.Name, fmt.Sprintf("%s not synchronised", ts.Protocol))
		}
	}
	ran := len(c.ranHosts)
	return timingSpec.build(chk, fmt.Sprintf("All %d host(s) are synchronised; %d RAN host(s) run PTP with a telecom profile.", len(c.inv.Hosts), ran), "")
}
