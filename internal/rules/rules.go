// Package rules evaluates an inventory and emits Ready/Review/Blocked findings.
//
// Every rule produces exactly one finding for the whole estate. A finding's
// severity is the worst severity of any entity it covers, and the entities
// behind a non-Ready result are listed in Finding.Affected. Data that is
// missing from the inventory always yields Review ("not reported"), never Ready.
package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

// urllcMaxLatencyUs: a latency target at or below this (1 ms) is treated as
// URLLC-critical. Missing isolation on hosts it covers is Blocked rather than Review.
const urllcMaxLatencyUs = 1000

// Evaluate runs every rule against inv and returns the findings in a stable order.
func Evaluate(inv *inventory.Inventory) []report.Finding {
	ctx := newContext(inv)
	var out []report.Finding
	out = append(out, hostRules(ctx)...)
	out = append(out, networkRules(ctx)...)
	out = append(out, vnfRules(ctx)...)
	out = append(out, latencyRules(ctx)...)
	out = append(out, ebpfRules(ctx)...)
	out = append(out, storageRules(ctx)...)
	return out
}

// Build evaluates inv and assembles the scored report. fallbackTarget names
// the report when the inventory has no estate name.
func Build(inv *inventory.Inventory, fallbackTarget string) report.Report {
	target := strings.TrimSpace(inv.Estate)
	if target == "" {
		target = fallbackTarget
	}
	return report.Build(target, Evaluate(inv))
}

// context carries derived facts shared by rules.
type context struct {
	inv *inventory.Inventory
	// critical hosts are covered by a URLLC-critical latency target.
	critical map[string]bool
	// inScope hosts are covered by any latency target (all hosts if none declared).
	inScope map[string]bool
}

func newContext(inv *inventory.Inventory) *context {
	c := &context{inv: inv, critical: map[string]bool{}, inScope: map[string]bool{}}
	if len(inv.LatencyTargets) == 0 {
		for _, h := range inv.Hosts {
			c.inScope[h.Name] = true
		}
		return c
	}
	for _, t := range inv.LatencyTargets {
		crit := t.MaxLatencyUs != nil && *t.MaxLatencyUs <= urllcMaxLatencyUs
		hosts := t.Hosts
		if len(hosts) == 0 {
			for _, h := range inv.Hosts {
				hosts = append(hosts, h.Name)
			}
		}
		for _, h := range hosts {
			c.inScope[h] = true
			if crit {
				c.critical[h] = true
			}
		}
	}
	return c
}

// gapSeverity is the severity for a hard shortfall on a host: Blocked for
// URLLC-critical hosts, Review otherwise.
func (c *context) gapSeverity(host string) report.Severity {
	if c.critical[host] {
		return report.Blocked
	}
	return report.Review
}

// check accumulates issues for one rule.
type check struct {
	worst    report.Severity
	issues   []string
	affected []string
	seen     map[string]bool
}

func newCheck() *check { return &check{worst: report.Ready, seen: map[string]bool{}} }

// flag records an issue for entity who.
func (c *check) flag(sev report.Severity, who, msg string) {
	if sev.Rank() > c.worst.Rank() {
		c.worst = sev
	}
	if sev == report.Ready {
		return
	}
	c.issues = append(c.issues, who+": "+msg)
	if !c.seen[who] {
		c.seen[who] = true
		c.affected = append(c.affected, who)
	}
}

// spec is the static text of a rule.
type spec struct {
	id, category        string
	titleOK, titleIssue string
	okFix, fix          string
}

// build turns a check into a finding. okDesc is used when nothing was flagged;
// note is appended to the description either way.
func (s spec) build(c *check, okDesc, note string) report.Finding {
	f := report.Finding{ID: s.id, Category: s.category, Severity: c.worst}
	if c.worst == report.Ready {
		f.Title, f.Description, f.Remediation = s.titleOK, okDesc, s.okFix
	} else {
		f.Title, f.Description, f.Remediation = s.titleIssue, strings.Join(c.issues, "; ")+".", s.fix
		f.Affected = c.affected
	}
	if note != "" {
		f.Description += " " + note
	}
	return f
}

// notReported is a Review finding for a whole section that is absent.
func (s spec) notReported(what string) report.Finding {
	c := newCheck()
	c.flag(report.Review, "inventory", what+" not reported")
	f := s.build(c, "", "")
	f.Affected = nil
	return f
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func joinOr(items []string, empty string) string {
	if len(items) == 0 {
		return empty
	}
	return strings.Join(items, ", ")
}

func isTrue(b *bool) bool { return b != nil && *b }

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
