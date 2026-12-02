package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zyvorai/telecom-readiness/internal/export"
	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

func TestSuggestions(t *testing.T) {
	code, _, errOut := run("scna")
	if code != ExitUsage || !strings.Contains(errOut, `unknown command "scna" (did you mean scan?)`) {
		t.Errorf("exit=%d stderr=%q", code, errOut)
	}
	code, _, errOut = run("scan", "--inventroy", sample)
	if code != ExitUsage || !strings.Contains(errOut, "unknown flag --inventroy for scan (did you mean --inventory?)") {
		t.Errorf("exit=%d stderr=%q", code, errOut)
	}
	code, _, errOut = run("import", "--from", "rvtool", "--in", "x")
	if code != ExitUsage || !strings.Contains(errOut, "(did you mean rvtools?)") {
		t.Errorf("exit=%d stderr=%q", code, errOut)
	}
	if code, _, errOut = run("scan", "-h"); code != ExitOK || !strings.Contains(errOut, "-inventory") {
		t.Errorf("help: exit=%d stderr=%q", code, errOut)
	}
}

func TestScanLintWarnings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "inv.json")
	os.WriteFile(p, []byte(`{"estate": "e", "hosts": [{"name": "h", "isolcpu": "2-7"}], "vnfs": [], "storage": []}`), 0o644)
	code, _, errOut := run("scan", "--inventory", p, "--format", "json")
	if code != ExitOK || !strings.Contains(errOut, `warning: hosts[0] (h): unknown field "isolcpu" ignored (did you mean isolcpus?)`) {
		t.Errorf("exit=%d stderr=%q", code, errOut)
	}
	if _, _, errOut = run("scan", "--inventory", p, "--no-lint"); strings.Contains(errOut, "warning") {
		t.Errorf("--no-lint still warns: %q", errOut)
	}
}

func TestScanTextHasEstateSections(t *testing.T) {
	_, out, _ := run("scan", "--inventory", sample)
	for _, want := range []string{"Executive summary:", "Migration waves:", "Wave 1 [", "Host drill-down:", "Capacity headroom:", "edge-ready-01"} {
		if !strings.Contains(out, want) {
			t.Errorf("text output missing %q", want)
		}
	}
	_, out, _ = run("scan", "--demo")
	if strings.Contains(out, "Executive summary") {
		t.Error("demo output must not change")
	}
	for _, f := range []string{"markdown", "html"} {
		_, out, _ = run("scan", "--inventory", sample, "--format", f)
		for _, want := range []string{"Migration waves", "Host drill-down", "Capacity headroom"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s output missing %q", f, want)
			}
		}
	}
	_, out, _ = run("scan", "--inventory", sample, "--format", "html")
	if !strings.Contains(out, "@media print") {
		t.Error("html lacks print stylesheet")
	}
}

func TestScanIntegrationExport(t *testing.T) {
	now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	defer func() { now = time.Now }()
	code, out, _ := run("scan", "--inventory", sample, "--format", "integration")
	if code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	var d export.Document
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatal(err)
	}
	if d.Format != export.Format || d.Version != export.Version || d.Generator.Version != Version || d.GeneratedAt != "2026-12-01T00:00:00Z" || len(d.Findings) == 0 || len(d.Tools[export.ToolKairon]) == 0 {
		t.Errorf("doc = %+v", d)
	}
	p := filepath.Join(t.TempDir(), "x.json")
	code, _, errOut := run("scan", "--inventory", sample, "--export", p, "--format", "json")
	data, _ := os.ReadFile(p)
	if code != ExitOK || !strings.Contains(errOut, "Integration export written") || !strings.Contains(string(data), export.Format) {
		t.Errorf("export: %d %q", code, errOut)
	}
	if code, _, _ := run("scan", "--demo", "--format", "integration"); code != ExitUsage {
		t.Error("demo integration should be a usage error")
	}
}

func TestDiff(t *testing.T) {
	dir := t.TempDir()
	inv, err := inventory.Load(sample)
	if err != nil {
		t.Fatal(err)
	}
	// Fix the RAN host's kernel and power settings in the "after" inventory.
	for i := range inv.Hosts {
		if inv.Hosts[i].Name == "urllc-edge-03" {
			rt, one, off := true, 1, false
			inv.Hosts[i].RealtimeKernel = &rt
			inv.Hosts[i].MaxCState = &one
			inv.Hosts[i].TurboEnabled = &off
			inv.Hosts[i].CPUGovernor = "performance"
		}
	}
	data, _ := json.Marshal(inv)
	after := filepath.Join(dir, "after.json")
	os.WriteFile(after, data, 0o644)

	code, out, errOut := run("diff", sample, after)
	if code != ExitOK || !strings.Contains(out, "Improved") || !strings.Contains(out, "ran-rt-001  Blocked -> Ready") {
		t.Errorf("diff: %d %q %q", code, out, errOut)
	}
	// Report JSON on one side, flags after positionals.
	rep := filepath.Join(dir, "before-report.json")
	if code, _, _ := run("scan", "--inventory", sample, "--out", rep); code != ExitOK {
		t.Fatal("scan --out")
	}
	code, out, _ = run("diff", after, rep, "--format", "json", "--fail-on-regression")
	var d report.Diff
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("json diff: %v\n%s", err, out)
	}
	if code != ExitFailOn || !d.Regression() || d.ScoreDelta >= 0 {
		t.Errorf("reverse diff should regress: code=%d delta=%d", code, d.ScoreDelta)
	}
	if code, out, _ = run("diff", "--format", "markdown", sample, sample); code != ExitOK || !strings.HasPrefix(out, "# Readiness diff") {
		t.Errorf("markdown diff: %d", code)
	}
	for _, args := range [][]string{{"diff"}, {"diff", sample}, {"diff", "--format", "html", sample, sample}, {"diff", "--bogus", sample, sample}} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code, _, _ := run("diff", sample, filepath.Join(dir, "missing.json")); code != ExitError {
		t.Error("missing file")
	}
}

func TestRulesCommands(t *testing.T) {
	code, out, _ := run("rules", "list")
	if code != ExitOK || !strings.Contains(out, "latency-005") || !strings.Contains(out, "CAN BLOCK") || strings.Count(out, "\n") != 43 {
		t.Errorf("rules list: %d\n%s", code, out)
	}
	code, out, _ = run("rules", "show", "ran-rt-001")
	if code != ExitOK || !strings.Contains(out, "Blocked: A RAN host runs a non-RT kernel") || !strings.Contains(out, "Example:") {
		t.Errorf("rules show: %d\n%s", code, out)
	}
	code, _, errOut := run("rules", "show", "ran-rt-01")
	if code != ExitError || !strings.Contains(errOut, "did you mean ran-rt-001?") {
		t.Errorf("unknown rule: %d %q", code, errOut)
	}
	want, _ := os.ReadFile("../../docs/rules.md")
	if code, out, _ = run("rules", "docs"); code != ExitOK || out != string(want) {
		t.Error("rules docs differs from docs/rules.md")
	}
	for _, args := range [][]string{{"rules"}, {"rules", "lst"}, {"rules", "show"}, {"rules", "list", "x"}} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestServeHandler(t *testing.T) {
	srv := httptest.NewServer(NewHandler(sample))
	defer srv.Close()
	get := func(path string) (int, string, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header.Get("Content-Type"), string(b)
	}
	for path, want := range map[string]string{
		"/": "<!DOCTYPE html>", "/report.json": `"findings"`, "/report.md": "# Telecom Readiness Report",
		"/report.txt": "=== Telecom Readiness Report ===", "/export.json": export.Format, "/healthz": "ok",
	} {
		code, _, body := get(path)
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("GET %s = %d, body lacks %q", path, code, want)
		}
	}
	if code, _, _ := get("/nope"); code != http.StatusNotFound {
		t.Errorf("404 = %d", code)
	}
	resp, _ := http.Post(srv.URL+"/", "text/plain", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d", resp.StatusCode)
	}
	resp.Body.Close()

	bad := httptest.NewServer(NewHandler(filepath.Join(t.TempDir(), "missing.json")))
	defer bad.Close()
	r2, _ := http.Get(bad.URL + "/")
	if r2.StatusCode != http.StatusInternalServerError {
		t.Errorf("missing inventory = %d", r2.StatusCode)
	}
	r2.Body.Close()
}

func TestServeLifecycle(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback listener:", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int)
	var out, errOut strings.Builder
	go func() { done <- serve(ctx, ln, sample, &out, &errOut) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://" + ln.Addr().String() + "/healthz")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("server did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != ExitOK {
		t.Errorf("serve exit %d: %s", code, errOut.String())
	}
	for _, args := range [][]string{{"serve"}, {"serve", "--inventory", sample, "x"}} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code, _, _ := run("serve", "--inventory", "missing.json"); code != ExitError {
		t.Error("serve missing inventory")
	}
}

func TestImportNewFormats(t *testing.T) {
	ex := "../../examples/"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--from", "rvtools", "--in", ex + "rvtools/RVTools_tabvInfo.csv", "--in", ex + "rvtools/RVTools_tabvHost.csv", "--in", ex + "rvtools/RVTools_tabvNetwork.csv", "--in", ex + "rvtools/RVTools_tabvTools.csv"}, "2 host(s), 3 VNF(s)"},
		{[]string{"--from", "kubevirt", "--in", ex + "kubevirt/vms.yaml", "--in", ex + "kubevirt/nodes.json"}, "1 host(s), 2 VNF(s)"},
		{[]string{"--from", "ansible", "--in", ex + "ansible/facts/kvm-edge-01.json", "--in", ex + "ansible/facts/adhoc-output.txt"}, "2 host(s), 0 VNF(s)"},
		{[]string{"--from", "csv", "--in", ex + "csv/hosts.csv"}, "3 host(s), 0 VNF(s)"},
	} {
		out := filepath.Join(t.TempDir(), "inv.json")
		code, _, errOut := run(append(append([]string{"import"}, tc.args...), "--out", out)...)
		if code != ExitOK || !strings.Contains(errOut, tc.want) {
			t.Errorf("%v: exit=%d stderr=%q", tc.args[:2], code, errOut)
			continue
		}
		if code, _, errOut := run("scan", "--inventory", out, "--format", "json"); code != ExitOK || strings.Contains(errOut, "warning") {
			t.Errorf("%v: imported inventory does not scan cleanly: %d %q", tc.args[:2], code, errOut)
		}
	}
	// Two CSV files with the same host.
	code, _, errOut := run("import", "--from", "csv", "--in", ex+"csv/hosts.csv", "--in", ex+"csv/hosts.csv")
	if code != ExitError || !strings.Contains(errOut, "already defined") {
		t.Errorf("dup csv: %d %q", code, errOut)
	}
	if code, _, _ := run("import", "--from", "kubevirt", "--in", ex+"kubevirt/vms.yaml", "--hypervisors", "h"); code != ExitUsage {
		t.Error("--hypervisors with kubevirt")
	}
}
