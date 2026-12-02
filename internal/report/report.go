// Package report holds the Finding/Report types, scoring and output rendering.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Severity is a finding's status.
type Severity string

const (
	Ready   Severity = "Ready"
	Review  Severity = "Review"
	Blocked Severity = "Blocked"
)

// Rank orders severities: higher is worse.
func (s Severity) Rank() int {
	switch s {
	case Blocked:
		return 2
	case Review:
		return 1
	}
	return 0
}

// Scoring parameters. See the README ("How scoring works").
const (
	ReadyWeight   = 100 // points a Ready finding contributes (out of 100)
	ReviewWeight  = 50  // points a Review finding contributes
	BlockedWeight = 0   // points a Blocked finding contributes
	// BlockedCap is the highest score an estate with any Blocked finding can get.
	BlockedCap = 69
)

// Finding is one assessment result.
type Finding struct {
	ID          string   `json:"id"`
	Severity    Severity `json:"severity"` // Ready, Review, Blocked
	Category    string   `json:"category"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Remediation string   `json:"remediation"`
	// Affected lists the hosts / VNFs / storage backends behind a non-Ready finding.
	Affected []string `json:"affected,omitempty"`
}

// Counts tallies findings by severity.
type Counts struct {
	Ready   int `json:"ready"`
	Review  int `json:"review"`
	Blocked int `json:"blocked"`
}

// Report is the full assessment output.
type Report struct {
	Target   string    `json:"target"`
	Score    int       `json:"score"`
	Findings []Finding `json:"findings"`
	Summary  string    `json:"summary"`
	Counts   Counts    `json:"counts"`

	// Estate-level views, present for inventory assessments (not --demo).
	Executive *Executive    `json:"executive,omitempty"`
	Waves     []Wave        `json:"waves,omitempty"`
	Hosts     []HostView    `json:"hosts,omitempty"`
	Capacity  []CapacityRow `json:"capacity,omitempty"`
}

// Count tallies findings by severity.
func Count(fs []Finding) Counts {
	var c Counts
	for _, f := range fs {
		switch f.Severity {
		case Blocked:
			c.Blocked++
		case Review:
			c.Review++
		default:
			c.Ready++
		}
	}
	return c
}

// Score computes the 0-100 readiness score:
// the mean of per-finding points (Ready 100, Review 50, Blocked 0), capped at
// BlockedCap when any finding is Blocked. No findings scores 0.
func Score(fs []Finding) int {
	if len(fs) == 0 {
		return 0
	}
	c := Count(fs)
	total := c.Ready*ReadyWeight + c.Review*ReviewWeight + c.Blocked*BlockedWeight
	score := (total + len(fs)/2) / len(fs) // rounded to nearest
	if c.Blocked > 0 && score > BlockedCap {
		score = BlockedCap
	}
	return score
}

// Summarize builds a one-sentence summary that reflects the worst status.
func Summarize(target string, fs []Finding) string {
	c := Count(fs)
	switch {
	case len(fs) == 0:
		return fmt.Sprintf("No findings were produced for %s.", target)
	case c.Blocked > 0:
		return fmt.Sprintf("%s has %d blocker(s) to resolve before migration (%s); %d more item(s) need review.",
			target, c.Blocked, categoriesAt(fs, Blocked), c.Review)
	case c.Review > 0:
		return fmt.Sprintf("%s has no blockers, but %d item(s) need review (%s) before migration.",
			target, c.Review, categoriesAt(fs, Review))
	}
	return fmt.Sprintf("%s is ready for Zyvor open infrastructure; no blockers or review items found.", target)
}

func categoriesAt(fs []Finding, sev Severity) string {
	seen := map[string]bool{}
	var cats []string
	for _, f := range fs {
		if f.Severity == sev && !seen[f.Category] {
			seen[f.Category] = true
			cats = append(cats, f.Category)
		}
	}
	return strings.Join(cats, ", ")
}

// Build assembles a Report from findings, computing score, counts and summary.
func Build(target string, fs []Finding) Report {
	return Report{
		Target:   target,
		Score:    Score(fs),
		Findings: fs,
		Summary:  Summarize(target, fs),
		Counts:   Count(fs),
	}
}

// Worst returns the most severe status among findings (Ready if none).
func (r Report) Worst() Severity {
	w := Ready
	for _, f := range r.Findings {
		if f.Severity.Rank() > w.Rank() {
			w = f.Severity
		}
	}
	return w
}

// WriteText renders the human-readable report.
func WriteText(w io.Writer, r Report) {
	fmt.Fprintf(w, "\n=== Telecom Readiness Report ===\n")
	fmt.Fprintf(w, "Target: %s\nScore: %d/100\nSummary: %s\n\n", r.Target, r.Score, r.Summary)
	writeTextExecutive(w, r)
	for _, f := range r.Findings {
		fmt.Fprintf(w, "[%s] %s — %s\n  %s\n  → %s\n", f.Severity, f.ID, f.Title, f.Description, f.Remediation)
		if len(f.Affected) > 0 {
			fmt.Fprintf(w, "  Affected: %s\n", strings.Join(f.Affected, ", "))
		}
		fmt.Fprintln(w)
	}
	writeTextDrilldown(w, r)
}

// JSON returns the report as indented JSON.
func JSON(r Report) ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

// WriteFile writes the report to path. The format follows the extension
// (see FormatForPath); JSON unless the file ends in .md, .html or .txt.
func WriteFile(path string, r Report) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("writing report: %w", err)
	}
	if err := Render(f, r, FormatForPath(path)); err != nil {
		f.Close()
		return fmt.Errorf("writing report: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("writing report: %w", err)
	}
	return nil
}
