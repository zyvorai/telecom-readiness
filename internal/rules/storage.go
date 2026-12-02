package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	storLatSpec = spec{
		id: "storage-001", category: "Storage",
		titleOK:    "Low-latency storage candidates available",
		titleIssue: "Storage latency class needs review",
		okFix:      "Map volumes through Atlas for unified API and DR.",
		fix:        "Place latency-sensitive VNF volumes on NVMe or Ceph RBD (SSD/NVMe pools); report latency_class (low, medium, high) for every backend.",
	}
	storMPSpec = spec{
		id: "storage-002", category: "Storage",
		titleOK:    "Multipath / redundancy in place for block storage",
		titleIssue: "Multipath not confirmed for block storage",
		okFix:      "No action required.",
		fix:        "Enable multipath (dm-multipath / NVMe native multipath) on iSCSI, FC and NVMe-oF paths. Report multipath for every block backend.",
	}
	storAtlasSpec = spec{
		id: "storage-003", category: "Storage",
		titleOK:    "Storage backends compatible with Atlas",
		titleIssue: "Storage backends need Atlas migration planning",
		okFix:      "Map volumes through Atlas for unified API and DR.",
		fix:        "Plan volume conversion to NVMe, Ceph RBD or ZFS for Atlas (e.g. VMDK to qcow2/raw); verify the backend type is reported.",
	}
)

// Backends Atlas manages natively.
var atlasNative = map[string]bool{"nvme": true, "ceph": true, "ceph-rbd": true, "rbd": true, "zfs": true}

// Backends reached over multiple paths, where multipath matters.
var multipathTypes = map[string]bool{"nvme": true, "nvme-of": true, "nvmeof": true, "fc": true, "san": true, "iscsi": true}

func storageRules(c *context) []report.Finding {
	if len(c.inv.Storage) == 0 {
		return []report.Finding{
			storLatSpec.notReported("storage"),
			storMPSpec.notReported("storage"),
			storAtlasSpec.notReported("storage"),
		}
	}
	lat, mp, atlas := newCheck(), newCheck(), newCheck()
	for _, s := range c.inv.Storage {
		typ := strings.ToLower(strings.TrimSpace(s.Type))

		switch strings.ToLower(strings.TrimSpace(s.LatencyClass)) {
		case "low", "ultra-low", "ultra_low":
		case "":
			lat.flag(report.Review, s.Name, "latency class not reported")
		case "medium", "standard":
			lat.flag(report.Review, s.Name, "medium latency class; unsuitable for latency-sensitive VNF volumes")
		case "high":
			lat.flag(report.Review, s.Name, "high latency class; keep off the VNF data path")
		default:
			lat.flag(report.Review, s.Name, fmt.Sprintf("unrecognised latency class %q", s.LatencyClass))
		}

		if multipathTypes[typ] {
			switch {
			case s.Multipath == nil:
				mp.flag(report.Review, s.Name, "multipath not reported")
			case !*s.Multipath:
				mp.flag(report.Review, s.Name, "multipath disabled")
			}
		} else if typ == "" {
			mp.flag(report.Review, s.Name, "storage type not reported, multipath need unknown")
		}

		switch {
		case typ == "":
			atlas.flag(report.Review, s.Name, "storage type not reported")
		case !atlasNative[typ]:
			atlas.flag(report.Review, s.Name, fmt.Sprintf("%s is not natively managed by Atlas; volume conversion needed", s.Type))
		}
	}
	n := len(c.inv.Storage)
	return []report.Finding{
		storLatSpec.build(lat, fmt.Sprintf("All %d storage backend(s) report a low latency class.", n), ""),
		storMPSpec.build(mp, fmt.Sprintf("Multipath confirmed on all block-attached backends (%d backend(s) checked).", n), ""),
		storAtlasSpec.build(atlas, fmt.Sprintf("All %d storage backend(s) are NVMe, Ceph or ZFS, which Atlas manages natively.", n), ""),
	}
}
