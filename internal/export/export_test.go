package export

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

func TestBuild(t *testing.T) {
	inv := &inventory.Inventory{
		Hosts:          []inventory.Host{{Name: "h1"}},
		VNFs:           []inventory.VNF{{Name: "v1"}},
		Storage:        []inventory.Storage{{Name: "s1"}},
		Slices:         []inventory.Slice{{Name: "urllc"}},
		LatencyTargets: []inventory.LatencyTarget{{Name: "lt"}},
	}
	r := report.Build("estate", []report.Finding{
		{ID: "hw-sriov-002", Severity: report.Blocked, Category: "c", Title: "t", Affected: []string{"h1/n0", "h1"}},
		{ID: "vnf-guest-001", Severity: report.Review, Description: "v1: driver model not reported.", Affected: []string{"v1"}},
		{ID: "storage-001", Severity: report.Review, Affected: []string{"s1"}},
		{ID: "ebpf-001", Severity: report.Review, Affected: []string{"h1"}},
		{ID: "slice-002", Severity: report.Review, Affected: []string{"urllc", "mystery"}},
		{ID: "latency-004", Severity: report.Review, Description: "inventory: no latency targets declared."},
		{ID: "host-001", Severity: report.Ready},
	})
	d := Build(inv, r, Generator{"telecom-readiness", "v0.4.0"}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600)))
	if d.Format != Format || d.Version != "1.0" || d.Status != "proposed" || d.GeneratedAt != "2026-01-02T02:04:05Z" || d.Worst != report.Blocked {
		t.Errorf("header = %+v", d)
	}
	if len(d.Findings) != 6 {
		t.Fatalf("findings = %d", len(d.Findings))
	}
	if got := d.Findings[0].Targets; !reflect.DeepEqual(got, []Ref{{Kind: KindNIC, Host: "h1", Name: "n0"}, {Kind: KindHost, Name: "h1"}}) {
		t.Errorf("targets = %+v", got)
	}
	if f := d.Findings[1]; !f.MissingData || !reflect.DeepEqual(f.Tools, []string{ToolGuestKit, ToolScout}) {
		t.Errorf("guest finding = %+v", f)
	}
	if got := d.Findings[4].Targets; got[0].Kind != KindSlice || got[1].Kind != KindOther {
		t.Errorf("slice targets = %+v", got)
	}
	if !d.Findings[5].EstateWide {
		t.Error("estate-wide flag")
	}
	want := map[string][]string{
		ToolKairon: {"hw-sriov-002", "slice-002", "latency-004"}, ToolGuestKit: {"vnf-guest-001"},
		ToolScout: {"vnf-guest-001"}, ToolAtlas: {"storage-001"}, ToolNetra: {"ebpf-001"},
	}
	if !reflect.DeepEqual(d.Tools, want) {
		t.Errorf("tools = %v", d.Tools)
	}
	var h1 *TargetSummary
	for i := range d.Targets {
		if d.Targets[i].Kind == KindHost {
			h1 = &d.Targets[i]
		}
	}
	if h1 == nil || h1.Worst != report.Blocked || !reflect.DeepEqual(h1.Findings, []string{"hw-sriov-002", "ebpf-001"}) {
		t.Errorf("host summary = %+v", h1)
	}
	var buf bytes.Buffer
	if err := Write(&buf, d); err != nil {
		t.Fatal(err)
	}
	var round map[string]any
	if err := json.Unmarshal(buf.Bytes(), &round); err != nil || round["format"] != Format {
		t.Errorf("round trip: %v", err)
	}
}

func TestEmptyReportHasArrays(t *testing.T) {
	d := Build(nil, report.Build("x", []report.Finding{{ID: "a", Severity: report.Ready}}), Generator{}, time.Unix(0, 0))
	var buf bytes.Buffer
	Write(&buf, d)
	if !bytes.Contains(buf.Bytes(), []byte(`"findings": []`)) || !bytes.Contains(buf.Bytes(), []byte(`"targets": []`)) {
		t.Errorf("empty arrays must be [] not null: %s", buf.String())
	}
}
