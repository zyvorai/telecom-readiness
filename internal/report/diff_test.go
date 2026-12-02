package report

import (
	"bytes"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	old := Build("before", []Finding{
		{ID: "a", Severity: Blocked, Title: "A", Affected: []string{"h1", "h2"}},
		{ID: "b", Severity: Ready, Title: "B"},
		{ID: "c", Severity: Review, Title: "C", Affected: []string{"v1"}},
		{ID: "gone", Severity: Review, Title: "G", Affected: []string{"x"}},
		{ID: "same", Severity: Ready},
	})
	cur := Build("after", []Finding{
		{ID: "a", Severity: Review, Title: "A", Affected: []string{"h2"}},
		{ID: "b", Severity: Blocked, Title: "B", Affected: []string{"h3"}},
		{ID: "c", Severity: Review, Title: "C", Affected: []string{"v2"}},
		{ID: "new", Severity: Review, Title: "N", Affected: []string{"v9"}},
		{ID: "same", Severity: Ready},
	})
	d := Compare(old, cur)
	if d.ScoreDelta != d.NewScore-d.OldScore || !d.Regression() {
		t.Errorf("score/regression: %+v", d)
	}
	ids := func(cs []Change) string {
		var s []string
		for _, c := range cs {
			s = append(s, c.ID)
		}
		return strings.Join(s, ",")
	}
	if ids(d.Regressed) != "b,new" || ids(d.Improved) != "a,gone" || ids(d.Shifted) != "c" || d.Unchanged != 1 {
		t.Errorf("regressed=%s improved=%s shifted=%s unchanged=%d", ids(d.Regressed), ids(d.Improved), ids(d.Shifted), d.Unchanged)
	}
	if a := d.Improved[0]; strings.Join(a.RemovedFrom, ",") != "h1" || len(a.AddedOn) != 0 {
		t.Errorf("a = %+v", a)
	}
	if g := d.Improved[1]; g.New != "" || g.Old != Review {
		t.Errorf("gone = %+v", g)
	}
	for _, f := range []string{FormatText, FormatMarkdown, FormatJSON} {
		var buf bytes.Buffer
		if err := RenderDiff(&buf, d, f); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), "new") {
			t.Errorf("%s output missing content", f)
		}
	}
	var buf bytes.Buffer
	RenderDiff(&buf, d, FormatText)
	if !strings.Contains(buf.String(), "b  Ready -> Blocked  B") || !strings.Contains(buf.String(), "gone  Review -> absent") {
		t.Errorf("text:\n%s", buf.String())
	}
	if RenderDiff(&buf, d, FormatHTML) == nil {
		t.Error("html diff should be rejected")
	}
	if Compare(cur, cur).Regression() {
		t.Error("identical reports regress")
	}
}
