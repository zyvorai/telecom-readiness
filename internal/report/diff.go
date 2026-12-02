package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Change is one rule whose outcome differs between two reports.
type Change struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Old         Severity `json:"old,omitempty"` // "" when the rule is absent
	New         Severity `json:"new,omitempty"`
	AddedOn     []string `json:"added_affected,omitempty"`   // newly affected entities
	RemovedFrom []string `json:"removed_affected,omitempty"` // entities no longer affected
}

// Diff compares two reports rule by rule.
type Diff struct {
	OldTarget  string   `json:"old_target"`
	NewTarget  string   `json:"new_target"`
	OldScore   int      `json:"old_score"`
	NewScore   int      `json:"new_score"`
	ScoreDelta int      `json:"score_delta"`
	Regressed  []Change `json:"regressed"` // severity got worse (incl. new non-Ready rules)
	Improved   []Change `json:"improved"`  // severity got better (incl. resolved)
	Shifted    []Change `json:"shifted"`   // same severity, different affected entities
	Unchanged  int      `json:"unchanged"` // rules with identical outcome
}

// Regression reports whether new is worse than old: a lower score or any
// rule whose severity got worse.
func (d Diff) Regression() bool { return d.ScoreDelta < 0 || len(d.Regressed) > 0 }

func setDiff(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []string
	for _, x := range a {
		if !in[x] {
			out = append(out, x)
		}
	}
	return out
}

// Compare diffs two reports. Rules are matched by ID; order follows the new
// report, then rules only present in the old one.
func Compare(old, cur Report) Diff {
	d := Diff{OldTarget: old.Target, NewTarget: cur.Target, OldScore: old.Score, NewScore: cur.Score, ScoreDelta: cur.Score - old.Score,
		Regressed: []Change{}, Improved: []Change{}, Shifted: []Change{}}
	oldBy := map[string]Finding{}
	for _, f := range old.Findings {
		oldBy[f.ID] = f
	}
	seen := map[string]bool{}
	classify := func(c Change, oldRank, newRank int) {
		switch {
		case newRank > oldRank:
			d.Regressed = append(d.Regressed, c)
		case newRank < oldRank:
			d.Improved = append(d.Improved, c)
		case len(c.AddedOn) > 0 || len(c.RemovedFrom) > 0:
			d.Shifted = append(d.Shifted, c)
		default:
			d.Unchanged++
		}
	}
	for _, f := range cur.Findings {
		seen[f.ID] = true
		o, had := oldBy[f.ID]
		c := Change{ID: f.ID, Title: f.Title, New: f.Severity}
		oldRank := 0
		if had {
			c.Old = o.Severity
			oldRank = o.Severity.Rank()
			c.AddedOn = setDiff(f.Affected, o.Affected)
			c.RemovedFrom = setDiff(o.Affected, f.Affected)
		} else {
			c.AddedOn = f.Affected
		}
		classify(c, oldRank, f.Severity.Rank())
	}
	for _, o := range old.Findings {
		if seen[o.ID] {
			continue
		}
		classify(Change{ID: o.ID, Title: o.Title, Old: o.Severity, RemovedFrom: o.Affected}, o.Severity.Rank(), 0)
	}
	return d
}

func sevOrNone(s Severity) string {
	if s == "" {
		return "absent"
	}
	return string(s)
}

func writeChanges(w io.Writer, heading string, cs []Change) {
	if len(cs) == 0 {
		return
	}
	fmt.Fprintf(w, "%s (%d):\n", heading, len(cs))
	for _, c := range cs {
		fmt.Fprintf(w, "  %s  %s -> %s  %s\n", c.ID, sevOrNone(c.Old), sevOrNone(c.New), c.Title)
		if len(c.AddedOn) > 0 {
			fmt.Fprintf(w, "      + %s\n", strings.Join(c.AddedOn, ", "))
		}
		if len(c.RemovedFrom) > 0 {
			fmt.Fprintf(w, "      - %s\n", strings.Join(c.RemovedFrom, ", "))
		}
	}
	fmt.Fprintln(w)
}

// RenderDiff writes d as text, markdown or json.
func RenderDiff(w io.Writer, d Diff, format string) error {
	switch format {
	case FormatJSON:
		data, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", data)
		return err
	case FormatMarkdown:
		var b strings.Builder
		fmt.Fprintf(&b, "# Readiness diff: %s → %s\n\n**Score:** %d → %d (%+d)\n\n", md(d.OldTarget), md(d.NewTarget), d.OldScore, d.NewScore, d.ScoreDelta)
		for _, sec := range []struct {
			h  string
			cs []Change
		}{{"Regressed", d.Regressed}, {"Improved", d.Improved}, {"Affected entities changed", d.Shifted}} {
			if len(sec.cs) == 0 {
				continue
			}
			fmt.Fprintf(&b, "## %s\n\n| ID | Old | New | Title | Added | Removed |\n| --- | --- | --- | --- | --- | --- |\n", sec.h)
			for _, c := range sec.cs {
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", md(c.ID), sevOrNone(c.Old), sevOrNone(c.New), md(c.Title), md(strings.Join(c.AddedOn, ", ")), md(strings.Join(c.RemovedFrom, ", ")))
			}
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d rule(s) unchanged.\n", d.Unchanged)
		_, err := io.WriteString(w, b.String())
		return err
	case FormatText:
		fmt.Fprintf(w, "Readiness diff: %s -> %s\nScore: %d -> %d (%+d)\n\n", d.OldTarget, d.NewTarget, d.OldScore, d.NewScore, d.ScoreDelta)
		writeChanges(w, "Regressed", d.Regressed)
		writeChanges(w, "Improved", d.Improved)
		writeChanges(w, "Affected entities changed", d.Shifted)
		fmt.Fprintf(w, "%d rule(s) unchanged.\n", d.Unchanged)
		return nil
	}
	return fmt.Errorf("diff supports text, json or markdown, not %q", format)
}
