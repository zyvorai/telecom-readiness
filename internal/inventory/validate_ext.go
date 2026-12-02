package inventory

import (
	"fmt"
	"strings"
)

// validateExtensions checks the placement, slicing and site fields.
func (inv *Inventory) validateExtensions(storNames map[string]bool, bad func(string, ...any), nonNeg func(string, *int)) {
	hosts := map[string]*Host{}
	for i := range inv.Hosts {
		hosts[inv.Hosts[i].Name] = &inv.Hosts[i]
	}

	siteNames := map[string]bool{}
	for i, s := range inv.Sites {
		if strings.TrimSpace(s.Name) == "" {
			bad("sites[%d]: name is required", i)
			continue
		}
		if siteNames[s.Name] {
			bad("sites[%d]: duplicate site name %q", i, s.Name)
		}
		siteNames[s.Name] = true
	}
	checkSite := func(where, site string) {
		if site != "" && len(siteNames) > 0 && !siteNames[site] {
			bad("%s: references unknown site %q", where, site)
		}
	}

	targetNames := map[string]bool{}
	for _, t := range inv.LatencyTargets {
		targetNames[t.Name] = true
	}
	sliceNames := map[string]bool{}
	for i, sl := range inv.Slices {
		where := fmt.Sprintf("slices[%d]", i)
		if strings.TrimSpace(sl.Name) == "" {
			bad("%s: name is required", where)
			continue
		}
		where = fmt.Sprintf("slice %q", sl.Name)
		if sliceNames[sl.Name] {
			bad("%s: duplicate slice name", where)
		}
		sliceNames[sl.Name] = true
		if sl.SST != nil && (*sl.SST < 1 || *sl.SST > 255) {
			bad("%s: sst must be 1-255 (got %d)", where, *sl.SST)
		}
		for _, vl := range sl.VLANs {
			if vl < 1 || vl > 4094 {
				bad("%s: vlan %d must be 1-4094", where, vl)
			}
		}
		if sl.LatencyTarget != "" && !targetNames[sl.LatencyTarget] {
			bad("%s: references unknown latency target %q", where, sl.LatencyTarget)
		}
	}

	for _, h := range inv.Hosts {
		where := fmt.Sprintf("host %q", h.Name)
		checkSite(where, h.Site)
		nonNeg(where+" max_cstate", h.MaxCState)
		for _, kv := range []struct {
			name string
			v    *string
		}{{"isolcpus", h.Isolcpus}, {"nohz_full", h.NohzFull}, {"rcu_nocbs", h.RCUNocbs}} {
			if kv.v != nil && !isUnset(*kv.v) {
				if _, err := ParseCPUList(*kv.v); err != nil {
					bad("%s %s: %v", where, kv.name, err)
				}
			}
		}
		nonNeg(where+" logical_cpus", h.LogicalCPUs)
		nonNeg(where+" memory_mb", h.MemoryMB)
		if h.TimeSync != nil {
			nonNeg(where+" time_sync.max_offset_ns", h.TimeSync.MaxOffsetNs)
			if cc := h.TimeSync.ClockClass; cc != nil && (*cc < 0 || *cc > 255) {
				bad("%s time_sync.clock_class must be 0-255 (got %d)", where, *cc)
			}
		}
		if h.Hugepages != nil {
			seenNode := map[int]bool{}
			for _, pn := range h.Hugepages.PerNUMA {
				nw := fmt.Sprintf("%s hugepages.per_numa node %d", where, pn.Node)
				if pn.Node < 0 || (h.NUMANodes != nil && pn.Node >= *h.NUMANodes) {
					bad("%s: node outside the host's NUMA nodes", nw)
				}
				if seenNode[pn.Node] {
					bad("%s: duplicate node", nw)
				}
				seenNode[pn.Node] = true
				nonNeg(nw+" count_2m", pn.Count2M)
				nonNeg(nw+" count_1g", pn.Count1G)
				nonNeg(nw+" free_2m", pn.Free2M)
				nonNeg(nw+" free_1g", pn.Free1G)
				if pn.Free1G != nil && pn.Count1G != nil && *pn.Free1G > *pn.Count1G {
					bad("%s: free_1g exceeds count_1g", nw)
				}
				if pn.Free2M != nil && pn.Count2M != nil && *pn.Free2M > *pn.Count2M {
					bad("%s: free_2m exceeds count_2m", nw)
				}
			}
		}
		for _, n := range h.NICs {
			nw := fmt.Sprintf("%s nic %q", where, n.Name)
			nonNeg(nw+" sriov_vfs_in_use", n.SRIOVVFsInUse)
			if n.MTU != nil && (*n.MTU < 68 || *n.MTU > 65535) {
				bad("%s: mtu must be 68-65535 (got %d)", nw, *n.MTU)
			}
			if n.IRQAffinity != nil && !isUnset(*n.IRQAffinity) {
				if _, err := ParseCPUList(*n.IRQAffinity); err != nil {
					bad("%s irq_affinity: %v", nw, err)
				}
			}
		}
	}

	for _, v := range inv.VNFs {
		if strings.TrimSpace(v.Name) == "" {
			continue // reported by Validate
		}
		where := fmt.Sprintf("vnf %q", v.Name)
		nonNeg(where+" vcpus", v.VCPUs)
		nonNeg(where+" memory_mb", v.MemoryMB)
		nonNeg(where+" numa_node", v.NUMANode)
		h := hosts[v.Host]
		if v.Host != "" && h == nil {
			bad("%s: references unknown host %q", where, v.Host)
		}
		if h != nil && h.NUMANodes != nil && v.NUMANode != nil && *v.NUMANode >= *h.NUMANodes {
			bad("%s: numa_node %d is outside host %q's %d NUMA node(s)", where, *v.NUMANode, h.Name, *h.NUMANodes)
		}
		if v.PinnedCPUs != "" {
			if _, err := ParseCPUList(v.PinnedCPUs); err != nil {
				bad("%s pinned_cpus: %v", where, err)
			}
		}
		for _, sl := range v.Slices {
			if !sliceNames[sl] {
				bad("%s: references unknown slice %q", where, sl)
			}
		}
		if v.StorageBackend != "" && !storNames[v.StorageBackend] {
			bad("%s: references unknown storage backend %q", where, v.StorageBackend)
		}
		checkSite(where+" dr_site", v.DRSite)
		ifNames := map[string]bool{}
		for j, it := range v.Interfaces {
			iw := fmt.Sprintf("%s interfaces[%d]", where, j)
			if strings.TrimSpace(it.Name) == "" {
				bad("%s: name is required", iw)
			} else {
				if ifNames[it.Name] {
					bad("%s: duplicate interface name %q", iw, it.Name)
				}
				ifNames[it.Name] = true
				iw = fmt.Sprintf("%s interface %q", where, it.Name)
			}
			nonNeg(iw+" numa_node", it.NUMANode)
			if it.VLAN != nil && (*it.VLAN < 0 || *it.VLAN > 4094) {
				bad("%s: vlan must be 0-4094 (got %d)", iw, *it.VLAN)
			}
			if it.MTU != nil && (*it.MTU < 68 || *it.MTU > 65535) {
				bad("%s: mtu must be 68-65535 (got %d)", iw, *it.MTU)
			}
			if it.HostNIC == "" {
				continue
			}
			if v.Host == "" {
				bad("%s: host_nic %q set but the VNF has no host", iw, it.HostNIC)
				continue
			}
			if h != nil && h.NIC(it.HostNIC) == nil {
				bad("%s: host %q has no NIC %q", iw, v.Host, it.HostNIC)
			}
		}
	}

	for _, s := range inv.Storage {
		where := fmt.Sprintf("storage %q", s.Name)
		nonNeg(where+" p99_latency_us", s.P99LatencyUs)
		nonNeg(where+" p50_latency_us", s.P50LatencyUs)
		nonNeg(where+" p999_latency_us", s.P999LatencyUs)
		nonNeg(where+" multipath_paths", s.MultipathPaths)
		checkSite(where+" replication_site", s.ReplicationSite)
	}
}

// NIC returns the host NIC with the given name, or nil.
func (h *Host) NIC(name string) *NIC {
	for i := range h.NICs {
		if h.NICs[i].Name == name {
			return &h.NICs[i]
		}
	}
	return nil
}

// isUnset reports whether a cmdline-style value means "not configured".
func isUnset(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "none", "-", "n/a", "off", "no":
		return true
	}
	return false
}

// IsUnset reports whether a cmdline-style value (isolcpus, nohz_full) means
// "reported as not configured".
func IsUnset(v string) bool { return isUnset(v) }
