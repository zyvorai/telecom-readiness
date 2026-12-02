package plan

import (
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
)

// IsDedicated reports whether a cpu_policy pins vCPUs to host CPUs.
func IsDedicated(policy string) bool {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "dedicated", "static", "pinned", "realtime":
		return true
	}
	return false
}

// UsesHugepages reports whether a mem_page_size requests huge pages.
func UsesHugepages(pageSize string) bool {
	switch strings.ToLower(strings.TrimSpace(pageSize)) {
	case "", "small", "4k", "4kb", "any":
		return false
	}
	return true
}

// HugepagePoolMB is the size of a host's huge page pool in MiB, or nil.
func HugepagePoolMB(h inventory.Host) *int {
	hp := h.Hugepages
	if hp == nil || (hp.Count1G == nil && hp.Count2M == nil) {
		return nil
	}
	mb := 0
	if hp.Count1G != nil {
		mb += *hp.Count1G * 1024
	}
	if hp.Count2M != nil {
		mb += *hp.Count2M * 2
	}
	return &mb
}

// PinnableCPUs is the number of CPUs dedicated vCPUs can use: the isolcpus
// set when configured, otherwise all logical CPUs. Nil when unknown.
func PinnableCPUs(h inventory.Host) *int {
	if h.Isolcpus != nil && !inventory.IsUnset(*h.Isolcpus) {
		if cpus, err := inventory.ParseCPUList(*h.Isolcpus); err == nil {
			n := len(cpus)
			return &n
		}
	}
	return h.LogicalCPUs
}

func pct(free, total int) *int {
	if total <= 0 {
		return nil
	}
	p := free * 100 / total
	if free < 0 && (free*100)%total != 0 {
		p-- // floor for negatives
	}
	return &p
}

// Capacity computes per-host CPU, memory and huge page headroom for the
// VNFs placed on each host. Hosts with no placed VNFs are included.
func Capacity(inv *inventory.Inventory) []report.CapacityRow {
	byHost := map[string][]*inventory.VNF{}
	for i := range inv.VNFs {
		v := &inv.VNFs[i]
		if v.Host != "" {
			byHost[v.Host] = append(byHost[v.Host], v)
		}
	}
	rows := make([]report.CapacityRow, 0, len(inv.Hosts))
	for _, h := range inv.Hosts {
		row := report.CapacityRow{Host: h.Name, LogicalCPUs: h.LogicalCPUs, PinnableCPUs: PinnableCPUs(h), MemoryMB: h.MemoryMB, HugepageMB: HugepagePoolMB(h)}
		for _, v := range byHost[h.Name] {
			if v.VCPUs == nil || v.MemoryMB == nil {
				row.UnknownVNFs++
			}
			if v.VCPUs != nil {
				if IsDedicated(v.CPUPolicy) {
					row.DedicatedVCPUs += *v.VCPUs
				} else {
					row.SharedVCPUs += *v.VCPUs
				}
			}
			if v.MemoryMB != nil {
				row.VNFMemoryMB += *v.MemoryMB
				if UsesHugepages(v.MemPageSize) {
					row.HugepageDemandMB += *v.MemoryMB
				}
			}
		}
		if h.LogicalCPUs != nil {
			row.CPUHeadroomPct = pct(*h.LogicalCPUs-row.DedicatedVCPUs-row.SharedVCPUs, *h.LogicalCPUs)
		}
		if h.MemoryMB != nil {
			row.MemoryHeadroomPct = pct(*h.MemoryMB-row.VNFMemoryMB, *h.MemoryMB)
		}
		rows = append(rows, row)
	}
	return rows
}
