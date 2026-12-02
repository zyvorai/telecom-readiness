package rules

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	isoCompleteSpec = spec{
		id: "latency-005", category: "URLLC / Latency",
		titleOK:    "CPU isolation complete (isolcpus, nohz_full, rcu_nocbs aligned, housekeeping kept)",
		titleIssue: "CPU isolation incomplete or inconsistent",
		okFix:      "No action required.",
		fix:        "Isolate the same CPU set with isolcpus, nohz_full and rcu_nocbs, keep CPU 0 (and its SMT sibling) plus at least one core per NUMA node for housekeeping, and report logical_cpus.",
	}
	nicIRQSpec = spec{
		id: "latency-006", category: "URLLC / Latency",
		titleOK:    "Kernel NIC interrupts steered away from isolated CPUs",
		titleIssue: "Kernel NIC interrupts may land on isolated CPUs",
		okFix:      "No action required.",
		fix:        "Pin kernel-driver NIC IRQs to housekeeping CPUs (/proc/irq/<n>/smp_affinity_list, irqbalance --banirq or IRQBALANCE_BANNED_CPULIST, isolcpus=managed_irq) and report each NIC's irq_affinity.",
	}
)

func cpuSet(p *string) (map[int]bool, bool) {
	if classifySetting(p) != configured {
		return nil, false
	}
	l, err := inventory.ParseCPUList(*p)
	if err != nil {
		return nil, false
	}
	m := make(map[int]bool, len(l))
	for _, c := range l {
		m[c] = true
	}
	return m, true
}

// missingFrom returns the CPUs in a that are not in b, as a compact list.
func missingFrom(a, b map[int]bool) string {
	var miss []int
	for c := range a {
		if !b[c] {
			miss = append(miss, c)
		}
	}
	if len(miss) == 0 {
		return ""
	}
	return formatCPUs(miss)
}

// formatCPUs renders CPUs as a Linux CPU list ("2-5,8").
func formatCPUs(cpus []int) string {
	sort.Ints(cpus)
	var parts []string
	for i := 0; i < len(cpus); {
		j := i
		for j+1 < len(cpus) && cpus[j+1] == cpus[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, fmt.Sprint(cpus[i]))
		} else {
			parts = append(parts, fmt.Sprintf("%d-%d", cpus[i], cpus[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

func latencyAdvancedRules(c *context) []report.Finding {
	var scope []inventory.Host
	for _, h := range c.inv.Hosts {
		if c.inScope[h.Name] {
			scope = append(scope, h)
		}
	}
	if len(scope) == 0 {
		return []report.Finding{isoCompleteSpec.notReported("hosts"), nicIRQSpec.notReported("hosts")}
	}
	return []report.Finding{isolationCompleteness(c, scope), nicIRQAffinity(c, scope)}
}

func isolationCompleteness(c *context, scope []inventory.Host) report.Finding {
	chk := newCheck()
	for _, h := range scope {
		gap := c.gapSeverity(h.Name)
		iso, isoOK := cpuSet(h.Isolcpus)
		switch classifySetting(h.Isolcpus) {
		case notReported:
			chk.flag(report.Review, h.Name, "isolcpus not reported; isolation completeness not assessable")
			continue
		case notConfigured:
			chk.flag(report.Review, h.Name, "no CPU isolation configured (see latency-001)")
			continue
		}
		if !isoOK || len(iso) == 0 {
			chk.flag(report.Review, h.Name, "isolcpus lists no CPUs")
			continue
		}
		if nohz, ok := cpuSet(h.NohzFull); ok {
			if m := missingFrom(iso, nohz); m != "" {
				chk.flag(report.Review, h.Name, fmt.Sprintf("nohz_full does not cover isolated CPUs %s (tick still runs there)", m))
			}
		}
		switch classifySetting(h.RCUNocbs) {
		case notReported:
			chk.flag(report.Review, h.Name, "rcu_nocbs not reported")
		case notConfigured:
			chk.flag(gap, h.Name, "rcu_nocbs not configured; RCU callbacks run on isolated CPUs")
		default:
			if rcu, ok := cpuSet(h.RCUNocbs); ok {
				if m := missingFrom(iso, rcu); m != "" {
					chk.flag(report.Review, h.Name, fmt.Sprintf("rcu_nocbs does not cover isolated CPUs %s", m))
				}
			}
		}
		if iso[0] {
			chk.flag(report.Review, h.Name, "CPU 0 is isolated; keep CPU 0 for housekeeping and boot-time interrupts")
		}
		if h.LogicalCPUs != nil {
			if len(iso) >= *h.LogicalCPUs {
				chk.flag(report.Blocked, h.Name, fmt.Sprintf("all %d logical CPUs are isolated; no housekeeping CPU left for the kernel and host agents", *h.LogicalCPUs))
			} else if *h.LogicalCPUs-len(iso) < 2 {
				chk.flag(report.Review, h.Name, "only one housekeeping CPU left")
			}
		}
	}
	return isoCompleteSpec.build(chk, fmt.Sprintf("%s in scope isolate the same CPUs with isolcpus, nohz_full and rcu_nocbs and keep housekeeping CPUs.", plural(len(scope), "host", "hosts")), "")
}

func nicIRQAffinity(c *context, scope []inventory.Host) report.Finding {
	chk := newCheck()
	assessed := 0
	for _, h := range scope {
		iso, ok := cpuSet(h.Isolcpus)
		if !ok || len(iso) == 0 {
			continue
		}
		gap := c.gapSeverity(h.Name)
		for _, n := range h.NICs {
			if dpdkBindDrivers[strings.ToLower(n.DPDKBoundDriver)] {
				continue // polled by a PMD, no kernel interrupts
			}
			assessed++
			who := h.Name + "/" + n.Name
			switch classifySetting(n.IRQAffinity) {
			case notReported:
				chk.flag(report.Review, who, "IRQ affinity not reported")
			case notConfigured:
				chk.flag(gap, who, "IRQs not pinned; irqbalance may place them on isolated CPUs")
			default:
				irq, ok := cpuSet(n.IRQAffinity)
				if !ok {
					chk.flag(report.Review, who, "IRQ affinity could not be parsed")
					continue
				}
				var overlap []int
				for cpu := range irq {
					if iso[cpu] {
						overlap = append(overlap, cpu)
					}
				}
				if len(overlap) > 0 {
					chk.flag(gap, who, fmt.Sprintf("IRQs pinned to isolated CPUs %s", formatCPUs(overlap)))
				}
			}
		}
	}
	if assessed == 0 {
		chk.flag(report.Review, estateWide, "no kernel-driver NICs on hosts with CPU isolation; NIC IRQ affinity not assessable")
	}
	return nicIRQSpec.build(chk, fmt.Sprintf("%s on isolated hosts have IRQs pinned to housekeeping CPUs.", plural(assessed, "kernel-driver NIC", "kernel-driver NICs")), "")
}
