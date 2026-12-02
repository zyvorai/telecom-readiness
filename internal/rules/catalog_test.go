package rules

import (
	"bytes"
	"os"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

func TestCatalogMatchesRules(t *testing.T) {
	emitted := map[string]string{}
	for _, f := range Evaluate(goodInventory()) {
		emitted[f.ID] = f.Category
	}
	empty := Evaluate(&inventory.Inventory{})
	if len(empty) != len(emitted) {
		t.Errorf("empty inventory emits %d findings, good inventory %d", len(empty), len(emitted))
	}
	seen := map[string]bool{}
	for _, r := range catalog {
		if seen[r.ID] {
			t.Errorf("duplicate catalog entry %s", r.ID)
		}
		seen[r.ID] = true
		cat, ok := emitted[r.ID]
		if !ok {
			t.Errorf("catalog entry %s is not emitted by any rule", r.ID)
			continue
		}
		if cat != r.Category {
			t.Errorf("%s: catalog category %q, finding category %q", r.ID, r.Category, cat)
		}
		if r.Title == "" || r.Ready == "" || r.Review == "" || len(r.Inputs) == 0 || r.Example == "" {
			t.Errorf("%s: incomplete catalog entry", r.ID)
		}
	}
	for id := range emitted {
		if !seen[id] {
			t.Errorf("rule %s missing from the catalog", id)
		}
	}
	if _, ok := Lookup("LATENCY-005"); !ok {
		t.Error("Lookup is not case-insensitive")
	}
	if _, ok := Lookup("nope-001"); ok {
		t.Error("Lookup found a missing rule")
	}
}

// docs/rules.md must be regenerated when the catalog changes:
//
//	go run . rules docs > docs/rules.md
func TestRulesDocUpToDate(t *testing.T) {
	want, err := os.ReadFile("../../docs/rules.md")
	if err != nil {
		t.Fatalf("reading docs/rules.md: %v", err)
	}
	var got bytes.Buffer
	if err := WriteCatalogMarkdown(&got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Error("docs/rules.md is stale; run: go run . rules docs > docs/rules.md")
	}
}
