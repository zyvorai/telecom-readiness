package report

import (
	"fmt"
	"html/template"
	"io"
	"path/filepath"
	"sort"
	"strings"
)

// Formats supported by Render.
const (
	FormatText     = "text"
	FormatJSON     = "json"
	FormatMarkdown = "markdown"
	FormatHTML     = "html"
)

// ParseFormat normalises a --format value.
func ParseFormat(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "text", "txt":
		return FormatText, nil
	case "json":
		return FormatJSON, nil
	case "markdown", "md":
		return FormatMarkdown, nil
	case "html", "htm":
		return FormatHTML, nil
	}
	return "", fmt.Errorf("unknown format %q (want text, json, markdown or html)", s)
}

// FormatForPath picks a file format from its extension; anything other
// than .md/.markdown/.html/.htm/.txt is JSON (the historical --out format).
func FormatForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return FormatMarkdown
	case ".html", ".htm":
		return FormatHTML
	case ".txt":
		return FormatText
	}
	return FormatJSON
}

// Render writes r to w in the given format.
func Render(w io.Writer, r Report, format string) error {
	switch format {
	case FormatText:
		WriteText(w, r)
		return nil
	case FormatJSON:
		data, err := JSON(r)
		if err != nil {
			return fmt.Errorf("encoding report: %w", err)
		}
		_, err = fmt.Fprintf(w, "%s\n", data)
		return err
	case FormatMarkdown:
		return WriteMarkdown(w, r)
	case FormatHTML:
		return WriteHTML(w, r)
	}
	return fmt.Errorf("unknown format %q", format)
}

// bySeverity returns non-Ready findings, Blocked first, stable otherwise.
func bySeverity(fs []Finding) []Finding {
	var out []Finding
	for _, f := range fs {
		if f.Severity != Ready {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity.Rank() > out[j].Severity.Rank() })
	return out
}

var mdEscaper = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`,
	"<", "&lt;", ">", "&gt;", "|", `\|`, "#", `\#`, "\r", " ", "\n", " ",
)

func md(s string) string { return mdEscaper.Replace(s) }

// WriteMarkdown renders a GitHub-flavoured Markdown summary.
func WriteMarkdown(w io.Writer, r Report) error {
	c := Count(r.Findings)
	var b strings.Builder
	fmt.Fprintf(&b, "# Telecom Readiness Report: %s\n\n", md(r.Target))
	fmt.Fprintf(&b, "**Score:** %d/100 | **Blocked:** %d | **Review:** %d | **Ready:** %d\n\n", r.Score, c.Blocked, c.Review, c.Ready)
	fmt.Fprintf(&b, "> %s\n\n", md(r.Summary))
	writeMarkdownEstate(&b, r)
	b.WriteString("## All findings\n\n| Status | ID | Category | Title |\n| --- | --- | --- | --- |\n")
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", md(string(f.Severity)), md(f.ID), md(f.Category), md(f.Title))
	}
	if issues := bySeverity(r.Findings); len(issues) > 0 {
		b.WriteString("\n## Findings to address\n")
		for _, f := range issues {
			fmt.Fprintf(&b, "\n### %s: %s (%s)\n\n%s\n\n**Remediation:** %s\n", md(string(f.Severity)), md(f.Title), md(f.ID), md(f.Description), md(f.Remediation))
			if len(f.Affected) > 0 {
				fmt.Fprintf(&b, "\n**Affected:** %s\n", md(strings.Join(f.Affected, ", ")))
			}
		}
	}
	writeMarkdownDrilldown(&b, r)
	_, err := io.WriteString(w, b.String())
	return err
}

var htmlTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"lower":  strings.ToLower,
	"join":   strings.Join,
	"issues": bySeverity,
	"opt":    opt,
	"optPct": optPct,
	"riskClass": func(r string) string {
		switch r {
		case "high":
			return "blocked"
		case "medium":
			return "review"
		}
		return "ready"
	},
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Telecom Readiness Report: {{.R.Target}}</title>
<style>
body{font:15px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;margin:0;color:#1d2430;background:#f6f7f9}
main{max-width:1100px;margin:0 auto;padding:32px 20px}
h1{font-size:24px;margin:0 0 4px}h2{font-size:18px;margin:32px 0 12px}
.summary{background:#fff;border:1px solid #dde1e7;border-radius:8px;padding:16px 20px;margin:16px 0}
.score{font-size:40px;font-weight:700}
.counts span{display:inline-block;margin-right:16px}
table{width:100%;border-collapse:collapse;background:#fff;border:1px solid #dde1e7}
th,td{text-align:left;padding:8px 10px;border-bottom:1px solid #eceff3;vertical-align:top}
th{background:#eef1f5;font-size:13px}
.badge{display:inline-block;padding:2px 8px;border-radius:10px;font-size:12px;font-weight:600}
.ready{background:#e3f6e8;color:#1a7f37}.review{background:#fff4d6;color:#8a5a00}.blocked{background:#fde2e1;color:#b42318}
.card{background:#fff;border:1px solid #dde1e7;border-left-width:4px;border-radius:6px;padding:12px 16px;margin:12px 0}
.card.blocked{border-left-color:#b42318}.card.review{border-left-color:#d4a017}
.card h3{font-size:15px;margin:0 0 6px}.muted{color:#5b6573;font-size:13px}
code{font-size:13px}
ul.risks{margin:8px 0 0;padding-left:20px}
td.num{text-align:right;font-variant-numeric:tabular-nums}
.toc a{margin-right:14px}
@media print{
body{background:#fff;font-size:11pt}
main{max-width:none;padding:0}
.toc{display:none}
.summary,.card,table{border-color:#999;break-inside:avoid}
h2{break-after:avoid}
tr{break-inside:avoid}
.badge{border:1px solid #888}
a{color:inherit;text-decoration:none}
@page{margin:15mm}
}
</style>
</head>
<body>
<main>
<h1>Telecom Readiness Report</h1>
<div class="muted">Target: {{.R.Target}}</div>
<div class="summary">
<div class="score">{{.R.Score}}/100</div>
<div class="counts"><span class="badge blocked">Blocked {{.C.Blocked}}</span><span class="badge review">Review {{.C.Review}}</span><span class="badge ready">Ready {{.C.Ready}}</span></div>
<p>{{.R.Summary}}</p>
{{with .R.Executive}}<div class="muted">Hosts {{.Hosts}} · VNFs {{.VNFs}} · Migration waves {{.Waves}}</div>
{{if .HeadlineRisks}}<ul class="risks">{{range .HeadlineRisks}}<li>{{.}}</li>{{end}}</ul>{{end}}{{end}}
</div>
{{if .R.Executive}}<nav class="toc muted"><a href="#exec">Executive summary</a><a href="#waves">Waves</a><a href="#findings">Findings</a><a href="#hosts">Hosts</a><a href="#capacity">Capacity</a></nav>{{end}}
{{with .R.Executive}}{{if .TopBlockers}}<h2 id="exec">Top blockers</h2>
<table><thead><tr><th>ID</th><th>Affected</th><th>Title</th></tr></thead><tbody>
{{range .TopBlockers}}<tr><td><code>{{.ID}}</code></td><td class="num">{{.Affected}}</td><td>{{.Title}}</td></tr>
{{end}}</tbody></table>{{end}}{{end}}
{{with .R.Waves}}<h2 id="waves">Migration waves</h2>
<table><thead><tr><th>Wave</th><th>Risk</th><th>Score</th><th>Blocked</th><th>Review</th><th>VNFs</th></tr></thead><tbody>
{{range .}}<tr><td>{{.Number}}{{if .Cycle}} (cycle — order manually){{end}}</td><td><span class="badge {{riskClass .Risk}}">{{.Risk}}</span></td><td class="num">{{.RiskScore}}</td><td class="num">{{.Blocked}}</td><td class="num">{{.Review}}</td><td>{{join .VNFs ", "}}</td></tr>
{{end}}</tbody></table>{{end}}
<h2 id="findings">All findings</h2>
<table>
<thead><tr><th>Status</th><th>ID</th><th>Category</th><th>Title</th></tr></thead>
<tbody>
{{range .R.Findings}}<tr><td><span class="badge {{lower (print .Severity)}}">{{.Severity}}</span></td><td><code>{{.ID}}</code></td><td>{{.Category}}</td><td>{{.Title}}</td></tr>
{{end}}</tbody>
</table>
{{with issues .R.Findings}}<h2>Findings to address</h2>
{{range .}}<div class="card {{lower (print .Severity)}}">
<h3><span class="badge {{lower (print .Severity)}}">{{.Severity}}</span> {{.Title}} <span class="muted">{{.ID}} · {{.Category}}</span></h3>
<p>{{.Description}}</p>
<p><strong>Remediation:</strong> {{.Remediation}}</p>
{{if .Affected}}<p class="muted"><strong>Affected:</strong> {{join .Affected ", "}}</p>{{end}}
</div>
{{end}}{{end}}{{with .R.Hosts}}<h2 id="hosts">Host drill-down</h2>
<table><thead><tr><th>Host</th><th>Site</th><th>Status</th><th>Blocked</th><th>Review</th><th>VNFs</th></tr></thead><tbody>
{{range .}}<tr><td>{{.Name}}</td><td>{{.Site}}</td><td><span class="badge {{lower (print .Worst)}}">{{.Worst}}</span></td><td>{{join .Blocked ", "}}</td><td>{{join .Review ", "}}</td><td>{{join .VNFs ", "}}</td></tr>
{{end}}</tbody></table>{{end}}
{{with .R.Capacity}}<h2 id="capacity">Capacity headroom</h2>
<table><thead><tr><th>Host</th><th>Dedicated / pinnable vCPU</th><th>Shared vCPU</th><th>CPU headroom</th><th>VNF / host memory (MiB)</th><th>Memory headroom</th><th>Huge pages demand / pool (MiB)</th></tr></thead><tbody>
{{range .}}<tr><td>{{.Host}}</td><td class="num">{{.DedicatedVCPUs}} / {{opt .PinnableCPUs}}</td><td class="num">{{.SharedVCPUs}}</td><td class="num">{{optPct .CPUHeadroomPct}}</td><td class="num">{{.VNFMemoryMB}} / {{opt .MemoryMB}}</td><td class="num">{{optPct .MemoryHeadroomPct}}</td><td class="num">{{.HugepageDemandMB}} / {{opt .HugepageMB}}</td></tr>
{{end}}</tbody></table>{{end}}
</main>
</body>
</html>
`))

// WriteHTML renders a self-contained HTML report (inline CSS, no external
// assets). All report text is HTML-escaped.
func WriteHTML(w io.Writer, r Report) error {
	return htmlTmpl.Execute(w, struct {
		R Report
		C Counts
	}{r, Count(r.Findings)})
}
