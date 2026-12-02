package report

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fs(sevs ...Severity) []Finding {
	var out []Finding
	for i, s := range sevs {
		out = append(out, Finding{ID: string(rune('a' + i)), Severity: s, Category: "cat-" + string(s)})
	}
	return out
}

func TestScore(t *testing.T) {
	tests := []struct {
		name string
		in   []Finding
		want int
	}{
		{"none", nil, 0},
		{"all ready", fs(Ready, Ready, Ready), 100},
		{"all review", fs(Review, Review), 50},
		{"one review of four", fs(Ready, Ready, Ready, Review), 88},
		{"blocked capped", fs(Ready, Ready, Ready, Ready, Ready, Ready, Ready, Ready, Ready, Blocked), BlockedCap},
		{"all blocked", fs(Blocked, Blocked), 0},
		{"blocked below cap", fs(Blocked, Review, Review), 33},
	}
	for _, tc := range tests {
		if got := Score(tc.in); got != tc.want {
			t.Errorf("%s: Score = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestBlockedPenalisedMoreThanReview(t *testing.T) {
	if Score(fs(Ready, Ready, Blocked)) >= Score(fs(Ready, Ready, Review)) {
		t.Error("a Blocked finding must cost more than a Review finding")
	}
}

func TestSummaryReflectsWorstStatus(t *testing.T) {
	if s := Summarize("x", fs(Ready, Review, Blocked)); !strings.Contains(s, "1 blocker") || !strings.Contains(s, "cat-Blocked") {
		t.Errorf("blocked summary: %q", s)
	}
	if s := Summarize("x", fs(Ready, Review)); !strings.Contains(s, "no blockers") || !strings.Contains(s, "cat-Review") {
		t.Errorf("review summary: %q", s)
	}
	if s := Summarize("x", fs(Ready)); !strings.Contains(s, "ready for Zyvor") {
		t.Errorf("ready summary: %q", s)
	}
}

func TestBuildAndWorst(t *testing.T) {
	r := Build("t", fs(Ready, Review, Blocked, Blocked))
	if r.Counts != (Counts{Ready: 1, Review: 1, Blocked: 2}) {
		t.Errorf("counts = %+v", r.Counts)
	}
	if r.Worst() != Blocked || Build("t", fs(Ready)).Worst() != Ready {
		t.Error("Worst wrong")
	}
}

func TestJSONShapeBackwardCompatible(t *testing.T) {
	data, err := JSON(Demo())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"target", "score", "findings", "summary"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing original key %q", k)
		}
	}
	f := m["findings"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "severity", "category", "title", "description", "remediation"} {
		if _, ok := f[k]; !ok {
			t.Errorf("finding missing original key %q", k)
		}
	}
	if _, ok := f["affected"]; ok {
		t.Error("empty affected must be omitted")
	}
}

func TestDemoUnchanged(t *testing.T) {
	d := Demo()
	if d.Target != "demo-telco-estate" || d.Score != 72 || len(d.Findings) != 6 {
		t.Fatalf("demo changed: %s %d %d", d.Target, d.Score, len(d.Findings))
	}
	want := []string{"hw-sriov-001:Review", "dpdk-001:Ready", "ebpf-001:Ready", "vnf-guest-001:Review", "latency-001:Blocked", "storage-001:Ready"}
	for i, f := range d.Findings {
		if got := f.ID + ":" + string(f.Severity); got != want[i] {
			t.Errorf("finding %d = %s, want %s", i, got, want[i])
		}
	}
	if d.Counts != (Counts{Ready: 3, Review: 2, Blocked: 1}) {
		t.Errorf("counts = %+v", d.Counts)
	}
}

func TestWriteText(t *testing.T) {
	var buf bytes.Buffer
	WriteText(&buf, Report{Target: "t", Score: 50, Summary: "s", Findings: []Finding{
		{ID: "x-1", Severity: Review, Title: "T", Description: "D", Remediation: "R", Affected: []string{"h1", "h2"}},
	}})
	out := buf.String()
	for _, want := range []string{"=== Telecom Readiness Report ===", "Target: t", "Score: 50/100", "[Review] x-1 — T", "→ R", "Affected: h1, h2"} {
		if !strings.Contains(out, want) {
			t.Errorf("text output missing %q:\n%s", want, out)
		}
	}
}

func TestWriteFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.json")
	if err := WriteFile(path, Demo()); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var r Report
	if err := json.Unmarshal(data, &r); err != nil || r.Score != 72 {
		t.Errorf("round trip failed: %v %d", err, r.Score)
	}
	if err := WriteFile(filepath.Join(t.TempDir(), "no-such-dir", "r.json"), Demo()); err == nil {
		t.Error("write errors must be returned")
	}
}
