// Package export produces the versioned integration document consumed by
// other Zyvor tools (GuestKit, Scout, Kairon, Netra, Atlas). The format is a
// proposal; see docs/integration.md.
package export

import (
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

// Format identifiers. Consumers must check Format and the major Version.
const (
	Format  = "zyvor.telecom-readiness.findings"
	Version = "1.0"
	Status  = "proposed"
)

// Target kinds.
const (
	KindHost          = "host"
	KindNIC           = "nic"
	KindVNF           = "vnf"
	KindStorage       = "storage"
	KindSlice         = "slice"
	KindLatencyTarget = "latency_target"
	KindOther         = "other"
)

// Document is the integration export.
type Document struct {
	Format      string              `json:"format"`
	Version     string              `json:"version"`
	Status      string              `json:"status"`
	Generator   Generator           `json:"generator"`
	GeneratedAt string              `json:"generated_at"` // RFC 3339, UTC
	Target      string              `json:"target"`
	Score       int                 `json:"score"`
	Worst       report.Severity     `json:"worst"`
	Counts      report.Counts       `json:"counts"`
	Findings    []Finding           `json:"findings"` // non-Ready findings only
	Targets     []TargetSummary     `json:"targets"`  // every entity with a non-Ready finding
	Waves       []report.Wave       `json:"waves,omitempty"`
	Tools       map[string][]string `json:"tools"` // tool -> finding IDs routed to it
}

// Generator identifies the producer.
type Generator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Ref names one affected entity.
type Ref struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Host string `json:"host,omitempty"` // for kind nic
}

// Finding is a non-Ready finding with typed targets and tool routing.
type Finding struct {
	ID          string          `json:"id"`
	Severity    report.Severity `json:"severity"`
	Category    string          `json:"category"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Remediation string          `json:"remediation"`
	Targets     []Ref           `json:"targets"`
	EstateWide  bool            `json:"estate_wide,omitempty"` // no specific entity
	MissingData bool            `json:"missing_data"`          // at least partly "not reported"
	Tools       []string        `json:"tools"`
}

// TargetSummary rolls findings up per entity.
type TargetSummary struct {
	Ref
	Worst    report.Severity `json:"worst"`
	Findings []string        `json:"findings"`
}

// Tool names.
const (
	ToolGuestKit = "guestkit" // guest conversion: drivers, agents, OS, vTPM/Secure Boot
	ToolScout    = "scout"    // discovery: fills "not reported" data
	ToolKairon   = "kairon"   // placement and host tuning
	ToolNetra    = "netra"    // eBPF observability
	ToolAtlas    = "atlas"    // storage and replication
)

// toolsFor routes a finding to the tools that act on it.
func toolsFor(f report.Finding, missing bool) []string {
	var tools []string
	id := f.ID
	switch {
	case strings.HasPrefix(id, "vnf-guest") || strings.HasPrefix(id, "vnf-os") || strings.HasPrefix(id, "vnf-security") || strings.HasPrefix(id, "guest-agent"):
		tools = append(tools, ToolGuestKit)
	case strings.HasPrefix(id, "ebpf-"):
		tools = append(tools, ToolNetra)
	case strings.HasPrefix(id, "storage-") || strings.HasPrefix(id, "dr-"):
		tools = append(tools, ToolAtlas)
	case id == "host-001":
	default:
		tools = append(tools, ToolKairon)
	}
	if missing || id == "host-001" {
		tools = append(tools, ToolScout)
	}
	return tools
}

// Build converts a report into the integration document. now is used for
// GeneratedAt (pass a fixed time for reproducible output).
func Build(inv *inventory.Inventory, r report.Report, gen Generator, now time.Time) Document {
	kinds := map[string]string{}
	add := func(name, kind string) {
		if _, ok := kinds[name]; !ok && name != "" {
			kinds[name] = kind
		}
	}
	hosts := map[string]bool{}
	if inv != nil {
		for _, h := range inv.Hosts {
			add(h.Name, KindHost)
			hosts[h.Name] = true
		}
		for _, v := range inv.VNFs {
			add(v.Name, KindVNF)
		}
		for _, s := range inv.Storage {
			add(s.Name, KindStorage)
		}
		for _, s := range inv.Slices {
			add(s.Name, KindSlice)
		}
		for _, t := range inv.LatencyTargets {
			add(t.Name, KindLatencyTarget)
		}
	}
	ref := func(a string) Ref {
		if k, ok := kinds[a]; ok {
			return Ref{Kind: k, Name: a}
		}
		if i := strings.IndexByte(a, '/'); i > 0 && hosts[a[:i]] {
			return Ref{Kind: KindNIC, Host: a[:i], Name: a[i+1:]}
		}
		return Ref{Kind: KindOther, Name: a}
	}
	d := Document{
		Format: Format, Version: Version, Status: Status, Generator: gen,
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Target:      r.Target, Score: r.Score, Worst: r.Worst(), Counts: r.Counts,
		Findings: []Finding{}, Targets: []TargetSummary{}, Waves: r.Waves, Tools: map[string][]string{},
	}
	byKey := map[string]int{}
	for _, f := range r.Findings {
		if f.Severity == report.Ready {
			continue
		}
		missing := strings.Contains(f.Description, "not reported")
		ef := Finding{ID: f.ID, Severity: f.Severity, Category: f.Category, Title: f.Title, Description: f.Description,
			Remediation: f.Remediation, Targets: []Ref{}, MissingData: missing, Tools: toolsFor(f, missing)}
		for _, a := range f.Affected {
			rf := ref(a)
			ef.Targets = append(ef.Targets, rf)
			key := rf.Kind + "\x00" + rf.Host + "\x00" + rf.Name
			i, ok := byKey[key]
			if !ok {
				i = len(d.Targets)
				byKey[key] = i
				d.Targets = append(d.Targets, TargetSummary{Ref: rf, Worst: report.Ready})
			}
			t := &d.Targets[i]
			t.Findings = append(t.Findings, f.ID)
			if f.Severity.Rank() > t.Worst.Rank() {
				t.Worst = f.Severity
			}
		}
		ef.EstateWide = len(f.Affected) == 0
		for _, tool := range ef.Tools {
			d.Tools[tool] = append(d.Tools[tool], f.ID)
		}
		d.Findings = append(d.Findings, ef)
	}
	return d
}

// Write encodes d as indented JSON.
func Write(w io.Writer, d Document) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(d)
}
