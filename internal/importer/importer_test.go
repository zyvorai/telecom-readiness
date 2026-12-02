package importer

import (
	"os"
	"strings"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestOpenStackServerList(t *testing.T) {
	inv, warnings, err := OpenStack("east", read(t, "../../examples/openstack/server-list.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings: %v", warnings)
	}
	if inv.Estate != "east" || inv.SourcePlatform != "OpenStack" || len(inv.VNFs) != 2 || len(inv.Hosts) != 2 {
		t.Fatalf("unexpected inventory: %+v", inv)
	}
	v := inv.VNFs[0]
	if v.Name != "vepc-mme-1" || v.Host != "compute-01" || v.Image != "rhel-9.2-vepc" || v.Flavor != "vepc.large" {
		t.Errorf("server not mapped: %+v", v)
	}
	// Nothing the list output does not contain may be invented.
	if v.GuestOS != "" || v.DriverModel != "" || v.TPM != nil || v.NUMANode != nil || v.Interfaces != nil || v.CPUPolicy != "" {
		t.Errorf("invented fields: %+v", v)
	}
	if err := inv.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenStackServersDetailWithHypervisors(t *testing.T) {
	inv, _, err := OpenStack("east", read(t, "../../examples/openstack/servers-detail.json"), read(t, "../../examples/openstack/hypervisors.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Hosts) != 2 {
		t.Fatalf("hosts = %+v", inv.Hosts)
	}
	h := inv.Hosts[0]
	if h.Name != "compute-01" || h.Platform != "OpenStack Nova (QEMU)" || h.CPU.Model != "Intel Cascadelake-Server" || h.NUMANodes == nil || *h.NUMANodes != 2 {
		t.Errorf("hypervisor not mapped: %+v", h)
	}
	if h.CPU.Cores != nil || h.CPU.Sockets != nil {
		t.Error("cores/sockets are ambiguous in cpu_info and must not be mapped")
	}
	if inv.Hosts[1].NUMANodes != nil {
		t.Error("hypervisor without cpu_info must leave NUMA unreported")
	}
	v := inv.VNFs[0]
	if v.Name != "vupf-n3-1" || v.Host != "compute-01" || v.Flavor != "upf.numa.dedicated" || *v.VCPUs != 8 {
		t.Errorf("server: %+v", v)
	}
	if v.CPUPolicy != "dedicated" || v.CPUThreadPolicy != "isolate" || v.MemPageSize != "1G" || !*v.TPM || !*v.SecureBoot {
		t.Errorf("extra specs not mapped: %+v", v)
	}
	if inv.VNFs[1].TPM != nil || inv.VNFs[1].SecureBoot != nil || inv.VNFs[1].CPUPolicy != "shared" {
		t.Errorf("absent extra specs must stay unreported: %+v", inv.VNFs[1])
	}
	if err := inv.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenStackVariants(t *testing.T) {
	// server show objects with FQDN host matched to hypervisor short names.
	servers := `[{"name":"a","status":"ACTIVE","OS-EXT-SRV-ATTR:host":"cmp-1.example.net","flavor":"m1.small (1)","image":"cirros (abc)"},
	             {"name":"a","id":"2","status":"ACTIVE"},
	             {"name":"gone","status":"DELETED","OS-EXT-SRV-ATTR:host":"cmp-1"}]`
	hyp := `[{"Hypervisor Hostname":"cmp-1.example.net","Hypervisor Type":"QEMU","ID":1}]`
	inv, warnings, err := OpenStack("x", []byte(servers), []byte(hyp))
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Hosts) != 1 || inv.Hosts[0].Name != "cmp-1" || inv.VNFs[0].Host != "cmp-1" {
		t.Errorf("host matching failed: %+v / %+v", inv.Hosts, inv.VNFs)
	}
	if inv.VNFs[0].Flavor != "m1.small" || inv.VNFs[0].Image != "cirros" {
		t.Errorf("name (id) parsing failed: %+v", inv.VNFs[0])
	}
	if len(inv.VNFs) != 2 || inv.VNFs[1].Name != "a-2" {
		t.Errorf("duplicate / deleted handling: %+v", inv.VNFs)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "duplicate server name") || !strings.Contains(joined, "no compute host") {
		t.Errorf("warnings: %v", warnings)
	}

	// a single show object
	inv, _, err = OpenStack("x", []byte(`{"name":"solo","status":"ACTIVE"}`), nil)
	if err != nil || len(inv.VNFs) != 1 {
		t.Errorf("single object: %v", err)
	}
}

func TestOpenStackErrors(t *testing.T) {
	for name, tc := range map[string]struct{ servers, hyp, want string }{
		"bad json":     {`[`, "", "invalid JSON"},
		"wrong shape":  {`{"foo": 1}`, "", "expected a JSON array"},
		"empty":        {`[]`, "", "no servers"},
		"not object":   {`[1]`, "", "expected an object"},
		"no name":      {`[{"ID":"1"}]`, "", "no name"},
		"all deleted":  {`[{"name":"a","status":"DELETED"}]`, "", "nothing to import"},
		"bad hyp json": {`[{"name":"a"}]`, `{`, "hypervisors"},
	} {
		t.Run(name, func(t *testing.T) {
			var hyp []byte
			if tc.hyp != "" {
				hyp = []byte(tc.hyp)
			}
			_, _, err := OpenStack("x", []byte(tc.servers), hyp)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestVNFDYAML(t *testing.T) {
	vnfs, warnings, err := VNFD(read(t, "../../examples/vnfd/upf_vnfd.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings: %v", warnings)
	}
	if len(vnfs) != 2 {
		t.Fatalf("want 2 VDUs, got %d", len(vnfs))
	}
	dp := vnfs[0]
	if dp.Name != "acme_upf_vnfd/upf-dataplane" || dp.Type != "Acme vUPF" || dp.GuestOS != "Ubuntu 22.04" || dp.Image != "ubuntu-22.04-upf" {
		t.Errorf("vdu: %+v", dp)
	}
	if *dp.VCPUs != 8 || dp.CPUPolicy != "dedicated" || dp.MemPageSize != "large" {
		t.Errorf("compute: %+v", dp)
	}
	if len(dp.Interfaces) != 3 || dp.Interfaces[1].Type != "sriov-vf" || dp.Interfaces[0].Type != "virtio" || dp.DriverModel != "virtio" {
		t.Errorf("interfaces: %+v (%s)", dp.Interfaces, dp.DriverModel)
	}
	if dp.Host != "" || dp.NUMANode != nil || dp.TPM != nil {
		t.Error("descriptor has no placement or TPM data; must stay unreported")
	}
	cp := vnfs[1]
	if cp.CPUPolicy != "" || *cp.VCPUs != 2 {
		t.Errorf("controller: %+v", cp)
	}
	inv := &inventory.Inventory{VNFs: vnfs}
	if err := inv.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestVNFDJSON(t *testing.T) {
	vnfs, _, err := VNFD(read(t, "../../examples/vnfd/legacy_fw_vnfd.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(vnfs) != 1 || vnfs[0].Name != "legacy_fw_vnfd/fw" || vnfs[0].CPUPolicy != "shared" || vnfs[0].DriverModel != "e1000" || vnfs[0].GuestOS != "" {
		t.Errorf("%+v", vnfs)
	}
}

func TestVNFDVariantsAndErrors(t *testing.T) {
	ok := `{"nfv":{"vnfd":[{"id":"a","vdu":[{"id":"x","sw-image-desc":"missing","virtual-compute-desc":"nope","int-cpd":[{"id":"c"}]}]}]}}`
	vnfs, warnings, err := VNFD([]byte(ok))
	if err != nil || len(vnfs) != 1 || len(warnings) != 2 {
		t.Fatalf("nfv wrapper: %v %v %v", vnfs, warnings, err)
	}
	if vnfs[0].Interfaces[0].Type != "" || vnfs[0].DriverModel != "" {
		t.Error("interface without virtual-interface must stay unknown")
	}
	for name, tc := range map[string]struct{ doc, want string }{
		"bad yaml":   {"vnfd: [", "invalid YAML"},
		"scalar":     {"42", "mapping at the top level"},
		"legacy osm": {"vnfd:vnfd-catalog: {}", "pre-SOL006"},
		"no vnfd":    {"foo: bar", `no "vnfd"`},
		"no id":      {"vnfd: {vdu: [{id: x}]}", "missing id"},
		"no vdu":     {"vnfd: {id: a}", "no vdu"},
		"vdu no id":  {"vnfd: {id: a, vdu: [{name: x}]}", "vdu[0]: missing id"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := VNFD([]byte(tc.doc))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestDriverModelFor(t *testing.T) {
	for want, in := range map[string][]string{
		"":         {"virtio", ""},
		"virtio":   {"sriov-vf", "virtio"},
		"sriov-vf": {"sriov-vf", "pci-passthrough"},
		"rtl8139":  {"virtio", "rtl8139"},
	} {
		var ifs []inventory.Interface
		for _, t := range in {
			ifs = append(ifs, inventory.Interface{Name: "i", Type: t})
		}
		if got := driverModelFor(ifs); got != want {
			t.Errorf("%v = %q, want %q", in, got, want)
		}
	}
	if driverModelFor(nil) != "" {
		t.Error("nil")
	}
}
