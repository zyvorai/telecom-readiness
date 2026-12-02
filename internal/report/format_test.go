package report

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hostile() Report {
	return Build(`<script>alert("x")</script> | estate`, []Finding{
		{ID: "a-1", Severity: Ready, Category: "Cat", Title: "Fine", Description: "ok", Remediation: "none"},
		{ID: "b-1", Severity: Review, Category: "Cat", Title: "Pipe | and <b>bold</b>", Description: "line1\nline2 *x* _y_", Remediation: "fix `it`", Affected: []string{"h<1>"}},
		{ID: "c-1", Severity: Blocked, Category: "Cat", Title: "Bad & worse", Description: "d", Remediation: "r"},
	})
}

func TestParseFormat(t *testing.T) {
	for in, want := range map[string]string{"text": FormatText, "JSON": FormatJSON, "md": FormatMarkdown, "markdown": FormatMarkdown, "html": FormatHTML, "htm": FormatHTML} {
		if got, err := ParseFormat(in); err != nil || got != want {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
	if _, err := ParseFormat("pdf"); err == nil {
		t.Error("pdf should be rejected")
	}
	for path, want := range map[string]string{"r.json": FormatJSON, "r": FormatJSON, "r.MD": FormatMarkdown, "r.html": FormatHTML, "r.txt": FormatText} {
		if got := FormatForPath(path); got != want {
			t.Errorf("%s: %s", path, got)
		}
	}
}

func TestMarkdown(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteMarkdown(&buf, hostile()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"# Telecom Readiness Report: &lt;script&gt;",
		"**Score:** 50/100 | **Blocked:** 1 | **Review:** 1 | **Ready:** 1",
		`| Review | b-1 | Cat | Pipe \| and &lt;b&gt;bold&lt;/b&gt; |`,
		"## Findings to address",
		"**Affected:** h&lt;1&gt;",
		`line1 line2 \*x\* \_y\_`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "### Blocked") > strings.Index(out, "### Review") {
		t.Error("Blocked findings should be listed first")
	}
	if strings.Contains(out, "<script>") {
		t.Error("raw HTML leaked into markdown")
	}
}

func TestHTML(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteHTML(&buf, hostile()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "<script>") || strings.Contains(out, "<b>bold") {
		t.Error("report text must be escaped")
	}
	for _, want := range []string{"<!DOCTYPE html>", "&lt;script&gt;", "50/100", "Blocked 1", `class="badge blocked"`, "Bad &amp; worse", "h&lt;1&gt;"} {
		if !strings.Contains(out, want) {
			t.Errorf("html missing %q", want)
		}
	}
	for _, external := range []string{"<link", "src=", "http://", "https://"} {
		if strings.Contains(out, external) {
			t.Errorf("html must be self-contained, found %q", external)
		}
	}
}

func TestRenderAndWriteFileFormats(t *testing.T) {
	var buf bytes.Buffer
	if err := Render(&buf, Demo(), "bogus"); err == nil {
		t.Error("unknown format must error")
	}
	dir := t.TempDir()
	for name, want := range map[string]string{"r.md": "# Telecom Readiness Report", "r.html": "<!DOCTYPE html>", "r.json": `"score": 72`, "r.txt": "=== Telecom Readiness Report ==="} {
		path := filepath.Join(dir, name)
		if err := WriteFile(path, Demo()); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		if !strings.Contains(string(data), want) {
			t.Errorf("%s does not contain %q", name, want)
		}
	}
}
