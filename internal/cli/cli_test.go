package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

const sample = "../../examples/inventory.json"

func run(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = Run(args, &o, &e)
	return code, o.String(), e.String()
}

func TestDemo(t *testing.T) {
	code, out, _ := run("scan", "--demo")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"Target: demo-telco-estate", "Score: 72/100", "[Blocked] latency-001", "[Ready] storage-001"} {
		if !strings.Contains(out, want) {
			t.Errorf("demo output missing %q", want)
		}
	}
}

func TestDemoWithOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.json")
	code, out, _ := run("scan", "--demo", "--out", path)
	if code != ExitOK || !strings.Contains(out, "Report written to "+path) {
		t.Fatalf("code %d out %q", code, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r report.Report
	if err := json.Unmarshal(data, &r); err != nil || r.Score != 72 {
		t.Errorf("bad report file: %v", err)
	}
}

func TestInventoryScan(t *testing.T) {
	code, out, errOut := run("scan", "--inventory", sample)
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"Target: metro-east-5g-core", "[Blocked] latency-001", "[Ready] host-001", "[Review] ebpf-001", "Affected:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if strings.Contains(out, "Inventory parser incomplete") {
		t.Error("placeholder finding still present")
	}
}

func TestJSONFormatIsPureJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.json")
	code, out, errOut := run("scan", "--inventory", sample, "--format", "json", "--out", path)
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var r report.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("stdout is not pure JSON: %v", err)
	}
	if r.Counts.Blocked == 0 || r.Counts.Ready == 0 || r.Counts.Review == 0 {
		t.Errorf("sample should exercise all severities: %+v", r.Counts)
	}
	if r.Counts.Ready+r.Counts.Review+r.Counts.Blocked != len(r.Findings) {
		t.Error("counts do not add up")
	}
	if !strings.Contains(errOut, "Report written to") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestFailOn(t *testing.T) {
	if code, _, _ := run("scan", "--inventory", sample, "--fail-on", "blocked"); code != ExitFailOn {
		t.Errorf("blocked sample with --fail-on blocked: exit %d", code)
	}
	if code, _, _ := run("scan", "--inventory", sample, "--fail-on", "review"); code != ExitFailOn {
		t.Errorf("exit %d", code)
	}
	if code, _, _ := run("scan", "--demo", "--fail-on", "blocked"); code != ExitFailOn {
		t.Errorf("demo has a blocked finding, exit %d", code)
	}

	dir := t.TempDir()
	reviewOnly := filepath.Join(dir, "i.json")
	os.WriteFile(reviewOnly, []byte(`{"estate":"x","hosts":[{"name":"h"}]}`), 0o644)
	if code, _, _ := run("scan", "--inventory", reviewOnly, "--fail-on", "blocked"); code != ExitOK {
		t.Errorf("review-only inventory must pass --fail-on blocked, exit %d", code)
	}
	if code, _, _ := run("scan", "--inventory", reviewOnly, "--fail-on", "review"); code != ExitFailOn {
		t.Errorf("exit %d", code)
	}
}

func TestInvalidInventoryExitsNonZero(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte("{\n \"hosts\": [oops]\n}"), 0o644)

	code, out, errOut := run("scan", "--inventory", bad)
	if code != ExitError {
		t.Errorf("exit = %d, want %d", code, ExitError)
	}
	if out != "" {
		t.Errorf("no report should be printed on error, got %q", out)
	}
	if !strings.Contains(errOut, "bad.json") || !strings.Contains(errOut, "line 2") {
		t.Errorf("stderr should name the file and line: %q", errOut)
	}

	if code, _, _ := run("scan", "--inventory", filepath.Join(dir, "missing.json")); code != ExitError {
		t.Errorf("missing file exit = %d", code)
	}
}

func TestOutWriteFailureIsReported(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "no-such-dir", "r.json")
	code, _, errOut := run("scan", "--demo", "--out", bad)
	if code != ExitError || !strings.Contains(errOut, "writing report") {
		t.Errorf("code %d stderr %q", code, errOut)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"bogus"},
		{"scan"},
		{"scan", "--demo", "--inventory", sample},
		{"scan", "--demo", "--format", "xml"},
		{"scan", "--demo", "--fail-on", "maybe"},
		{"scan", "--demo", "extra"},
		{"scan", "--nope"},
	} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: exit = %d, want %d", args, code, ExitUsage)
		}
	}
}

func TestVersionAndHelp(t *testing.T) {
	if code, out, _ := run("version"); code != ExitOK || !strings.Contains(out, Version) {
		t.Errorf("version: %d %q", code, out)
	}
	if code, out, _ := run("help"); code != ExitOK || !strings.Contains(out, "Usage:") {
		t.Errorf("help: %d %q", code, out)
	}
}
