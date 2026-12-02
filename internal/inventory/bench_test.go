package inventory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
)

func benchDoc(b *testing.B, nh, nv int) []byte {
	b.Helper()
	one, two, mtu := 1, 2, 9000
	iso := "4-31"
	inv := Inventory{Estate: "bench"}
	for k := 0; k < nh; k++ {
		inv.Hosts = append(inv.Hosts, Host{Name: fmt.Sprintf("h%d", k), NUMANodes: &two, Isolcpus: &iso,
			KernelCmdline: "intel_iommu=on iommu=pt default_hugepagesz=1G hugepagesz=1G hugepages=64 isolcpus=4-31 nohz_full=4-31 rcu_nocbs=4-31",
			NICs:          []NIC{{Name: "n0", NUMANode: &one, MTU: &mtu}}})
	}
	for k := 0; k < nv; k++ {
		inv.VNFs = append(inv.VNFs, VNF{Name: fmt.Sprintf("v%d", k), Host: fmt.Sprintf("h%d", k%nh), PinnedCPUs: "4-7",
			Interfaces: []Interface{{Name: "i0", HostNIC: "n0"}}, DependsOn: []string{fmt.Sprintf("v%d", (k+1)%nv)}})
	}
	data, err := json.Marshal(inv)
	if err != nil {
		b.Fatal(err)
	}
	return data
}

func BenchmarkParse1000x5000(b *testing.B) {
	data := benchDoc(b, 1000, 5000)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		if _, err := Parse(bytes.NewReader(data)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUnknownFields1000x5000(b *testing.B) {
	data := benchDoc(b, 1000, 5000)
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		UnknownFields(data)
	}
}
