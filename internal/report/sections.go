package report

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// opt formats an optional int ("?" when not reported).
func opt(p *int) string {
	if p == nil {
		return "?"
	}
	return fmt.Sprint(*p)
}

// optPct formats an optional percentage.
func optPct(p *int) string {
	if p == nil {
		return "?"
	}
	return fmt.Sprintf("%d%%", *p)
}

func waveLabel(wv Wave) string {
	l := fmt.Sprintf("Wave %d", wv.Number)
	if wv.Cycle {
		l += " (dependency cycle — order manually)"
	}
	return l
}

// writeTextExecutive prints the executive summary and migration waves.
func writeTextExecutive(w io.Writer, r Report) {
	e := r.Executive
	if e == nil {
		return
	}
	fmt.Fprintf(w, "Executive summary:\n  Hosts: %d  VNFs: %d  Migration waves: %d  Worst: %s\n", e.Hosts, e.VNFs, e.Waves, e.Worst)
	if len(e.TopBlockers) > 0 {
		fmt.Fprintln(w, "  Top blockers:")
		for _, t := range e.TopBlockers {
			fmt.Fprintf(w, "    - %s (%d affected): %s\n", t.ID, t.Affected, t.Title)
		}
	}
	if len(e.HeadlineRisks) > 0 {
		fmt.Fprintln(w, "  Risks:")
		for _, h := range e.HeadlineRisks {
			fmt.Fprintf(w, "    - %s\n", h)
		}
	}
	if len(r.Waves) > 0 {
		fmt.Fprintln(w, "\nMigration waves:")
		for _, wv := range r.Waves {
			fmt.Fprintf(w, "  %s [%s risk, %d/100]: %s\n", waveLabel(wv), wv.Risk, wv.RiskScore, strings.Join(wv.VNFs, ", "))
		}
	}
	fmt.Fprintln(w)
}

// writeTextDrilldown prints per-host drill-down and capacity.
func writeTextDrilldown(w io.Writer, r Report) {
	if len(r.Hosts) > 0 {
		fmt.Fprintln(w, "Host drill-down:")
		for _, h := range r.Hosts {
			fmt.Fprintf(w, "  %s", h.Name)
			if h.Site != "" {
				fmt.Fprintf(w, " (%s)", h.Site)
			}
			fmt.Fprintf(w, " — %s", h.Worst)
			if len(h.Blocked) > 0 {
				fmt.Fprintf(w, "; blocked: %s", strings.Join(h.Blocked, ", "))
			}
			if len(h.Review) > 0 {
				fmt.Fprintf(w, "; review: %s", strings.Join(h.Review, ", "))
			}
			if len(h.VNFs) > 0 {
				fmt.Fprintf(w, "; VNFs: %s", strings.Join(h.VNFs, ", "))
			}
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w)
	}
	if len(r.Capacity) > 0 {
		fmt.Fprintln(w, "Capacity headroom:")
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "  HOST\tDEDICATED/PINNABLE\tSHARED vCPU\tCPU HEADROOM\tVNF/HOST MEM MiB\tMEM HEADROOM\tHUGEPAGES DEMAND/POOL MiB")
		for _, c := range r.Capacity {
			fmt.Fprintf(tw, "  %s\t%d/%s\t%d\t%s\t%d/%s\t%s\t%d/%s\n", c.Host, c.DedicatedVCPUs, opt(c.PinnableCPUs), c.SharedVCPUs,
				optPct(c.CPUHeadroomPct), c.VNFMemoryMB, opt(c.MemoryMB), optPct(c.MemoryHeadroomPct), c.HugepageDemandMB, opt(c.HugepageMB))
		}
		tw.Flush()
		fmt.Fprintln(w)
	}
}

func writeMarkdownEstate(b *strings.Builder, r Report) {
	if e := r.Executive; e != nil {
		b.WriteString("## Executive summary\n\n")
		fmt.Fprintf(b, "- **Hosts:** %d, **VNFs:** %d, **migration waves:** %d, **worst status:** %s\n", e.Hosts, e.VNFs, e.Waves, md(string(e.Worst)))
		for _, h := range e.HeadlineRisks {
			fmt.Fprintf(b, "- %s\n", md(h))
		}
		if len(e.TopBlockers) > 0 {
			b.WriteString("\n**Top blockers**\n\n| ID | Affected | Title |\n| --- | --- | --- |\n")
			for _, t := range e.TopBlockers {
				fmt.Fprintf(b, "| %s | %d | %s |\n", md(t.ID), t.Affected, md(t.Title))
			}
		}
		b.WriteString("\n")
	}
	if len(r.Waves) > 0 {
		b.WriteString("## Migration waves\n\n| Wave | Risk | Score | Blocked | Review | VNFs |\n| --- | --- | --- | --- | --- | --- |\n")
		for _, wv := range r.Waves {
			fmt.Fprintf(b, "| %s | %s | %d | %d | %d | %s |\n", md(waveLabel(wv)), wv.Risk, wv.RiskScore, wv.Blocked, wv.Review, md(strings.Join(wv.VNFs, ", ")))
		}
		b.WriteString("\n")
	}
}

func writeMarkdownDrilldown(b *strings.Builder, r Report) {
	if len(r.Hosts) > 0 {
		b.WriteString("\n## Host drill-down\n\n| Host | Site | Status | Blocked | Review | VNFs |\n| --- | --- | --- | --- | --- | --- |\n")
		for _, h := range r.Hosts {
			fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s |\n", md(h.Name), md(h.Site), md(string(h.Worst)),
				md(strings.Join(h.Blocked, ", ")), md(strings.Join(h.Review, ", ")), md(strings.Join(h.VNFs, ", ")))
		}
	}
	if len(r.Capacity) > 0 {
		b.WriteString("\n## Capacity headroom\n\n| Host | Dedicated / pinnable vCPU | Shared vCPU | CPU headroom | VNF / host memory (MiB) | Memory headroom | Huge pages demand / pool (MiB) |\n| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, c := range r.Capacity {
			fmt.Fprintf(b, "| %s | %d / %s | %d | %s | %d / %s | %s | %d / %s |\n", md(c.Host), c.DedicatedVCPUs, opt(c.PinnableCPUs), c.SharedVCPUs,
				optPct(c.CPUHeadroomPct), c.VNFMemoryMB, opt(c.MemoryMB), optPct(c.MemoryHeadroomPct), c.HugepageDemandMB, opt(c.HugepageMB))
		}
	}
}
