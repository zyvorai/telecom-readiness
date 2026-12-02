package plan

import (
	"reflect"
	"strings"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

func ip(v int) *int       { return &v }
func sp(v string) *string { return &v }

func vnf(name string, deps ...string) inventory.VNF {
	return inventory.VNF{Name: name, DependsOn: deps}
}

func TestOrder(t *testing.T) {
	g := Order([]inventory.VNF{vnf("app", "db", "cache"), vnf("db"), vnf("cache", "db"), vnf("lb", "app"), vnf("x", "ghost")})
	want := [][]string{{"db", "x"}, {"cache"}, {"app"}, {"lb"}}
	if !reflect.DeepEqual(g.Waves, want) {
		t.Errorf("waves = %v, want %v", g.Waves, want)
	}
	if len(g.Cyclic) != 0 {
		t.Errorf("cyclic = %v", g.Cyclic)
	}
	if !reflect.DeepEqual(g.Unknown, map[string][]string{"x": {"ghost"}}) {
		t.Errorf("unknown = %v", g.Unknown)
	}
}

func TestOrderCycle(t *testing.T) {
	g := Order([]inventory.VNF{vnf("a", "b"), vnf("b", "a"), vnf("c", "a"), vnf("d"), vnf("self", "self")})
	if !reflect.DeepEqual(g.Waves, [][]string{{"d"}}) {
		t.Errorf("waves = %v", g.Waves)
	}
	if !reflect.DeepEqual(g.Cyclic, []string{"a", "b", "c", "self"}) {
		t.Errorf("cyclic = %v", g.Cyclic)
	}
}

func TestOrderDuplicateDependency(t *testing.T) {
	g := Order([]inventory.VNF{vnf("a", "b", "b"), vnf("b")})
	if !reflect.DeepEqual(g.Waves, [][]string{{"b"}, {"a"}}) || len(g.Cyclic) != 0 {
		t.Errorf("graph = %+v", g)
	}
}

func TestCapacity(t *testing.T) {
	inv := &inventory.Inventory{
		Hosts: []inventory.Host{
			{Name: "h1", LogicalCPUs: ip(64), Isolcpus: sp("8-63"), MemoryMB: ip(100000), Hugepages: &inventory.Hugepages{Count1G: ip(32), Count2M: ip(512)}},
			{Name: "h2"},
		},
		VNFs: []inventory.VNF{
			{Name: "a", Host: "h1", VCPUs: ip(8), MemoryMB: ip(16384), CPUPolicy: "dedicated", MemPageSize: "1G"},
			{Name: "b", Host: "h1", VCPUs: ip(4), MemoryMB: ip(4096)},
			{Name: "c", Host: "h1"},
			{Name: "d", Host: "h2", VCPUs: ip(2), MemoryMB: ip(2048)},
		},
	}
	rows := Capacity(inv)
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	r := rows[0]
	if *r.PinnableCPUs != 56 || r.DedicatedVCPUs != 8 || r.SharedVCPUs != 4 || r.VNFMemoryMB != 20480 ||
		*r.HugepageMB != 32*1024+1024 || r.HugepageDemandMB != 16384 || r.UnknownVNFs != 1 {
		t.Errorf("h1 row = %+v", r)
	}
	if *r.CPUHeadroomPct != 81 || *r.MemoryHeadroomPct != 79 {
		t.Errorf("headroom cpu=%d mem=%d", *r.CPUHeadroomPct, *r.MemoryHeadroomPct)
	}
	if r2 := rows[1]; r2.CPUHeadroomPct != nil || r2.MemoryHeadroomPct != nil || r2.PinnableCPUs != nil || r2.HugepageMB != nil {
		t.Errorf("h2 should have unknown headroom: %+v", r2)
	}
	if p := pct(-1, 3); *p != -34 {
		t.Errorf("pct(-1,3) = %d", *p)
	}
}

func TestPolicies(t *testing.T) {
	for _, p := range []string{"dedicated", "Static", "pinned"} {
		if !IsDedicated(p) {
			t.Errorf("IsDedicated(%q) false", p)
		}
	}
	if IsDedicated("shared") || IsDedicated("") {
		t.Error("shared/empty counted as dedicated")
	}
	for p, want := range map[string]bool{"1G": true, "2M": true, "large": true, "small": false, "": false, "any": false, "4K": false} {
		if UsesHugepages(p) != want {
			t.Errorf("UsesHugepages(%q) != %v", p, want)
		}
	}
}

func TestBuild(t *testing.T) {
	inv := &inventory.Inventory{
		Hosts: []inventory.Host{{Name: "h1", Site: "dc1"}, {Name: "h2"}},
		VNFs: []inventory.VNF{
			{Name: "db", Host: "h2", StorageBackend: "san"},
			{Name: "app", Host: "h1", DependsOn: []string{"db"}, Slices: []string{"s1"}},
			{Name: "c1", DependsOn: []string{"c2"}}, {Name: "c2", DependsOn: []string{"c1"}},
		},
	}
	r := report.Build("t", []report.Finding{
		{ID: "x-host", Severity: report.Blocked, Title: "host blocker", Affected: []string{"h1/nic0"}},
		{ID: "x-san", Severity: report.Review, Affected: []string{"san"}},
		{ID: "x-slice", Severity: report.Review, Affected: []string{"s1"}},
		{ID: "x-ok", Severity: report.Ready},
	})
	Build(inv, &r)
	if len(r.Waves) != 3 {
		t.Fatalf("waves = %+v", r.Waves)
	}
	w1, w2, w3 := r.Waves[0], r.Waves[1], r.Waves[2]
	if !reflect.DeepEqual(w1.VNFs, []string{"db"}) || w1.Review != 1 || w1.Blocked != 0 || w1.Risk != "medium" || w1.RiskScore != 5 {
		t.Errorf("wave 1 = %+v", w1)
	}
	if !reflect.DeepEqual(w2.VNFs, []string{"app"}) || w2.Blocked != 1 || w2.Review != 1 || w2.Risk != "high" || w2.RiskScore != 29 ||
		!reflect.DeepEqual(w2.Findings, []string{"x-host", "x-slice"}) {
		t.Errorf("wave 2 = %+v", w2)
	}
	if !w3.Cycle || w3.Risk != "high" || !reflect.DeepEqual(w3.VNFs, []string{"c1", "c2"}) {
		t.Errorf("wave 3 = %+v", w3)
	}
	if r.Hosts[0].Worst != report.Blocked || !reflect.DeepEqual(r.Hosts[0].Blocked, []string{"x-host"}) || r.Hosts[1].Worst != report.Ready {
		t.Errorf("hosts = %+v", r.Hosts)
	}
	e := r.Executive
	if e == nil || e.Waves != 3 || len(e.TopBlockers) != 1 || e.TopBlockers[0].ID != "x-host" {
		t.Fatalf("executive = %+v", e)
	}
	joined := strings.Join(e.HeadlineRisks, "|")
	for _, w := range []string{"1 of 2 host(s)", "2 of 3 migration wave(s) are high risk", "2 VNF(s) are in a dependency cycle"} {
		if !strings.Contains(joined, w) {
			t.Errorf("headline risks %q missing %q", joined, w)
		}
	}
}

func TestRiskScore(t *testing.T) {
	for _, tc := range []struct{ b, r, want int }{{0, 0, 0}, {0, 1, 5}, {1, 0, 25}, {2, 0, 44}, {5, 0, 76}, {0, 10, 40}, {50, 50, 100}} {
		if got := RiskScore(tc.b, tc.r); got != tc.want {
			t.Errorf("RiskScore(%d, %d) = %d, want %d", tc.b, tc.r, got, tc.want)
		}
	}
	prev := 0
	for b := 0; b < 20; b++ {
		if s := RiskScore(b, 3); s < prev || s > 100 {
			t.Fatalf("not monotonic/bounded at %d: %d", b, s)
		} else {
			prev = s
		}
	}
}
