package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var drSpec = spec{
	id: "dr-001", category: "Resilience / DR",
	titleOK:    "Multi-site DR posture defined",
	titleIssue: "Multi-site DR hints",
	okFix:      "No action required. Atlas can carry storage replication policies across sites.",
	fix:        "Define at least two sites, give every VNF a dr_strategy and a dr_site different from its primary site, and replicate storage off-site (Atlas replication policies). These are planning hints and never block migration.",
}

// drRules never return Blocked: DR posture is advice for wave planning.
func drRules(c *context) []report.Finding {
	chk := newCheck()
	sites := map[string]bool{}
	var siteList []string
	add := func(s string) {
		if s != "" && !sites[s] {
			sites[s] = true
			siteList = append(siteList, s)
		}
	}
	for _, s := range c.inv.Sites {
		add(s.Name)
	}
	for _, h := range c.inv.Hosts {
		add(h.Site)
	}
	switch len(sites) {
	case 0:
		chk.flag(report.Review, "inventory", "sites not reported; DR posture unknown")
	case 1:
		chk.flag(report.Review, "inventory", fmt.Sprintf("single site %s; no DR target", siteList[0]))
	}
	for _, v := range c.inv.VNFs {
		primary := ""
		if h := c.hosts[v.Host]; h != nil {
			primary = h.Site
		}
		switch s := strings.ToLower(strings.TrimSpace(v.DRStrategy)); {
		case s == "":
			chk.flag(report.Review, v.Name, "dr_strategy not reported")
		case s == "none":
			chk.flag(report.Review, v.Name, "no DR protection")
		case v.DRSite == "":
			chk.flag(report.Review, v.Name, "dr_site not reported")
		case primary != "" && v.DRSite == primary:
			chk.flag(report.Review, v.Name, fmt.Sprintf("DR site %s is the same as the primary site", v.DRSite))
		}
	}
	for _, s := range c.inv.Storage {
		switch r := strings.ToLower(strings.TrimSpace(s.Replication)); r {
		case "":
			chk.flag(report.Review, s.Name, "replication not reported")
		case "none":
			chk.flag(report.Review, s.Name, "not replicated off-site")
		}
	}
	f := drSpec.build(chk, fmt.Sprintf("Sites: %s. Every VNF has an off-site DR strategy and storage is replicated.", joinOr(siteList, "none")), "")
	if len(f.Affected) == 1 && f.Affected[0] == "inventory" {
		f.Affected = nil
	}
	return []report.Finding{f}
}
