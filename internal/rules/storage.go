package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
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

var storVNFSpec = spec{
	id: "storage-004", category: "Storage",
	titleOK:    "VNF volumes on a suitable latency class",
	titleIssue: "VNF storage latency class mismatches",
	okFix:      "No action required.",
	fix:        "Move latency-sensitive VNF volumes to low-latency (NVMe / SSD-backed Ceph RBD) backends through Atlas, and report storage_backend for every VNF.",
}

// Latency class thresholds for measured p99 latency (µs).
const (
	lowLatencyMaxUs    = 1000
	mediumLatencyMaxUs = 10000
)

// effectiveClass normalises latency_class, deriving it from p99_latency_us
// when not declared. Returns "" when unknown.
func effectiveClass(s inventory.Storage) string {
	switch c := strings.ToLower(strings.TrimSpace(s.LatencyClass)); c {
	case "low", "ultra-low", "ultra_low":
		return "low"
	case "medium", "standard":
		return "medium"
	case "high":
		return "high"
	case "":
	default:
		return c
	}
	switch {
	case s.P99LatencyUs == nil:
		return ""
	case *s.P99LatencyUs <= lowLatencyMaxUs:
		return "low"
	case *s.P99LatencyUs <= mediumLatencyMaxUs:
		return "medium"
	}
	return "high"
}

func vnfStorage(c *context) report.Finding {
	chk := newCheck()
	if len(c.inv.VNFs) == 0 {
		return storVNFSpec.notReported("VNFs")
	}
	byName := map[string]inventory.Storage{}
	for _, s := range c.inv.Storage {
		byName[s.Name] = s
	}
	for _, v := range c.inv.VNFs {
		if v.StorageBackend == "" {
			chk.flag(report.Review, v.Name, "storage_backend not reported")
			continue
		}
		class := effectiveClass(byName[v.StorageBackend])
		sens := c.sensitive(v)
		switch {
		case class == "":
			chk.flag(report.Review, v.Name, fmt.Sprintf("latency class of %s unknown", v.StorageBackend))
		case sens && class == "high":
			chk.flag(report.Blocked, v.Name, fmt.Sprintf("latency-sensitive VNF on high-latency backend %s", v.StorageBackend))
		case sens && class != "low":
			chk.flag(report.Review, v.Name, fmt.Sprintf("latency-sensitive VNF on %s-latency backend %s", class, v.StorageBackend))
		}
	}
	return storVNFSpec.build(chk, fmt.Sprintf("All %d VNF(s) report a backend; latency-sensitive VNFs use low-latency storage.", len(c.inv.VNFs)), "")
}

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
			storVNFSpec.notReported("storage"),
		}
	}
	lat, mp, atlas := newCheck(), newCheck(), newCheck()
	for _, s := range c.inv.Storage {
		typ := strings.ToLower(strings.TrimSpace(s.Type))

		class := effectiveClass(s)
		switch class {
		case "low":
			if s.LatencyClass != "" && s.P99LatencyUs != nil && *s.P99LatencyUs > lowLatencyMaxUs {
				lat.flag(report.Review, s.Name, fmt.Sprintf("declared low latency but measured p99 is %d µs", *s.P99LatencyUs))
			}
		case "":
			lat.flag(report.Review, s.Name, "latency class not reported")
		case "medium":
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
		vnfStorage(c),
	}
}
