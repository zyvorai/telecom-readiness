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
		if sl.LatencyTarget != "" && !targetNames[sl.LatencyTarget] {
			bad("%s: references unknown latency target %q", where, sl.LatencyTarget)
		}
	}

	for _, h := range inv.Hosts {
		where := fmt.Sprintf("host %q", h.Name)
		checkSite(where, h.Site)
		nonNeg(where+" max_cstate", h.MaxCState)
		if h.Isolcpus != nil {
			if _, err := ParseCPUList(*h.Isolcpus); err != nil && !isUnset(*h.Isolcpus) {
				bad("%s isolcpus: %v", where, err)
			}
		}
		for _, n := range h.NICs {
			nw := fmt.Sprintf("%s nic %q", where, n.Name)
			nonNeg(nw+" sriov_vfs_in_use", n.SRIOVVFsInUse)
			if n.MTU != nil && (*n.MTU < 68 || *n.MTU > 65535) {
				bad("%s: mtu must be 68-65535 (got %d)", nw, *n.MTU)
			}
		}
	}

	for _, v := range inv.VNFs {
		if strings.TrimSpace(v.Name) == "" {
			continue // reported by Validate
		}
		where := fmt.Sprintf("vnf %q", v.Name)
		nonNeg(where+" vcpus", v.VCPUs)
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
