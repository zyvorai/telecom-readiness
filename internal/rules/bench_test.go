package rules

import (
	"fmt"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

// benchInventory builds an estate of nh hosts and nv VNFs with dependency
// chains, slices and storage, shaped like the good inventory.
func benchInventory(nh, nv int) *inventory.Inventory {
	inv := goodInventory()
	inv.Hosts = inv.Hosts[:0]
	for k := 0; k < nh; k++ {
		h := goodHost(fmt.Sprintf("h%d", k))
		h.Site = fmt.Sprintf("dc%d", k%3+1)
		inv.Hosts = append(inv.Hosts, h)
	}
	base := inv.VNFs[0]
	inv.VNFs = inv.VNFs[:0]
	for k := 0; k < nv; k++ {
		v := base
		v.Name = fmt.Sprintf("v%d", k)
		v.Host = fmt.Sprintf("h%d", k%nh)
		v.Interfaces = append([]inventory.Interface(nil), base.Interfaces...)
		if k%10 != 0 {
			v.DependsOn = []string{fmt.Sprintf("v%d", k-1)}
		}
		inv.VNFs = append(inv.VNFs, v)
	}
	inv.LatencyTargets[0].Hosts = nil
	return inv
}

func benchmarkEvaluate(b *testing.B, nh, nv int) {
	inv := benchInventory(nh, nv)
	b.ReportAllocs()
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		_ = Evaluate(inv)
	}
}

func BenchmarkEvaluate100x500(b *testing.B)    { benchmarkEvaluate(b, 100, 500) }
func BenchmarkEvaluate1000x5000(b *testing.B)  { benchmarkEvaluate(b, 1000, 5000) }
func BenchmarkEvaluate5000x20000(b *testing.B) { benchmarkEvaluate(b, 5000, 20000) }

func BenchmarkBuild1000x5000(b *testing.B) {
	inv := benchInventory(1000, 5000)
	b.ReportAllocs()
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		_ = Build(inv, "bench")
	}
}
