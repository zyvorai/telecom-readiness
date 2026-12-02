package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	isolSpec = spec{
		id: "latency-001", category: "URLLC / Latency",
		titleOK:    "CPU isolation configured for latency-sensitive hosts",
		titleIssue: "CPU isolation not configured for latency-sensitive hosts",
		okFix:      "No action required. Kairon supports dedicated CPU profiles.",
		fix:        "Configure isolcpus and nohz_full (and rcu_nocbs) for the data-plane cores. Kairon supports dedicated CPU profiles. Report isolcpus / nohz_full for every host.",
	}
	irqSpec = spec{
		id: "latency-002", category: "URLLC / Latency",
		titleOK:    "IRQ affinity configured for latency-sensitive hosts",
		titleIssue: "IRQ affinity not configured for latency-sensitive hosts",
		okFix:      "No action required.",
		fix:        "Disable irqbalance for data-plane cores and pin device IRQs to housekeeping CPUs (/proc/irq/*/smp_affinity). Report irq_affinity_configured for every host.",
	}
	numaSpec = spec{
		id: "latency-003", category: "URLLC / Latency",
		titleOK:    "NUMA topology known for latency-sensitive hosts",
		titleIssue: "NUMA topology incomplete for latency-sensitive hosts",
		okFix:      "Keep VNF vCPUs, huge pages and NIC VFs on the same NUMA node.",
		fix:        "Report numa_nodes for each host and numa_node for each NIC so VNF vCPUs, memory and VFs can be placed on one NUMA node.",
	}
	targetSpec = spec{
		id: "latency-004", category: "URLLC / Latency",
		titleOK:    "Latency targets declared",
		titleIssue: "Latency targets not (fully) declared",
		okFix:      "No action required.",
		fix:        "Declare latency_targets with max_latency_us (and hosts) for each slice. Targets of 1000 µs or less are treated as URLLC-critical and make missing isolation a blocker.",
	}
)

// state of a kernel-cmdline style setting
type setting int

const (
	notReported setting = iota
	notConfigured
	configured
)

func classifySetting(p *string) setting {
	if p == nil {
		return notReported
	}
	switch strings.ToLower(strings.TrimSpace(*p)) {
	case "", "none", "-", "n/a", "off", "no":
		return notConfigured
	}
	return configured
}

func latencyRules(c *context) []report.Finding {
	var scope []inventory.Host
	for _, h := range c.inv.Hosts {
		if c.inScope[h.Name] {
			scope = append(scope, h)
		}
	}
	targets := targetCheck(c)
	if len(scope) == 0 {
		return []report.Finding{
			isolSpec.notReported("hosts"),
			irqSpec.notReported("hosts"),
			numaSpec.notReported("hosts"),
			targets,
		}
	}

	isol, irq, numa := newCheck(), newCheck(), newCheck()
	for _, h := range scope {
		gap := c.gapSeverity(h.Name)
		// CPU isolation: both isolcpus and nohz_full.
		var missing, off []string
		for _, s := range []struct {
			name string
			val  *string
		}{{"isolcpus", h.Isolcpus}, {"nohz_full", h.NohzFull}} {
			switch classifySetting(s.val) {
			case notReported:
				missing = append(missing, s.name)
			case notConfigured:
				off = append(off, s.name)
			}
		}
		switch {
		case len(off) > 0:
			msg := strings.Join(off, " and ") + " not configured"
			if len(missing) > 0 {
				msg += "; " + strings.Join(missing, " and ") + " not reported"
			}
			if gap == report.Blocked {
				msg += " (URLLC-critical host with shared cores)"
			}
			isol.flag(gap, h.Name, msg)
		case len(missing) > 0:
			isol.flag(report.Review, h.Name, strings.Join(missing, " and ")+" not reported")
		}

		// IRQ affinity.
		switch {
		case h.IRQAffinityConfigured == nil:
			irq.flag(report.Review, h.Name, "IRQ affinity not reported")
		case !*h.IRQAffinityConfigured:
			irq.flag(gap, h.Name, "IRQ affinity not configured")
		}

		// NUMA.
		if h.NUMANodes == nil {
			numa.flag(report.Review, h.Name, "NUMA node count not reported")
		} else if *h.NUMANodes > 1 {
			var unk []string
			for _, n := range h.NICs {
				if n.NUMANode == nil {
					unk = append(unk, n.Name)
				}
			}
			if len(unk) > 0 {
				numa.flag(report.Review, h.Name, fmt.Sprintf("%d NUMA nodes but NIC NUMA placement not reported for %s", *h.NUMANodes, strings.Join(unk, ", ")))
			}
		}
	}
	n := len(scope)
	return []report.Finding{
		isolSpec.build(isol, fmt.Sprintf("%s in scope have isolcpus and nohz_full configured.", plural(n, "host", "hosts")), ""),
		irqSpec.build(irq, fmt.Sprintf("%s in scope have IRQ affinity configured.", plural(n, "host", "hosts")), ""),
		numaSpec.build(numa, fmt.Sprintf("NUMA node count and NIC placement reported for %s in scope.", plural(n, "host", "hosts")), ""),
		targets,
	}
}

func targetCheck(c *context) report.Finding {
	ts := c.inv.LatencyTargets
	if len(ts) == 0 {
		chk := newCheck()
		chk.flag(report.Review, "inventory", "no latency targets declared; all hosts are checked but none is treated as URLLC-critical")
		f := targetSpec.build(chk, "", "")
		f.Affected = nil
		return f
	}
	chk := newCheck()
	var desc []string
	for _, t := range ts {
		if t.MaxLatencyUs == nil {
			chk.flag(report.Review, t.Name, "max_latency_us not reported")
			continue
		}
		kind := "standard"
		if *t.MaxLatencyUs <= urllcMaxLatencyUs {
			kind = "URLLC-critical"
		}
		desc = append(desc, fmt.Sprintf("%s (%d µs, %s)", t.Name, *t.MaxLatencyUs, kind))
	}
	return targetSpec.build(chk, "Targets: "+strings.Join(desc, "; ")+".", "")
}
