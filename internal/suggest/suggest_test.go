package suggest

import "testing"

func TestClosest(t *testing.T) {
	cands := []string{"isolcpus", "nohz_full", "rcu_nocbs", "scan", "import", "diff"}
	for word, want := range map[string]string{
		"isolcpu": "isolcpus", "ISOLCPUS": "isolcpus", "nohz-full": "nohz_full", "scna": "scan",
		"imprt": "import", "dif": "diff", "zzzzzz": "", "rcu_nocb": "rcu_nocbs",
	} {
		if got := Closest(word, cands); got != want {
			t.Errorf("Closest(%q) = %q, want %q", word, got, want)
		}
	}
	if Hint("scna", cands) != " (did you mean scan?)" || Hint("qqqq", cands) != "" {
		t.Error("Hint")
	}
}

func TestDistance(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		d    int
	}{{"", "", 0}, {"a", "", 1}, {"kitten", "sitting", 3}, {"ab", "ba", 1}, {"abc", "abc", 0}} {
		if got := distance(tc.a, tc.b); got != tc.d {
			t.Errorf("distance(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.d)
		}
	}
}
