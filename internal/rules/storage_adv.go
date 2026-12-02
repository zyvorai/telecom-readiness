package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var storTailSpec = spec{
	id: "storage-005", category: "Storage",
	titleOK:    "Storage tail latency and path redundancy measured and healthy",
	titleIssue: "Storage tail latency / path redundancy concerns",
	okFix:      "No action required.",
	fix:        "Measure p50/p99/p99.9 latency (fio --percentile_list=50:99:99.9 or backend telemetry) and keep at least two active paths per LUN/namespace (dm-multipath, NVMe native multipath). Move latency-sensitive volumes off backends with long tails.",
}

// Tail thresholds.
const (
	tailRatio       = 10   // p99.9 more than 10x p99 signals a long tail
	sensitiveTailUs = 5000 // p99.9 above 5 ms stalls latency-sensitive VNFs
)

func storageAdvancedRules(c *context) []report.Finding {
	if len(c.inv.Storage) == 0 {
		return []report.Finding{storTailSpec.notReported("storage")}
	}
	sensUsers := map[string][]string{}
	for _, v := range c.inv.VNFs {
		if v.StorageBackend != "" && c.sensitive(v) {
			sensUsers[v.StorageBackend] = append(sensUsers[v.StorageBackend], v.Name)
		}
	}
	chk := newCheck()
	for _, s := range c.inv.Storage {
		var missing []string
		if s.P50LatencyUs == nil {
			missing = append(missing, "p50")
		}
		if s.P99LatencyUs == nil {
			missing = append(missing, "p99")
		}
		if s.P999LatencyUs == nil {
			missing = append(missing, "p99.9")
		}
		if len(missing) > 0 {
			chk.flag(report.Review, s.Name, strings.Join(missing, "/")+" latency not reported")
		}
		if s.P99LatencyUs != nil && s.P999LatencyUs != nil && *s.P99LatencyUs > 0 && *s.P999LatencyUs > tailRatio**s.P99LatencyUs {
			chk.flag(report.Review, s.Name, fmt.Sprintf("long latency tail: p99.9 %d µs is over %dx p99 %d µs", *s.P999LatencyUs, tailRatio, *s.P99LatencyUs))
		}
		if s.P999LatencyUs != nil && *s.P999LatencyUs > sensitiveTailUs && len(sensUsers[s.Name]) > 0 {
			chk.flag(report.Blocked, s.Name, fmt.Sprintf("p99.9 %d µs exceeds %d µs and serves latency-sensitive %s", *s.P999LatencyUs, sensitiveTailUs, strings.Join(sensUsers[s.Name], ", ")))
		}
		if multipathTypes[strings.ToLower(strings.TrimSpace(s.Type))] {
			switch {
			case s.MultipathPaths == nil:
				if isTrue(s.Multipath) {
					chk.flag(report.Review, s.Name, "multipath enabled but active path count not reported")
				}
			case *s.MultipathPaths < 2:
				chk.flag(report.Review, s.Name, fmt.Sprintf("only %d active path(s); a single path failure stops I/O", *s.MultipathPaths))
			}
		}
	}
	return []report.Finding{storTailSpec.build(chk, fmt.Sprintf("%s report p50/p99/p99.9 latency with short tails and redundant paths.", plural(len(c.inv.Storage), "backend", "backends")), "")}
}
