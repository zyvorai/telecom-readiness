package importer

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

// OpenStack converts OpenStack exports into an inventory.
//
// servers (required) may be any of:
//   - `openstack server list --long -f json`
//   - a JSON array of `openstack server show <id> -f json` objects
//   - the Nova API response of GET /servers/detail ({"servers": [...]})
//
// hypervisors (optional, may be nil) may be any of:
//   - `openstack hypervisor list --long -f json`
//   - a JSON array of `openstack hypervisor show <id> -f json` objects
//   - the Nova API response of GET /os-hypervisors/detail ({"hypervisors": [...]})
//
// Mapped: server name, compute host, image and flavor names, flavor vCPUs and
// the extra specs hw:cpu_policy, hw:cpu_thread_policy, hw:mem_page_size,
// hw:tpm_version (TPM on) and os:secure_boot; hypervisor type and, where the
// cpu_info field is present, CPU vendor/model and NUMA cell count.
func OpenStack(estate string, servers, hypervisors []byte) (*inventory.Inventory, []string, error) {
	var warnings []string
	srvList, err := unwrapList(servers, "servers")
	if err != nil {
		return nil, nil, fmt.Errorf("servers: %w", err)
	}
	if len(srvList) == 0 {
		return nil, nil, errors.New("servers: no servers found")
	}

	inv := &inventory.Inventory{SchemaVersion: inventory.SchemaVersion, Estate: estate, SourcePlatform: "OpenStack"}
	hostIdx := map[string]int{}  // exact name -> index
	shortIdx := map[string]int{} // short name -> index
	addHost := func(h inventory.Host) int {
		if i, ok := hostIdx[h.Name]; ok {
			return i
		}
		inv.Hosts = append(inv.Hosts, h)
		i := len(inv.Hosts) - 1
		hostIdx[h.Name] = i
		if _, dup := shortIdx[shortName(h.Name)]; !dup {
			shortIdx[shortName(h.Name)] = i
		}
		return i
	}

	if hypervisors != nil {
		hvList, err := unwrapList(hypervisors, "hypervisors")
		if err != nil {
			return nil, nil, fmt.Errorf("hypervisors: %w", err)
		}
		for i, raw := range hvList {
			o, ok := asObj(raw)
			if !ok {
				return nil, nil, fmt.Errorf("hypervisors[%d]: expected an object", i)
			}
			h, ok := hypervisorHost(o)
			if !ok {
				warnings = append(warnings, fmt.Sprintf("hypervisors[%d]: no host name; skipped", i))
				continue
			}
			addHost(h)
		}
	}

	seen := map[string]bool{}
	for i, raw := range srvList {
		o, ok := asObj(raw)
		if !ok {
			return nil, nil, fmt.Errorf("servers[%d]: expected an object", i)
		}
		name := o.str("Name", "name")
		if name == "" {
			return nil, nil, fmt.Errorf("servers[%d]: no name", i)
		}
		status := strings.ToUpper(o.str("Status", "status"))
		if status == "DELETED" || status == "SOFT_DELETED" {
			continue
		}
		if seen[name] {
			id := o.str("ID", "id")
			warnings = append(warnings, fmt.Sprintf("duplicate server name %q; renamed to %q", name, name+"-"+id))
			name = name + "-" + id
		}
		seen[name] = true

		v := inventory.VNF{Name: name}
		if host := o.str("Host", "OS-EXT-SRV-ATTR:host", "compute_host", "host"); host != "" {
			idx, ok := hostIdx[host]
			if !ok {
				idx, ok = shortIdx[shortName(host)]
			}
			if !ok {
				idx = addHost(inventory.Host{Name: host, Platform: "OpenStack Nova"})
			}
			v.Host = inv.Hosts[idx].Name
		} else {
			warnings = append(warnings, fmt.Sprintf("server %q: no compute host (admin credentials are needed to see it); placement left unreported", name))
		}
		v.Image = nameOf(o, []string{"Image Name", "image"})
		mapFlavor(o, &v)
		inv.VNFs = append(inv.VNFs, v)
	}
	if len(inv.VNFs) == 0 {
		return nil, nil, errors.New("servers: every server was deleted; nothing to import")
	}
	sort.SliceStable(inv.Hosts, func(i, j int) bool { return inv.Hosts[i].Name < inv.Hosts[j].Name })
	return inv, warnings, nil
}

// unwrapList accepts a JSON array or an object wrapping one under key.
func unwrapList(data []byte, key string) ([]any, error) {
	v, err := decodeJSON(data)
	if err != nil {
		return nil, err
	}
	if l, ok := v.([]any); ok {
		return l, nil
	}
	if o, ok := asObj(v); ok {
		if inner, ok := o.get(key); ok {
			if l, ok := inner.([]any); ok {
				return l, nil
			}
		}
		// a single `show` object
		if _, ok := o.get("name", "Name", "hypervisor_hostname"); ok {
			return []any{map[string]any(o)}, nil
		}
	}
	return nil, fmt.Errorf("expected a JSON array or an object with %q", key)
}

// nameOf reads a "name (id)" string or an object with a name.
func nameOf(o obj, keys []string) string {
	v, ok := o.get(keys...)
	if !ok {
		return ""
	}
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if i := strings.LastIndex(s, " ("); i > 0 && strings.HasSuffix(s, ")") {
			s = s[:i]
		}
		return s
	default:
		if c, ok := asObj(t); ok {
			return c.str("name", "original_name")
		}
	}
	return ""
}

func mapFlavor(o obj, v *inventory.VNF) {
	if s := o.str("Flavor Name"); s != "" {
		v.Flavor = s
	}
	fv, ok := o.get("flavor", "Flavor")
	if !ok {
		return
	}
	if s, isStr := fv.(string); isStr {
		if v.Flavor == "" {
			v.Flavor = nameOf(obj{"f": s}, []string{"f"})
		}
		return
	}
	f, ok := asObj(fv)
	if !ok {
		return
	}
	if v.Flavor == "" {
		v.Flavor = f.str("original_name", "name")
	}
	if n, ok := f.num("vcpus"); ok {
		v.VCPUs = intPtr(n)
	}
	specs := f.child("extra_specs")
	if specs == nil {
		return
	}
	v.CPUPolicy = specs.str("hw:cpu_policy")
	v.CPUThreadPolicy = specs.str("hw:cpu_thread_policy")
	v.MemPageSize = normalisePageSize(specs.str("hw:mem_page_size"))
	if specs.str("hw:tpm_version") != "" {
		v.TPM = boolPtr(true)
	}
	switch strings.ToLower(specs.str("os:secure_boot")) {
	case "required":
		v.SecureBoot = boolPtr(true)
	case "disabled":
		v.SecureBoot = boolPtr(false)
	}
}

func normalisePageSize(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "":
		return ""
	case "1GB", "1G", "1048576", "SIZE_1GB":
		return "1G"
	case "2MB", "2M", "2048", "SIZE_2MB":
		return "2M"
	case "LARGE":
		return "large"
	case "SMALL":
		return "small"
	case "ANY":
		return "any"
	}
	return strings.ToLower(s)
}

func hypervisorHost(o obj) (inventory.Host, bool) {
	name := ""
	if svc := o.child("service"); svc != nil {
		name = svc.str("host")
	}
	if name == "" {
		name = o.str("service_host")
	}
	if name == "" {
		name = shortName(o.str("Hypervisor Hostname", "hypervisor_hostname"))
	}
	if name == "" {
		return inventory.Host{}, false
	}
	h := inventory.Host{Name: name, Platform: "OpenStack Nova"}
	if t := o.str("Hypervisor Type", "hypervisor_type"); t != "" {
		h.Platform += " (" + t + ")"
	}
	if ci := o.child("cpu_info", "CPU Info"); ci != nil {
		model := strings.TrimSpace(ci.str("vendor") + " " + ci.str("model"))
		h.CPU.Model = model
		// libvirt reports sockets/cores per NUMA cell, which Nova passes
		// through unchanged; only the cell count is unambiguous.
		if topo := ci.child("topology"); topo != nil {
			if cells, ok := topo.num("cells"); ok {
				h.NUMANodes = intPtr(cells)
			}
		}
	}
	return h, true
}
