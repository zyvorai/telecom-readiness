package inventory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnknownFields(t *testing.T) {
	doc := `{"estate": "e", "estat": "typo", "x_owner": "ops",
	  "hosts": [{"name": "h1", "isolcpu": "2-7", "nics": [{"name": "n0", "sriov_vf_created": 4}], "time_sync": {"protocl": "ptp"}}],
	  "vnfs": [{"name": "v1", "x_ticket": "CHG1", "cpu_polcy": "dedicated", "interfaces": [{"name": "i", "mtuu": 9000}]}],
	  "storage": []}`
	got := UnknownFields([]byte(doc))
	want := []string{
		`top level: unknown field "estat" ignored (did you mean estate?)`,
		`hosts[0] (h1): unknown field "isolcpu" ignored (did you mean isolcpus?)`,
		`hosts[0] (h1).nics[0] (n0): unknown field "sriov_vf_created" ignored (did you mean sriov_vfs_created?)`,
		`hosts[0] (h1).time_sync: unknown field "protocl" ignored (did you mean protocol?)`,
		`vnfs[0] (v1): unknown field "cpu_polcy" ignored (did you mean cpu_policy?)`,
		`vnfs[0] (v1).interfaces[0] (i): unknown field "mtuu" ignored (did you mean mtu?)`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if UnknownFields([]byte("{bad")) != nil {
		t.Error("invalid JSON should give no warnings")
	}
}

func TestExampleInventoryHasNoUnknownFields(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "examples", "inventory.json"))
	if err != nil {
		t.Fatal(err)
	}
	if w := UnknownFields(data); len(w) != 0 {
		t.Errorf("examples/inventory.json: %v", w)
	}
}

func TestLoadWithWarnings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "inv.json")
	os.WriteFile(p, []byte(`{"estate": "e", "hosts": [{"name": "h", "numa_node": 2}], "vnfs": [], "storage": []}`), 0o644)
	inv, w, err := LoadWithWarnings(p)
	if err != nil || inv.Estate != "e" || len(w) != 1 || !strings.Contains(w[0], "did you mean numa_nodes?") {
		t.Errorf("inv=%v w=%v err=%v", inv, w, err)
	}
	os.WriteFile(p, []byte(`{"hosts": 1}`), 0o644)
	if _, _, err := LoadWithWarnings(p); err == nil || !strings.Contains(err.Error(), p) {
		t.Errorf("err = %v", err)
	}
}
