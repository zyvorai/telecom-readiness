package importer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/suggest"
)

// hostColumn maps one CSV column onto a host field. Empty cells are skipped
// before set is called, so they stay "not reported".
type hostColumn struct {
	name string
	help string
	set  func(h *inventory.Host, v string) error
}

func intCol(dst func(*inventory.Host) **int) func(*inventory.Host, string) error {
	return func(h *inventory.Host, v string) error {
		n, ok := parseInt(v)
		if !ok {
			return fmt.Errorf("want a non-negative integer, got %q", v)
		}
		*dst(h) = intPtr(n)
		return nil
	}
}

func boolCol(dst func(*inventory.Host) **bool) func(*inventory.Host, string) error {
	return func(h *inventory.Host, v string) error {
		b, ok := parseBool(v)
		if !ok {
			return fmt.Errorf("want true/false, got %q", v)
		}
		*dst(h) = boolPtr(b)
		return nil
	}
}

func strCol(dst func(*inventory.Host) *string) func(*inventory.Host, string) error {
	return func(h *inventory.Host, v string) error { *dst(h) = v; return nil }
}

func strPtrCol(dst func(*inventory.Host) **string) func(*inventory.Host, string) error {
	return func(h *inventory.Host, v string) error {
		if strings.EqualFold(v, "none") || v == "-" {
			v = "" // reported as not configured
		}
		*dst(h) = &v
		return nil
	}
}

func hugepages(h *inventory.Host) *inventory.Hugepages {
	if h.Hugepages == nil {
		h.Hugepages = &inventory.Hugepages{}
	}
	return h.Hugepages
}

func timeSync(h *inventory.Host) *inventory.TimeSync {
	if h.TimeSync == nil {
		h.TimeSync = &inventory.TimeSync{}
	}
	return h.TimeSync
}

// hostColumns are the columns accepted by HostCSV, in documentation order.
var hostColumns = []hostColumn{
	{"name", "host name (required)", nil},
	{"platform", "source platform, e.g. VMware ESXi", strCol(func(h *inventory.Host) *string { return &h.Platform })},
	{"site", "site / data centre", strCol(func(h *inventory.Host) *string { return &h.Site })},
	{"cpu_model", "CPU model", strCol(func(h *inventory.Host) *string { return &h.CPU.Model })},
	{"cpu_cores", "physical cores", intCol(func(h *inventory.Host) **int { return &h.CPU.Cores })},
	{"cpu_sockets", "sockets", intCol(func(h *inventory.Host) **int { return &h.CPU.Sockets })},
	{"logical_cpus", "online logical CPUs", intCol(func(h *inventory.Host) **int { return &h.LogicalCPUs })},
	{"memory_mb", "physical memory (MiB)", intCol(func(h *inventory.Host) **int { return &h.MemoryMB })},
	{"numa_nodes", "NUMA node count", intCol(func(h *inventory.Host) **int { return &h.NUMANodes })},
	{"kernel_version", "uname -r", strCol(func(h *inventory.Host) *string { return &h.KernelVersion })},
	{"kernel_cmdline", "/proc/cmdline", strCol(func(h *inventory.Host) *string { return &h.KernelCmdline })},
	{"isolcpus", "CPU list, or none", strPtrCol(func(h *inventory.Host) **string { return &h.Isolcpus })},
	{"nohz_full", "CPU list, or none", strPtrCol(func(h *inventory.Host) **string { return &h.NohzFull })},
	{"rcu_nocbs", "CPU list, or none", strPtrCol(func(h *inventory.Host) **string { return &h.RCUNocbs })},
	{"irq_affinity_configured", "true/false", boolCol(func(h *inventory.Host) **bool { return &h.IRQAffinityConfigured })},
	{"iommu_enabled", "true/false", boolCol(func(h *inventory.Host) **bool { return &h.IOMMUEnabled })},
	{"smt_enabled", "true/false", boolCol(func(h *inventory.Host) **bool { return &h.SMTEnabled })},
	{"cpu_governor", "performance, powersave, ...", strCol(func(h *inventory.Host) *string { return &h.CPUGovernor })},
	{"max_cstate", "deepest allowed C-state", intCol(func(h *inventory.Host) **int { return &h.MaxCState })},
	{"turbo_enabled", "true/false", boolCol(func(h *inventory.Host) **bool { return &h.TurboEnabled })},
	{"realtime_kernel", "true/false", boolCol(func(h *inventory.Host) **bool { return &h.RealtimeKernel })},
	{"secure_boot", "true/false", boolCol(func(h *inventory.Host) **bool { return &h.SecureBoot })},
	{"tpm_version", "2.0, 1.2 or none", strCol(func(h *inventory.Host) *string { return &h.TPMVersion })},
	{"hugepages_1g", "1G pages allocated", intCol(func(h *inventory.Host) **int { return &hugepages(h).Count1G })},
	{"hugepages_2m", "2M pages allocated", intCol(func(h *inventory.Host) **int { return &hugepages(h).Count2M })},
	{"dpdk_version", "host DPDK version", strCol(func(h *inventory.Host) *string { return &h.DPDKVersion })},
	{"btf_present", "true/false", boolCol(func(h *inventory.Host) **bool { return &h.BTFPresent })},
	{"time_sync", "ptp, ntp, chrony or none", strCol(func(h *inventory.Host) *string { return &timeSync(h).Protocol })},
	{"ptp_profile", "e.g. G.8275.1", strCol(func(h *inventory.Host) *string { return &timeSync(h).PTPProfile })},
}

// HostCSVColumns returns the accepted column names and descriptions.
func HostCSVColumns() [][2]string {
	out := make([][2]string, len(hostColumns))
	for i, c := range hostColumns {
		out[i] = [2]string{c.name, c.help}
	}
	return out
}

// HostCSV converts a simple CSV host list (one row per host, columns from
// HostCSVColumns, header names case-insensitive, spaces or dashes allowed
// for underscores) into hosts. An empty cell means "not reported". Unknown
// columns are ignored with a warning.
func HostCSV(estate string, data []byte) (*inventory.Inventory, []string, error) {
	t, err := readCSV(data)
	if err != nil {
		return nil, nil, err
	}
	known := map[string]hostColumn{}
	var names []string
	for _, c := range hostColumns {
		known[c.name] = c
		names = append(names, c.name)
	}
	var warnings []string
	type bound struct {
		idx int
		col hostColumn
	}
	var cols []bound
	nameIdx := -1
	for i, h := range t.header {
		key := strings.NewReplacer(" ", "_", "-", "_").Replace(normHeader(h))
		if key == "" {
			continue
		}
		c, ok := known[key]
		if !ok {
			warnings = append(warnings, fmt.Sprintf("unknown column %q ignored%s", h, suggest.Hint(key, names)))
			continue
		}
		if key == "name" {
			nameIdx = i
			continue
		}
		cols = append(cols, bound{i, c})
	}
	if nameIdx < 0 {
		return nil, nil, errors.New("missing required column \"name\"")
	}
	inv := &inventory.Inventory{SchemaVersion: inventory.SchemaVersion, Estate: estate}
	seen := map[string]int{}
	for r, row := range t.rows {
		cell := func(i int) string {
			if i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		h := inventory.Host{Name: cell(nameIdx)}
		if h.Name == "" {
			return nil, nil, t.cellErr(r, t.header[nameIdx], "host name is empty")
		}
		if prev, dup := seen[h.Name]; dup {
			return nil, nil, t.cellErr(r, t.header[nameIdx], fmt.Sprintf("duplicate host %q (first on line %d)", h.Name, prev))
		}
		seen[h.Name] = t.line[r]
		for _, b := range cols {
			v := cell(b.idx)
			if v == "" {
				continue
			}
			if err := b.col.set(&h, v); err != nil {
				return nil, nil, t.cellErr(r, t.header[b.idx], err.Error())
			}
		}
		inv.Hosts = append(inv.Hosts, h)
	}
	if len(inv.Hosts) == 0 {
		return nil, nil, errors.New("no host rows")
	}
	return inv, warnings, nil
}
