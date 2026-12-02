// Package plan derives estate-level views from an inventory and its
// findings: migration waves with risk, capacity headroom, per-host
// drill-down and the executive summary.
package plan

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

// Graph is the result of ordering VNFs by dependency.
type Graph struct {
	Waves   [][]string          // VNF names per wave, dependencies first
	Cyclic  []string            // VNFs in or behind a cycle, inventory order
	Unknown map[string][]string // VNF -> depends_on names not in the inventory
}

// Order topologically sorts VNFs (Kahn's algorithm, O(V+E)). VNFs within a
// wave keep inventory order. Unknown dependencies are ignored for ordering
// and reported in Unknown.
func Order(vnfs []inventory.VNF) Graph {
	idx := make(map[string]int, len(vnfs))
	for i, v := range vnfs {
		if _, dup := idx[v.Name]; !dup {
			idx[v.Name] = i
		}
	}
	g := Graph{Unknown: map[string][]string{}}
	indeg := make([]int, len(vnfs))
	dependents := make([][]int, len(vnfs))
	for i, v := range vnfs {
		seen := map[int]bool{}
		for _, d := range v.DependsOn {
			j, ok := idx[d]
			if !ok {
				g.Unknown[v.Name] = append(g.Unknown[v.Name], d)
				continue
			}
			if seen[j] {
				continue
			}
			seen[j] = true
			indeg[i]++
			dependents[j] = append(dependents[j], i)
		}
	}
	var level []int
	for i := range vnfs {
		if indeg[i] == 0 {
			level = append(level, i)
		}
	}
	done := 0
	for len(level) > 0 {
		names := make([]string, len(level))
		var next []int
		for k, i := range level {
			names[k] = vnfs[i].Name
			for _, j := range dependents[i] {
				indeg[j]--
				if indeg[j] == 0 {
					next = append(next, j)
				}
			}
		}
		done += len(level)
		g.Waves = append(g.Waves, names)
		sort.Ints(next)
		level = next
	}
	if done < len(vnfs) {
		for i, v := range vnfs {
			if indeg[i] > 0 {
				g.Cyclic = append(g.Cyclic, v.Name)
			}
		}
	}
	return g
}

// entityIndex maps an entity name used in Finding.Affected to the VNFs and
// hosts it concerns.
type entityIndex struct {
	inv        *inventory.Inventory
	vnfsByHost map[string][]string
}

func newIndex(inv *inventory.Inventory) *entityIndex {
	ix := &entityIndex{inv: inv, vnfsByHost: map[string][]string{}}
	for _, v := range inv.VNFs {
		if v.Host != "" {
			ix.vnfsByHost[v.Host] = append(ix.vnfsByHost[v.Host], v.Name)
		}
	}
	return ix
}

// hostOf returns the host an affected entity belongs to ("" if none):
// a host name, or "host/nic".
func hostOf(entity string, hosts map[string]bool) string {
	if hosts[entity] {
		return entity
	}
	if i := strings.IndexByte(entity, '/'); i > 0 && hosts[entity[:i]] {
		return entity[:i]
	}
	return ""
}

// Build computes every estate view and attaches it to r.
func Build(inv *inventory.Inventory, r *report.Report) {
	hosts := map[string]bool{}
	for _, h := range inv.Hosts {
		hosts[h.Name] = true
	}
	vnfByName := map[string]*inventory.VNF{}
	for i := range inv.VNFs {
		vnfByName[inv.VNFs[i].Name] = &inv.VNFs[i]
	}

	// For each VNF and host, the non-Ready findings that touch it.
	vnfFindings := map[string]map[int]bool{}
	hostFindings := map[string]map[int]bool{}
	add := func(m map[string]map[int]bool, k string, fi int) {
		if m[k] == nil {
			m[k] = map[int]bool{}
		}
		m[k][fi] = true
	}
	// Entities other than hosts/VNFs: storage backends and slices touch the
	// VNFs that use them.
	storageUsers := map[string][]string{}
	sliceUsers := map[string][]string{}
	for _, v := range inv.VNFs {
		if v.StorageBackend != "" {
			storageUsers[v.StorageBackend] = append(storageUsers[v.StorageBackend], v.Name)
		}
		for _, s := range v.Slices {
			sliceUsers[s] = append(sliceUsers[s], v.Name)
		}
	}
	ix := newIndex(inv)
	for fi, f := range r.Findings {
		if f.Severity == report.Ready {
			continue
		}
		for _, a := range f.Affected {
			if h := hostOf(a, hosts); h != "" {
				add(hostFindings, h, fi)
				for _, vn := range ix.vnfsByHost[h] {
					add(vnfFindings, vn, fi)
				}
				continue
			}
			if v, ok := vnfByName[a]; ok {
				add(vnfFindings, v.Name, fi)
				if v.Host != "" {
					add(hostFindings, v.Host, fi)
				}
				continue
			}
			for _, vn := range storageUsers[a] {
				add(vnfFindings, vn, fi)
			}
			for _, vn := range sliceUsers[a] {
				add(vnfFindings, vn, fi)
			}
		}
	}

	r.Waves = waves(inv, r.Findings, vnfFindings)
	r.Capacity = Capacity(inv)
	r.Hosts = hostViews(inv, r.Findings, hostFindings, ix)
	r.Executive = executive(inv, r)
}

// Wave risk: every distinct finding touching a wave's VNFs (directly, via
// their host or NIC, storage backend or slice) independently "leaves" 75%
// (Blocked) or 95% (Review) of the wave's confidence, so
//
//	risk = 100 × (1 − 0.75^blocked × 0.95^review)
//
// One blocker is 25, two 44, five 76; ten Review items 40. The score rises
// with every finding but never saturates abruptly.
const (
	riskBlockedKeep = 0.75
	riskReviewKeep  = 0.95
)

// RiskScore computes the 0-100 wave risk score.
func RiskScore(blocked, review int) int {
	keep := math.Pow(riskBlockedKeep, float64(blocked)) * math.Pow(riskReviewKeep, float64(review))
	return int(math.Round(100 * (1 - keep)))
}

func waves(inv *inventory.Inventory, fs []report.Finding, vnfFindings map[string]map[int]bool) []report.Wave {
	g := Order(inv.VNFs)
	groups := g.Waves
	if len(g.Cyclic) > 0 {
		groups = append(groups, g.Cyclic)
	}
	var out []report.Wave
	for n, names := range groups {
		w := report.Wave{Number: n + 1, VNFs: names, Cycle: len(g.Cyclic) > 0 && n == len(groups)-1}
		touched := map[int]bool{}
		for _, vn := range names {
			for fi := range vnfFindings[vn] {
				touched[fi] = true
			}
		}
		idxs := make([]int, 0, len(touched))
		for fi := range touched {
			idxs = append(idxs, fi)
		}
		sort.Ints(idxs)
		for _, fi := range idxs {
			w.Findings = append(w.Findings, fs[fi].ID)
			if fs[fi].Severity == report.Blocked {
				w.Blocked++
			} else {
				w.Review++
			}
		}
		w.RiskScore = RiskScore(w.Blocked, w.Review)
		switch {
		case w.Blocked > 0 || w.Cycle:
			w.Risk = "high"
		case w.Review > 0:
			w.Risk = "medium"
		default:
			w.Risk = "low"
		}
		out = append(out, w)
	}
	return out
}

func hostViews(inv *inventory.Inventory, fs []report.Finding, hostFindings map[string]map[int]bool, ix *entityIndex) []report.HostView {
	out := make([]report.HostView, 0, len(inv.Hosts))
	for _, h := range inv.Hosts {
		hv := report.HostView{Name: h.Name, Site: h.Site, Platform: h.Platform, Worst: report.Ready, VNFs: ix.vnfsByHost[h.Name]}
		idxs := make([]int, 0, len(hostFindings[h.Name]))
		for fi := range hostFindings[h.Name] {
			idxs = append(idxs, fi)
		}
		sort.Ints(idxs)
		for _, fi := range idxs {
			f := fs[fi]
			if f.Severity == report.Blocked {
				hv.Blocked = append(hv.Blocked, f.ID)
				hv.Worst = report.Blocked
			} else {
				hv.Review = append(hv.Review, f.ID)
				if hv.Worst != report.Blocked {
					hv.Worst = report.Review
				}
			}
		}
		out = append(out, hv)
	}
	return out
}

func executive(inv *inventory.Inventory, r *report.Report) *report.Executive {
	e := &report.Executive{Score: r.Score, Worst: r.Worst(), Hosts: len(inv.Hosts), VNFs: len(inv.VNFs), Waves: len(r.Waves)}
	var blockers []report.TopFinding
	for _, f := range r.Findings {
		if f.Severity == report.Blocked {
			blockers = append(blockers, report.TopFinding{ID: f.ID, Severity: f.Severity, Title: f.Title, Affected: len(f.Affected)})
		}
	}
	sort.SliceStable(blockers, func(i, j int) bool { return blockers[i].Affected > blockers[j].Affected })
	if len(blockers) > 5 {
		blockers = blockers[:5]
	}
	e.TopBlockers = blockers

	blockedHosts := 0
	for _, h := range r.Hosts {
		if h.Worst == report.Blocked {
			blockedHosts++
		}
	}
	if blockedHosts > 0 {
		e.HeadlineRisks = append(e.HeadlineRisks, fmt.Sprintf("%d of %d host(s) have at least one blocker", blockedHosts, len(inv.Hosts)))
	}
	highWaves := 0
	for _, w := range r.Waves {
		if w.Risk == "high" {
			highWaves++
		}
	}
	if highWaves > 0 {
		e.HeadlineRisks = append(e.HeadlineRisks, fmt.Sprintf("%d of %d migration wave(s) are high risk", highWaves, len(r.Waves)))
	}
	for _, w := range r.Waves {
		if w.Cycle {
			e.HeadlineRisks = append(e.HeadlineRisks, fmt.Sprintf("%d VNF(s) are in a dependency cycle and need manual ordering", len(w.VNFs)))
		}
	}
	over := 0
	for _, c := range r.Capacity {
		if (c.PinnableCPUs != nil && c.DedicatedVCPUs > *c.PinnableCPUs) || (c.MemoryHeadroomPct != nil && *c.MemoryHeadroomPct < 0) || (c.HugepageMB != nil && c.HugepageDemandMB > *c.HugepageMB) {
			over++
		}
	}
	if over > 0 {
		e.HeadlineRisks = append(e.HeadlineRisks, fmt.Sprintf("%d host(s) are over capacity for the VNFs placed on them", over))
	}
	notReported := 0
	for _, f := range r.Findings {
		if f.Severity == report.Review && strings.Contains(f.Description, "not reported") {
			notReported++
		}
	}
	if notReported > 0 {
		e.HeadlineRisks = append(e.HeadlineRisks, fmt.Sprintf("%d finding(s) are Review partly because data is not reported; collecting it may raise the score", notReported))
	}
	return e
}
