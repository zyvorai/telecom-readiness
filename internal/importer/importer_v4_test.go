package importer

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

func findVNF(t *testing.T, inv *inventory.Inventory, name string) inventory.VNF {
	t.Helper()
	for _, v := range inv.VNFs {
		if v.Name == name {
			return v
		}
	}
	t.Fatalf("VNF %s not found in %+v", name, inv.VNFs)
	return inventory.VNF{}
}

func findHost(t *testing.T, inv *inventory.Inventory, name string) inventory.Host {
	t.Helper()
	for _, h := range inv.Hosts {
		if h.Name == name {
			return h
		}
	}
	t.Fatalf("host %s not found", name)
	return inventory.Host{}
}

func eqInt(t *testing.T, what string, p *int, want int) {
	t.Helper()
	if p == nil || *p != want {
		t.Errorf("%s = %v, want %d", what, p, want)
	}
}

func eqBool(t *testing.T, what string, p *bool, want bool) {
	t.Helper()
	if p == nil || *p != want {
		t.Errorf("%s = %v, want %v", what, p, want)
	}
}

func rvFiles(t *testing.T, tabs ...string) []RVToolsFile {
	var fs []RVToolsFile
	for _, tab := range tabs {
		p := filepath.Join("..", "..", "examples", "rvtools", "RVTools_tab"+tab+".csv")
		fs = append(fs, RVToolsFile{Name: p, Data: read(t, p)})
	}
	return fs
}

func mustValid(t *testing.T, inv *inventory.Inventory) {
	t.Helper()
	inv.ApplyKernelCmdline()
	if err := inv.Validate(); err != nil {
		t.Fatalf("imported inventory invalid: %v", err)
	}
}

func TestRVTools(t *testing.T) {
	inv, warns, err := RVTools("lab", rvFiles(t, "vInfo", "vHost", "vNetwork", "vTools", "vCPU"))
	if err != nil {
		t.Fatal(err)
	}
	mustValid(t, inv)
	if len(inv.Hosts) != 2 || len(inv.VNFs) != 3 {
		t.Fatalf("hosts=%d vnfs=%d", len(inv.Hosts), len(inv.VNFs))
	}
	h := findHost(t, inv, "esx-core-01.lab.local")
	eqInt(t, "sockets", h.CPU.Sockets, 2)
	eqInt(t, "cores", h.CPU.Cores, 64)
	eqInt(t, "logical", h.LogicalCPUs, 128)
	eqInt(t, "memory", h.MemoryMB, 524288)
	eqBool(t, "smt", h.SMTEnabled, true)
	if h.Site != "dc-east" || h.Platform != "VMware ESXi" || !strings.Contains(h.CPU.Model, "6338N") {
		t.Errorf("host = %+v", h)
	}
	eqInt(t, "logical (HT off)", findHost(t, inv, "esx-core-02.lab.local").LogicalCPUs, 64)

	sgw := findVNF(t, inv, "vepc-sgw-01")
	eqInt(t, "vcpus", sgw.VCPUs, 8)
	eqInt(t, "memory", sgw.MemoryMB, 16384)
	eqBool(t, "secure boot", sgw.SecureBoot, true)
	if sgw.Host != "esx-core-01.lab.local" || sgw.GuestOS != "Red Hat Enterprise Linux 9.2 (64-bit)" {
		t.Errorf("sgw = %+v", sgw)
	}
	if len(sgw.Interfaces) != 2 || sgw.Interfaces[0].Type != "vmxnet3" || sgw.Interfaces[1].Type != "sriov-vf" || sgw.DriverModel != "vmxnet3" {
		t.Errorf("sgw interfaces = %+v, driver %q", sgw.Interfaces, sgw.DriverModel)
	}
	if sgw.GuestAgent != "vmware-tools" || !*sgw.GuestAgentRunning {
		t.Errorf("sgw agent = %q", sgw.GuestAgent)
	}
	pgw := findVNF(t, inv, "vepc-pgw-01")
	eqBool(t, "bios secure boot", pgw.SecureBoot, false)
	eqBool(t, "tools not running", pgw.GuestAgentRunning, false)
	if pgw.GuestOS != "Red Hat Enterprise Linux 8 (64-bit)" {
		t.Errorf("pgw guest OS fallback = %q", pgw.GuestOS)
	}
	cscf := findVNF(t, inv, "vims-cscf-01")
	eqBool(t, "efi without secure boot", cscf.SecureBoot, false)
	if cscf.GuestAgent != "none" || cscf.DriverModel != "e1000" {
		t.Errorf("cscf = %+v", cscf)
	}
	if !strings.Contains(strings.Join(warns, "\n"), "skipped 1 template(s): rhel9-golden") {
		t.Errorf("warnings = %v", warns)
	}
	// Nothing the export does not contain is invented.
	if h.NUMANodes != nil || h.Isolcpus != nil || len(h.NICs) != 0 || sgw.NUMANode != nil || sgw.CPUPolicy != "" {
		t.Error("RVTools import invented fields")
	}
}

func TestRVToolsDetectionAndErrors(t *testing.T) {
	if _, _, err := RVTools("x", nil); err == nil {
		t.Error("no files accepted")
	}
	_, _, err := RVTools("x", []RVToolsFile{{Name: "foo.csv", Data: []byte("a,b\n1,2\n")}})
	if err == nil || !strings.Contains(err.Error(), "not a recognised RVTools tab") {
		t.Errorf("err = %v", err)
	}
	_, _, err = RVTools("x", rvFiles(t, "vNetwork"))
	if err == nil || !strings.Contains(err.Error(), "vInfo or vHost") {
		t.Errorf("err = %v", err)
	}
	_, _, err = RVTools("x", append(rvFiles(t, "vInfo"), rvFiles(t, "vInfo")...))
	if err == nil || !strings.Contains(err.Error(), "second vInfo") {
		t.Errorf("err = %v", err)
	}
	// Sheet detected by file name when headers are ambiguous.
	tb, _ := readCSV([]byte("VM,CPUs\nx,2\n"))
	if got := DetectRVToolsSheet(tb, "export_vCPU.csv"); got != SheetVCPU {
		t.Errorf("detect by name = %q", got)
	}
	// vHost only, semicolon separated, BOM.
	inv, _, err := RVTools("x", []RVToolsFile{{Name: "h.csv", Data: append([]byte("\xef\xbb\xbf"), read(t, "../../examples/rvtools/RVTools_tabvHost.csv")...)}})
	if err != nil || len(inv.Hosts) != 2 {
		t.Fatalf("vHost only: %v", err)
	}
	// VMs missing from vInfo are skipped with a warning.
	_, warns, err := RVTools("x", []RVToolsFile{
		{Name: "i.csv", Data: []byte("VM,CPUs,Memory,Host\na,2,1024,h\n")},
		{Name: "n.csv", Data: []byte("VM,Adapter,Network\nb,VMXNET3,x\n")},
	})
	if err != nil || !strings.Contains(strings.Join(warns, " "), `VM "b" not in vInfo`) {
		t.Errorf("err=%v warns=%v", err, warns)
	}
}

func TestKubeVirt(t *testing.T) {
	inv, warns, err := KubeVirt("ran", [][]byte{read(t, "../../examples/kubevirt/vms.yaml"), read(t, "../../examples/kubevirt/nodes.json")})
	if err != nil {
		t.Fatal(err)
	}
	mustValid(t, inv)
	if len(warns) != 0 {
		t.Errorf("warnings = %v", warns)
	}
	if len(inv.VNFs) != 2 || len(inv.Hosts) != 1 {
		t.Fatalf("vnfs=%d hosts=%d", len(inv.VNFs), len(inv.Hosts))
	}
	du := findVNF(t, inv, "vdu-01")
	eqInt(t, "vcpus", du.VCPUs, 8)
	eqInt(t, "memory", du.MemoryMB, 16384)
	eqBool(t, "secure boot default", du.SecureBoot, true)
	eqBool(t, "tpm", du.TPM, true)
	eqBool(t, "agent", du.GuestAgentRunning, true)
	if du.CPUPolicy != "dedicated" || du.MemPageSize != "1G" || du.Host != "worker-ran-01" || du.GuestAgent != "qemu-guest-agent" ||
		du.GuestOS != "Red Hat Enterprise Linux 9.2 (Plow)" || du.DriverModel != "virtio" {
		t.Errorf("vdu = %+v", du)
	}
	if len(du.Interfaces) != 2 || du.Interfaces[1].Type != "sriov-vf" || du.Interfaces[0].Type != "virtio" {
		t.Errorf("interfaces = %+v", du.Interfaces)
	}
	cu := findVNF(t, inv, "vcu-01")
	eqInt(t, "vcpus from requests", cu.VCPUs, 4)
	eqInt(t, "memory from requests", cu.MemoryMB, 8192)
	eqBool(t, "bios", cu.SecureBoot, false)
	eqBool(t, "no tpm", cu.TPM, false)
	if cu.CPUPolicy != "shared" || cu.Host != "" || cu.GuestAgent != "" || cu.DriverModel != "e1000" {
		t.Errorf("vcu = %+v", cu)
	}
	n := inv.Hosts[0]
	eqInt(t, "node cpu", n.LogicalCPUs, 64)
	eqInt(t, "node mem", n.MemoryMB, 257560)
	eqInt(t, "1G pages", n.Hugepages.Count1G, 32)
	eqInt(t, "2M pages", n.Hugepages.Count2M, 0)
	if n.Site != "edge-a" || !strings.Contains(n.KernelVersion, "rt14") {
		t.Errorf("node = %+v", n)
	}
}

func TestKubeVirtVariants(t *testing.T) {
	multi := []byte(`---
kind: VirtualMachineInstance
metadata: {name: a, namespace: x}
spec: {domain: {cpu: {cores: 2}, devices: {}}}
---
kind: VirtualMachineInstance
metadata: {name: a, namespace: y}
spec: {domain: {cpu: {cores: 4}, firmware: {bootloader: {efi: {secureBoot: false}}}}}
---
kind: Pod
metadata: {name: ignored}
`)
	inv, warns, err := KubeVirt("x", [][]byte{multi})
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.VNFs) != 2 || inv.VNFs[1].Name != "a.y" || len(warns) != 1 {
		t.Fatalf("vnfs=%+v warns=%v", inv.VNFs, warns)
	}
	eqBool(t, "efi secureBoot false", inv.VNFs[1].SecureBoot, false)
	if _, _, err := KubeVirt("x", [][]byte{[]byte("kind: Pod\nmetadata: {name: p}\n")}); err == nil {
		t.Error("no VMs accepted")
	}
	if _, _, err := KubeVirt("x", [][]byte{[]byte("{bad")}); err == nil {
		t.Error("bad YAML accepted")
	}
	for q, want := range map[string]int{"16Gi": 16384, "512Mi": 512, "1G": 953, "2097152Ki": 2048, "1073741824": 1024} {
		if got, ok := quantityMiB(q); !ok || got != want {
			t.Errorf("quantityMiB(%q) = %d, want %d", q, got, want)
		}
	}
	if n, ok := cpuCount("63500m"); !ok || n != 63 {
		t.Errorf("cpuCount = %d", n)
	}
}

func TestAnsible(t *testing.T) {
	files := []AnsibleFile{
		{Name: "examples/ansible/facts/kvm-edge-01.json", Data: read(t, "../../examples/ansible/facts/kvm-edge-01.json")},
		{Name: "adhoc-output.txt", Data: read(t, "../../examples/ansible/facts/adhoc-output.txt")},
	}
	inv, warns, err := Ansible("lab", files)
	if err != nil {
		t.Fatal(err)
	}
	mustValid(t, inv)
	if len(inv.Hosts) != 2 {
		t.Fatalf("hosts = %d", len(inv.Hosts))
	}
	h := findHost(t, inv, "kvm-edge-01")
	eqInt(t, "sockets", h.CPU.Sockets, 2)
	eqInt(t, "cores", h.CPU.Cores, 64)
	eqInt(t, "logical", h.LogicalCPUs, 128)
	eqInt(t, "memory", h.MemoryMB, 515703)
	eqBool(t, "smt", h.SMTEnabled, true)
	eqBool(t, "iommu from cmdline", h.IOMMUEnabled, true)
	eqInt(t, "1G pages from cmdline", h.Hugepages.Count1G, 64)
	eqInt(t, "cstate", h.MaxCState, 1)
	if h.Isolcpus == nil || *h.Isolcpus != "managed_irq,domain,4-63,68-127" || h.RCUNocbs == nil || h.Platform != "RedHat 9.2" {
		t.Errorf("host = %+v", h)
	}
	if !strings.Contains(h.CPU.Model, "6338N") {
		t.Errorf("model = %q", h.CPU.Model)
	}
	if len(h.NICs) != 3 || h.NICs[0].Name != "eno1" || h.NICs[1].Driver != "ice" {
		t.Fatalf("nics = %+v", h.NICs)
	}
	eqInt(t, "speed", h.NICs[1].SpeedGbps, 100)
	eqInt(t, "mtu", h.NICs[1].MTU, 9000)
	if h.NICs[0].SRIOVCapable != nil || h.NICs[0].DPDKSupported != nil || h.NUMANodes != nil {
		t.Error("Ansible import invented NIC capabilities or NUMA")
	}

	c := findHost(t, inv, "kvm-core-01")
	eqBool(t, "smt off", c.SMTEnabled, false)
	if c.Hugepages != nil {
		t.Errorf("ambiguous hugepages mapped: %+v", c.Hugepages)
	}
	if !strings.Contains(strings.Join(warns, " "), "pairing is lost") {
		t.Errorf("warnings = %v", warns)
	}
}

func TestAnsibleVariants(t *testing.T) {
	hv := []byte(`{"h1": {"ansible_facts": {"hostname": "ignored", "kernel": "6.1.0", "memtotal_mb": 1024}}, "h2": {"ansible_kernel": "5.15.0"}, "meta": {"x": 1}}`)
	inv, _, err := Ansible("x", []AnsibleFile{{Name: "hostvars.json", Data: hv}})
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Hosts) != 2 || inv.Hosts[0].Name != "h1" || inv.Hosts[0].KernelVersion != "6.1.0" || inv.Hosts[1].KernelVersion != "5.15.0" {
		t.Errorf("hosts = %+v", inv.Hosts)
	}
	for _, bad := range [][]byte{nil, []byte("[]"), []byte(`{"a": 1}`), []byte("h | SUCCESS => {bad")} {
		if _, _, err := Ansible("x", []AnsibleFile{{Name: "f", Data: bad}}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	dup := []byte(`{"ansible_facts": {"ansible_hostname": "same"}}`)
	_, warns, err := Ansible("x", []AnsibleFile{{Name: "a", Data: dup}, {Name: "b", Data: dup}})
	if err != nil || !strings.Contains(strings.Join(warns, " "), "duplicate host") {
		t.Errorf("err=%v warns=%v", err, warns)
	}
}

func TestHostCSV(t *testing.T) {
	inv, warns, err := HostCSV("edge", read(t, "../../examples/csv/hosts.csv"))
	if err != nil {
		t.Fatal(err)
	}
	mustValid(t, inv)
	if len(warns) != 0 || len(inv.Hosts) != 3 {
		t.Fatalf("hosts=%d warns=%v", len(inv.Hosts), warns)
	}
	e1 := inv.Hosts[0]
	eqInt(t, "cores", e1.CPU.Cores, 32)
	eqInt(t, "1G", e1.Hugepages.Count1G, 32)
	eqBool(t, "secure boot", e1.SecureBoot, true)
	if e1.TimeSync == nil || e1.TimeSync.PTPProfile != "G.8275.1" || *e1.RCUNocbs != "4-31" || e1.TPMVersion != "2.0" {
		t.Errorf("edge-01 = %+v", e1)
	}
	e2 := inv.Hosts[1]
	if e2.Isolcpus != nil || e2.Hugepages != nil || e2.TPMVersion != "none" {
		t.Errorf("empty cells must stay unreported: %+v", e2)
	}
	c1 := inv.Hosts[2]
	if c1.Isolcpus == nil || *c1.Isolcpus != "" || c1.LogicalCPUs != nil {
		t.Errorf("'none' must mean reported-as-off: %+v", c1)
	}
}

func TestHostCSVErrors(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"platform\nx\n", `missing required column "name"`},
		{"name,cpu_cores\nh1,lots\n", `line 2, column "cpu_cores": want a non-negative integer, got "lots"`},
		{"name,secure_boot\nh1,maybe\n", `line 2, column "secure_boot": want true/false`},
		{"name\nh1\nh1\n", `line 3, column "name": duplicate host "h1" (first on line 2)`},
		{"name,site\n,x\n", "host name is empty"},
		{"name\n", "no host rows"},
		{"", "file is empty"},
	} {
		_, _, err := HostCSV("x", []byte(tc.in))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: err = %v, want %q", tc.in, err, tc.want)
		}
	}
	inv, warns, err := HostCSV("x", []byte("Name;Logical CPUs;isolcpu\nh1;8;2-7\n"))
	if err != nil || *inv.Hosts[0].LogicalCPUs != 8 {
		t.Fatalf("err=%v", err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "did you mean isolcpus?") {
		t.Errorf("warns = %v", warns)
	}
	if len(HostCSVColumns()) != len(hostColumns) {
		t.Error("HostCSVColumns")
	}
}
