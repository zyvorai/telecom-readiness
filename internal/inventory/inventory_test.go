package inventory

import (
	"strings"
	"testing"
)

func TestParseValid(t *testing.T) {
	const doc = `{
	  "estate": "e1",
	  "hosts": [{"name":"h1","cpu":{"model":"x","cores":8},"numa_nodes":2,
	    "hugepages":{"count_1g":4},"isolcpus":"2-7","kernel_version":"5.14.0",
	    "btf_present":true,"ebpf_capabilities":["bpf"],
	    "nics":[{"name":"n1","sriov_capable":true,"sriov_max_vfs":8,"sriov_vfs_created":2,"numa_node":1}]}],
	  "vnfs": [{"name":"v1","driver_model":"virtio","tpm":false,"depends_on":["v2"]},{"name":"v2"}],
	  "storage": [{"name":"s1","type":"nvme","multipath":true}],
	  "latency_targets": [{"name":"t","max_latency_us":500,"hosts":["h1"]}]
	}`
	inv, err := Parse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	h := inv.Hosts[0]
	if h.Name != "h1" || *h.CPU.Cores != 8 || *h.NUMANodes != 2 || *h.Hugepages.Count1G != 4 {
		t.Errorf("host not decoded: %+v", h)
	}
	if h.Hugepages.Count2M != nil {
		t.Error("count_2m should be nil (not reported)")
	}
	if h.Isolcpus == nil || *h.Isolcpus != "2-7" || h.NohzFull != nil {
		t.Error("isolcpus/nohz_full presence not preserved")
	}
	if got := *h.NICs[0].SRIOVVFsCreated; got != 2 {
		t.Errorf("vfs created = %d", got)
	}
	if inv.VNFs[0].TPM == nil || *inv.VNFs[0].TPM || inv.VNFs[1].TPM != nil {
		t.Error("TPM false vs not reported not preserved")
	}
	if *inv.LatencyTargets[0].MaxLatencyUs != 500 {
		t.Error("latency target not decoded")
	}
}

func TestParseIgnoresUnknownFields(t *testing.T) {
	doc := `{"estate":"e","future":{"a":1},"hosts":[{"name":"h","rack":"r12","nics":[{"name":"n","firmware":"1.2"}]}]}`
	if _, err := Parse(strings.NewReader(doc)); err != nil {
		t.Fatalf("unknown fields must not fail parsing: %v", err)
	}
}

func TestParseMissingFieldsAllowed(t *testing.T) {
	inv, err := Parse(strings.NewReader(`{"hosts":[{"name":"h"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	h := inv.Hosts[0]
	if h.NUMANodes != nil || h.Hugepages != nil || h.BTFPresent != nil || h.EBPFCapabilities != nil {
		t.Error("absent fields must stay nil so rules can report 'not reported'")
	}
}

func TestParseEmptyCapabilityListDistinctFromAbsent(t *testing.T) {
	inv, err := Parse(strings.NewReader(`{"hosts":[{"name":"h","ebpf_capabilities":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if inv.Hosts[0].EBPFCapabilities == nil {
		t.Error("[] must decode to a non-nil empty slice")
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, doc, want string
	}{
		{"empty", "", "empty"},
		{"whitespace", " \n ", "empty"},
		{"syntax", "{\n  \"hosts\": [\n    {\"name\": }\n  ]\n}", "line 3"},
		{"truncated", `{"hosts": [`, "unexpected end of input"},
		{"trailing data", `{"hosts":[{"name":"h"}]} {}`, "after the top-level object"},
		{"top-level array", `[1,2]`, "JSON object at the top level"},
		{"wrong type", `{"hosts":[{"name":"h","numa_nodes":"two"}]}`, "numa_nodes"},
		{"not json", `hello`, "invalid JSON"},
		{"nothing to assess", `{"estate":"x"}`, "nothing to assess"},
		{"future schema", `{"schema_version":99,"hosts":[{"name":"h"}]}`, "schema_version"},
		{"missing host name", `{"hosts":[{"cpu":{}}]}`, "hosts[0]: name is required"},
		{"duplicate host", `{"hosts":[{"name":"h"},{"name":"h"}]}`, "duplicate host name"},
		{"duplicate nic", `{"hosts":[{"name":"h","nics":[{"name":"n"},{"name":"n"}]}]}`, "duplicate NIC name"},
		{"duplicate vnf", `{"vnfs":[{"name":"v"},{"name":"v"}]}`, "duplicate VNF name"},
		{"negative cores", `{"hosts":[{"name":"h","cpu":{"cores":-1}}]}`, "cpu.cores must not be negative"},
		{"negative hugepages", `{"hosts":[{"name":"h","hugepages":{"count_1g":-4}}]}`, "count_1g must not be negative"},
		{"vfs exceed max", `{"hosts":[{"name":"h","nics":[{"name":"n","sriov_max_vfs":4,"sriov_vfs_created":8}]}]}`, "exceeds sriov_max_vfs"},
		{"numa node out of range", `{"hosts":[{"name":"h","numa_nodes":1,"nics":[{"name":"n","numa_node":3}]}]}`, "outside the host"},
		{"unknown target host", `{"hosts":[{"name":"h"}],"latency_targets":[{"name":"t","hosts":["zzz"]}]}`, `unknown host "zzz"`},
		{"zero latency", `{"hosts":[{"name":"h"}],"latency_targets":[{"name":"t","max_latency_us":0}]}`, "max_latency_us must be positive"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tc.doc))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestValidateReportsAllProblems(t *testing.T) {
	_, err := Parse(strings.NewReader(`{"hosts":[{"name":"h","numa_nodes":-1},{"name":"h"}]}`))
	if err == nil || !strings.Contains(err.Error(), "numa_nodes") || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("want both problems reported, got %v", err)
	}
}

func TestLoadSampleInventory(t *testing.T) {
	inv, err := Load("../../examples/inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Estate == "" || len(inv.Hosts) < 3 || len(inv.VNFs) == 0 || len(inv.Storage) == 0 {
		t.Errorf("sample inventory looks incomplete: %+v", inv.Estate)
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load("does-not-exist.json"); err == nil {
		t.Error("missing file must error")
	}
	if _, err := Load("inventory.go"); err == nil || !strings.Contains(err.Error(), "inventory.go") {
		t.Errorf("parse errors should name the file, got %v", err)
	}
}
