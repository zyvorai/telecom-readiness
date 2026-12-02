package rules

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	ranPowerSpec = spec{
		id: "ran-power-001", category: "RAN",
		titleOK:    "RAN hosts run at a fixed, predictable CPU frequency",
		titleIssue: "RAN host power management adds jitter",
		okFix:      "No action required.",
		fix:        "On vDU/vCU hosts set the performance governor, limit C-states to C1 (intel_idle.max_cstate=1 processor.max_cstate=1, or idle=poll), and disable turbo (or use Intel SST-BF/SST-PP) so the frequency is fixed. Report cpu_governor, max_cstate and turbo_enabled.",
	}
	ranRTSpec = spec{
		id: "ran-rt-001", category: "RAN",
		titleOK:    "RAN hosts run a real-time (PREEMPT_RT) kernel",
		titleIssue: "RAN hosts without a confirmed real-time kernel",
		okFix:      "No action required.",
		fix:        "Run vDU/vCU hosts on a PREEMPT_RT kernel (e.g. kernel-rt, linux-image-rt), and report realtime_kernel or a kernel_version carrying the rt suffix.",
	}
	ptpQualitySpec = spec{
		id: "timing-002", category: "Timing / Sync",
		titleOK:    "PTP clock quality within telecom limits",
		titleIssue: "PTP clock quality not proven",
		okFix:      "No action required.",
		fix:        "Lock RAN hosts to a PRTC-traceable grandmaster (clockClass 6) through a G.8275.1 T-BC/T-TSC chain and keep |offset| under 1.1 µs (ITU-T G.8271.1 class A budget at the radio). Report time_sync.clock_class and max_offset_ns from pmc/ptp4l.",
	}
)

// rtKernelRe matches PREEMPT_RT markers in a kernel release string, e.g.
// 5.14.0-284.30.1.rt14.315.el9_2.x86_64, 6.1.0-18-rt-amd64, 5.15.0-1032-realtime.
var rtKernelRe = regexp.MustCompile(`(?i)([.\-+_]rt\d*([.\-+_]|$))|realtime|preempt_rt`)

// IsRTKernel reports whether h runs a real-time kernel (nil when unknown).
func IsRTKernel(h inventory.Host) *bool {
	if h.RealtimeKernel != nil {
		return h.RealtimeKernel
	}
	if strings.TrimSpace(h.KernelVersion) == "" {
		return nil
	}
	b := rtKernelRe.MatchString(h.KernelVersion)
	return &b
}

func ranRules(c *context) []report.Finding {
	if len(c.inv.Hosts) == 0 {
		return []report.Finding{ranPowerSpec.notReported("hosts"), ranRTSpec.notReported("hosts"), ptpQualitySpec.notReported("hosts")}
	}
	return []report.Finding{ranPower(c), ranRT(c), ptpQuality(c)}
}

// noRAN handles estates without RAN hosts: Ready when every placed VNF has a
// type (so RAN would have been recognised), Review otherwise.
func (c *context) noRAN(chk *check) {
	untyped := 0
	for _, v := range c.inv.VNFs {
		if strings.TrimSpace(v.Type) == "" {
			untyped++
		}
	}
	if untyped > 0 || len(c.inv.VNFs) == 0 {
		chk.flag(report.Review, estateWide, fmt.Sprintf("no RAN hosts identified, but %s; RAN workloads cannot be ruled out", plural(untyped, "VNF has no type", "VNFs have no type")))
	}
}

func (c *context) ranHostList() []inventory.Host {
	var out []inventory.Host
	for _, h := range c.inv.Hosts {
		if c.ranHosts[h.Name] {
			out = append(out, h)
		}
	}
	return out
}

func ranPower(c *context) report.Finding {
	chk := newCheck()
	hosts := c.ranHostList()
	for _, h := range hosts {
		switch g := strings.ToLower(strings.TrimSpace(h.CPUGovernor)); g {
		case "":
			chk.flag(report.Review, h.Name, "CPU governor not reported")
		case "performance":
		default:
			chk.flag(report.Blocked, h.Name, fmt.Sprintf("governor %q on a RAN host; L1 deadlines need a fixed frequency", h.CPUGovernor))
		}
		switch {
		case h.MaxCState == nil:
			chk.flag(report.Review, h.Name, "max C-state not reported")
		case *h.MaxCState > 1:
			chk.flag(report.Blocked, h.Name, fmt.Sprintf("C-states up to C%d allowed on a RAN host", *h.MaxCState))
		}
		switch {
		case h.TurboEnabled == nil:
			chk.flag(report.Review, h.Name, "turbo state not reported")
		case *h.TurboEnabled:
			chk.flag(report.Review, h.Name, "turbo enabled; frequency varies with thermal/power headroom")
		}
	}
	if len(hosts) == 0 {
		c.noRAN(chk)
		return ranPowerSpec.build(chk, "No RAN (vDU/vCU) hosts in the inventory.", "")
	}
	return ranPowerSpec.build(chk, fmt.Sprintf("%s: performance governor, C-states ≤ C1, turbo off.", plural(len(hosts), "RAN host", "RAN hosts")), "")
}

func ranRT(c *context) report.Finding {
	chk := newCheck()
	hosts := c.ranHostList()
	for _, h := range hosts {
		rt := IsRTKernel(h)
		switch {
		case rt == nil:
			chk.flag(report.Review, h.Name, "kernel type not reported (realtime_kernel / kernel_version)")
		case !*rt:
			chk.flag(report.Blocked, h.Name, fmt.Sprintf("RAN host runs a non-RT kernel (%s)", firstNonEmpty(h.KernelVersion, "realtime_kernel=false")))
		}
	}
	if len(hosts) == 0 {
		c.noRAN(chk)
		return ranRTSpec.build(chk, "No RAN (vDU/vCU) hosts in the inventory.", "")
	}
	return ranRTSpec.build(chk, fmt.Sprintf("%s run PREEMPT_RT kernels.", plural(len(hosts), "RAN host", "RAN hosts")), "")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ptpMaxOffsetNs is the |offset| budget used for RAN hosts (ITU-T G.8271.1
// network limit of 1.1 µs at the end application, class A).
const ptpMaxOffsetNs = 1100

func ptpQuality(c *context) report.Finding {
	chk := newCheck()
	n, unknown := 0, 0
	for _, h := range c.inv.Hosts {
		ts := h.TimeSync
		if ts == nil || strings.TrimSpace(ts.Protocol) == "" {
			unknown++
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(ts.Protocol))
		if proto != "ptp" && proto != "linuxptp" && proto != "ptp4l" && proto != "gptp" {
			continue
		}
		n++
		ran := c.ranHosts[h.Name]
		hard := report.Review
		if ran {
			hard = report.Blocked
		}
		if ts.ClockClass == nil {
			chk.flag(report.Review, h.Name, "PTP clockClass not reported")
		} else {
			switch cc := *ts.ClockClass; {
			case cc == 6:
			case cc == 7 || (cc >= 135 && cc <= 160):
				chk.flag(report.Review, h.Name, fmt.Sprintf("grandmaster in holdover (clockClass %d)", cc))
			case cc == 52 || cc == 187 || cc == 165 || cc == 248 || cc == 255:
				chk.flag(hard, h.Name, fmt.Sprintf("clock not traceable to a PRTC (clockClass %d)", cc))
			default:
				chk.flag(report.Review, h.Name, fmt.Sprintf("clockClass %d is not a locked PRTC class (6)", cc))
			}
		}
		if ts.MaxOffsetNs == nil {
			chk.flag(report.Review, h.Name, "PTP offset not reported")
		} else if *ts.MaxOffsetNs > ptpMaxOffsetNs || *ts.MaxOffsetNs < -ptpMaxOffsetNs {
			chk.flag(hard, h.Name, fmt.Sprintf("|offset| %d ns exceeds the %d ns budget", abs(*ts.MaxOffsetNs), ptpMaxOffsetNs))
		}
		if ran {
			switch r := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(ts.Role), "_", "-")); r {
			case "":
				chk.flag(report.Review, h.Name, "PTP role not reported")
			case "OC", "ORDINARY", "ORDINARY-CLOCK":
				if !strings.Contains(strings.ToUpper(ts.PTPProfile), "8275") {
					chk.flag(report.Review, h.Name, "ordinary clock with the default profile; use a G.8275.1 T-TSC/T-BC")
				}
			}
		}
	}
	if unknown > 0 {
		chk.flag(report.Review, estateWide, fmt.Sprintf("time synchronisation not reported for %s; clock quality unknown", plural(unknown, "host", "hosts")))
	}
	if n == 0 {
		if len(c.ranHosts) > 0 {
			chk.flag(report.Review, estateWide, "no host reports PTP; clock quality not assessable (see timing-001)")
		}
		return ptpQualitySpec.build(chk, "No PTP hosts in the inventory.", "")
	}
	return ptpQualitySpec.build(chk, fmt.Sprintf("%s locked to a PRTC (clockClass 6) within ±%d ns.", plural(n, "PTP host", "PTP hosts"), ptpMaxOffsetNs), "")
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
