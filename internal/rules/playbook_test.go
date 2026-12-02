package rules

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

// The sample playbook must stay valid YAML and tag tasks only with real rule IDs.
func TestRemediationPlaybookTags(t *testing.T) {
	data, err := os.ReadFile("../../examples/ansible/remediate-host.yml")
	if err != nil {
		t.Fatal(err)
	}
	var plays []map[string]any
	if err := yaml.Unmarshal(data, &plays); err != nil {
		t.Fatalf("invalid YAML: %v", err)
	}
	if len(plays) == 0 {
		t.Fatal("no plays")
	}
	covered := map[string]bool{}
	for _, play := range plays {
		if play["hosts"] == nil || play["name"] == nil {
			t.Errorf("play without hosts/name: %v", play["name"])
		}
		for _, section := range []string{"tasks", "handlers"} {
			tasks, _ := play[section].([]any)
			for _, raw := range tasks {
				task, _ := raw.(map[string]any)
				tags, _ := task["tags"].([]any)
				if len(tags) == 0 {
					t.Errorf("%s %q has no rule tags", section, task["name"])
				}
				for _, tag := range tags {
					id, _ := tag.(string)
					if _, ok := Lookup(id); !ok {
						t.Errorf("%q: tag %q is not a rule ID", task["name"], id)
					}
					covered[id] = true
				}
			}
		}
	}
	for _, id := range []string{"latency-001", "latency-005", "latency-006", "ran-power-001", "timing-002", "guest-agent-001", "hw-sriov-003"} {
		if !covered[id] {
			t.Errorf("playbook does not cover %s", id)
		}
	}
}
