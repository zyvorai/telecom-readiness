package inventory

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseCPUList(t *testing.T) {
	tests := []struct {
		in   string
		want []int
		err  bool
	}{
		{"0-3", []int{0, 1, 2, 3}, false},
		{"2,4-5, 9", []int{2, 4, 5, 9}, false},
		{"managed_irq,domain,4-5", []int{4, 5}, false},
		{"5-3", nil, true},
		{"x-1", nil, false}, // flag-like token skipped
		{"1-a", nil, true},
		{"", []int{}, false},
		{"3,3,2", []int{2, 3}, false},
	}
	for _, tc := range tests {
		got, err := ParseCPUList(tc.in)
		if (err != nil) != tc.err {
			t.Errorf("%q: err = %v", tc.in, err)
			continue
		}
		if !tc.err && tc.want != nil && !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestApplyKernelCmdline(t *testing.T) {
	h := Host{Name: "h", CPU: CPU{Model: "Intel Xeon"}, KernelCmdline: "BOOT_IMAGE=/vmlinuz root=/dev/sda intel_iommu=on iommu=pt " +
		"default_hugepagesz=1G hugepagesz=1G hugepages=32 hugepagesz=2M hugepages=1024 " +
		"isolcpus=managed_irq,domain,2-15 nohz_full=2-15 intel_idle.max_cstate=1 processor.max_cstate=3"}
	h.applyKernelCmdline()
	if h.Isolcpus == nil || *h.Isolcpus != "managed_irq,domain,2-15" || *h.NohzFull != "2-15" {
		t.Errorf("isolation not parsed: %v %v", h.Isolcpus, h.NohzFull)
	}
	if h.Hugepages == nil || *h.Hugepages.Count1G != 32 || *h.Hugepages.Count2M != 1024 {
		t.Errorf("hugepages not parsed: %+v", h.Hugepages)
	}
	if h.MaxCState == nil || *h.MaxCState != 1 {
		t.Errorf("max_cstate = %v", h.MaxCState)
	}
	if h.IOMMUEnabled == nil || !*h.IOMMUEnabled {
		t.Error("iommu should be on")
	}
}

func TestApplyKernelCmdlineExplicitWinsAndAbsenceIsUnknown(t *testing.T) {
	iso := "8-15"
	off := false
	h := Host{Name: "h", Isolcpus: &iso, IOMMUEnabled: &off, KernelCmdline: "isolcpus=2-3 intel_iommu=on quiet"}
	h.applyKernelCmdline()
	if *h.Isolcpus != "8-15" || *h.IOMMUEnabled {
		t.Error("explicit fields must win over kernel_cmdline")
	}
	if h.NohzFull != nil || h.Hugepages != nil || h.MaxCState != nil {
		t.Error("parameters absent from the cmdline must stay unreported")
	}

	g := Host{Name: "g", KernelCmdline: "quiet"}
	g.applyKernelCmdline()
	if g.IOMMUEnabled != nil {
		t.Error("Intel host without intel_iommu must stay unknown")
	}
	a := Host{Name: "a", CPU: CPU{Model: "AMD EPYC 7763"}, KernelCmdline: "quiet"}
	a.applyKernelCmdline()
	if a.IOMMUEnabled == nil || !*a.IOMMUEnabled {
		t.Error("AMD enables the IOMMU by default")
	}
	a2 := Host{Name: "a", CPU: CPU{Model: "AMD EPYC"}, KernelCmdline: "amd_iommu=off idle=poll"}
	a2.applyKernelCmdline()
	if *a2.IOMMUEnabled || *a2.MaxCState != 0 {
		t.Error("amd_iommu=off / idle=poll not honoured")
	}
}

func TestParseExtendedSchema(t *testing.T) {
	doc := `{
	  "estate": "e",
	  "sites": [{"name":"dc1"},{"name":"dc2","role":"dr"}],
	  "hosts": [{"name":"h1","site":"dc1","numa_nodes":2,"kernel_cmdline":"isolcpus=2-7",
	    "time_sync":{"protocol":"ptp","ptp_profile":"G.8275.1","synced":true},
	    "nics":[{"name":"n0","mtu":9000,"sriov_vfs_in_use":3,"numa_node":1}]}],
	  "vnfs": [{"name":"v","host":"h1","numa_node":1,"cpu_policy":"dedicated","pinned_cpus":"2-3",
	    "interfaces":[{"name":"eth0","type":"sriov-vf","host_nic":"n0","mtu":9000}],
	    "slices":["urllc"],"storage_backend":"s","dr_strategy":"active-standby","dr_site":"dc2"}],
	  "storage": [{"name":"s","type":"nvme","p99_latency_us":200,"replication":"async","replication_site":"dc2"}],
	  "latency_targets": [{"name":"t","max_latency_us":500}],
	  "slices": [{"name":"urllc","sst":2,"sd":"0000A1","latency_target":"t"}]
	}`
	inv, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if *inv.Hosts[0].Isolcpus != "2-7" {
		t.Error("Parse must apply kernel_cmdline")
	}
	if inv.VNFs[0].Interfaces[0].HostNIC != "n0" || *inv.Slices[0].SST != 2 || inv.Hosts[0].TimeSync.PTPProfile != "G.8275.1" {
		t.Error("extended fields not decoded")
	}
}

func TestParseExtendedErrors(t *testing.T) {
	base := func(extra string) string {
		return `{"hosts":[{"name":"h","numa_nodes":2,"nics":[{"name":"n"}]}],"storage":[{"name":"s"}]` + extra + `}`
	}
	tests := []struct{ name, doc, want string }{
		{"vnf unknown host", base(`,"vnfs":[{"name":"v","host":"zz"}]`), `unknown host "zz"`},
		{"vnf numa out of range", base(`,"vnfs":[{"name":"v","host":"h","numa_node":2}]`), "outside host"},
		{"bad pinned", base(`,"vnfs":[{"name":"v","pinned_cpus":"9-1"}]`), "pinned_cpus"},
		{"unknown slice", base(`,"vnfs":[{"name":"v","slices":["x"]}]`), `unknown slice "x"`},
		{"unknown backend", base(`,"vnfs":[{"name":"v","storage_backend":"q"}]`), `unknown storage backend "q"`},
		{"host_nic without host", base(`,"vnfs":[{"name":"v","interfaces":[{"name":"i","host_nic":"n"}]}]`), "has no host"},
		{"host_nic unknown", base(`,"vnfs":[{"name":"v","host":"h","interfaces":[{"name":"i","host_nic":"zz"}]}]`), `has no NIC "zz"`},
		{"dup interface", base(`,"vnfs":[{"name":"v","interfaces":[{"name":"i"},{"name":"i"}]}]`), "duplicate interface"},
		{"iface no name", base(`,"vnfs":[{"name":"v","interfaces":[{"type":"virtio"}]}]`), "name is required"},
		{"bad mtu", base(`,"vnfs":[{"name":"v","interfaces":[{"name":"i","mtu":10}]}]`), "mtu must be"},
		{"bad sst", base(`,"slices":[{"name":"s1","sst":0}]`), "sst must be 1-255"},
		{"slice unknown target", base(`,"slices":[{"name":"s1","latency_target":"nope"}]`), "unknown latency target"},
		{"dup slice", base(`,"slices":[{"name":"s1"},{"name":"s1"}]`), "duplicate slice"},
		{"unknown site", base(`,"sites":[{"name":"dc1"}],"vnfs":[{"name":"v","dr_site":"dc9"}]`), `unknown site "dc9"`},
		{"dup site", base(`,"sites":[{"name":"dc1"},{"name":"dc1"}]`), "duplicate site"},
		{"bad isolcpus", `{"hosts":[{"name":"h","isolcpus":"7-2"}]}`, "isolcpus"},
		{"nic bad mtu", `{"hosts":[{"name":"h","nics":[{"name":"n","mtu":70000}]}]}`, "mtu must be"},
		{"negative p99", base(`,"vnfs":[{"name":"v"}]`)[:0] + `{"storage":[{"name":"s","p99_latency_us":-1}]}`, "p99_latency_us"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
	// Sites are only enforced when declared.
	if _, err := Parse(strings.NewReader(base(`,"vnfs":[{"name":"v","dr_site":"anywhere"}]`))); err != nil {
		t.Errorf("dr_site without declared sites should be accepted: %v", err)
	}
}
