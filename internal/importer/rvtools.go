package importer

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

// RVTools sheet kinds.
const (
	SheetVInfo    = "vInfo"
	SheetVHost    = "vHost"
	SheetVNetwork = "vNetwork"
	SheetVCPU     = "vCPU"
	SheetVTools   = "vTools"
)

// RVToolsFile is one CSV export of an RVTools tab.
type RVToolsFile struct {
	Name string // file name, used in messages and as a fallback sheet hint
	Data []byte
}

// DetectRVToolsSheet identifies the RVTools tab a CSV header belongs to, or "".
func DetectRVToolsSheet(t *table, fileName string) string {
	switch {
	case t.has("vm", "adapter") && (t.has("network") || t.has("mac address")):
		return SheetVNetwork
	case t.has("vm", "tools") && (t.has("tools version") || t.has("upgradeable")):
		return SheetVTools
	case t.has("vm", "cpus") && (t.has("memory") || t.has("firmware") || t.has("os according to the configuration file")):
		return SheetVInfo
	case t.has("vm", "cpus") && (t.has("sockets") || t.has("cores p/s") || t.has("hot add")):
		return SheetVCPU
	case t.has("host") && !t.has("vm") && (t.has("# cores") || t.has("esx version") || t.has("cpu model")):
		return SheetVHost
	}
	lower := strings.ToLower(fileName)
	for _, s := range []string{SheetVNetwork, SheetVTools, SheetVInfo, SheetVCPU, SheetVHost} {
		if strings.Contains(lower, strings.ToLower(s)) {
			return s
		}
	}
	return ""
}

// RVTools converts RVTools CSV exports (one file per tab: vInfo, vHost,
// vNetwork, vCPU, vTools; at least vInfo or vHost) into an inventory. The tab
// is detected from the header row (file name as a fallback). Templates are
// skipped.
//
// Mapped:
//   - vInfo: VM -> name, Host -> host, CPUs -> vcpus, Memory (MiB) -> memory_mb,
//     OS according to the VMware Tools / configuration file -> guest_os,
//     Firmware bios -> secure_boot false, EFI Secure boot -> secure_boot.
//   - vHost: Host -> name, Datacenter -> site, CPU Model, # CPU -> sockets,
//     # Cores -> cores, HT Active -> smt_enabled, # Cores x (2 if HT active)
//     -> logical_cpus, # Memory (MiB) -> memory_mb; platform "VMware ESXi".
//   - vNetwork: one interface per Adapter (VMXNET3 -> vmxnet3, E1000/E1000E ->
//     e1000, SR-IOV -> sriov-vf, passthrough -> pci-passthrough) and the
//     summarised driver_model.
//   - vCPU: CPUs -> vcpus (when vInfo lacks it).
//   - vTools: Tools status -> guest_agent vmware-tools / none and running.
//
// RVTools has no NIC capability, NUMA, kernel, huge page or latency data, so
// those stay unreported (Review).
func RVTools(estate string, files []RVToolsFile) (*inventory.Inventory, []string, error) {
	if len(files) == 0 {
		return nil, nil, errors.New("no RVTools files given")
	}
	var warnings []string
	sheets := map[string]*table{}
	for _, f := range files {
		t, err := readCSV(f.Data)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		kind := DetectRVToolsSheet(t, f.Name)
		if kind == "" {
			return nil, nil, fmt.Errorf("%s: not a recognised RVTools tab (want vInfo, vHost, vNetwork, vCPU or vTools CSV export)", f.Name)
		}
		if _, dup := sheets[kind]; dup {
			return nil, nil, fmt.Errorf("%s: second %s export given", f.Name, kind)
		}
		sheets[kind] = t
	}
	if sheets[SheetVInfo] == nil && sheets[SheetVHost] == nil {
		return nil, nil, errors.New("need at least a vInfo or vHost export")
	}
	inv := &inventory.Inventory{SchemaVersion: inventory.SchemaVersion, Estate: estate, SourcePlatform: "VMware"}

	if t := sheets[SheetVHost]; t != nil {
		seen := map[string]bool{}
		for r := range t.rows {
			name := t.cell(r, "host")
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			h := inventory.Host{Name: name, Platform: "VMware ESXi", Site: t.cell(r, "datacenter"), CPU: inventory.CPU{Model: t.cell(r, "cpu model")}}
			if n, ok := parseInt(t.cell(r, "# cpu")); ok {
				h.CPU.Sockets = intPtr(n)
			}
			cores, coresOK := parseInt(t.cell(r, "# cores"))
			if coresOK {
				h.CPU.Cores = intPtr(cores)
			}
			if ht, ok := parseBool(t.cell(r, "ht active")); ok {
				h.SMTEnabled = boolPtr(ht)
				if coresOK {
					lc := cores
					if ht {
						lc *= 2
					}
					h.LogicalCPUs = intPtr(lc)
				}
			}
			if n, ok := parseInt(t.cell(r, "# memory")); ok {
				h.MemoryMB = intPtr(n)
			}
			inv.Hosts = append(inv.Hosts, h)
		}
	}

	vnfIdx := map[string]int{}
	skip := map[string]bool{} // templates
	isTemplate := func(t *table, r int) bool {
		v, ok := parseBool(t.cell(r, "template"))
		return ok && v
	}
	if t := sheets[SheetVInfo]; t != nil {
		for r := range t.rows {
			name := t.cell(r, "vm")
			if name == "" {
				continue
			}
			if isTemplate(t, r) {
				skip[name] = true
				continue
			}
			if _, dup := vnfIdx[name]; dup {
				warnings = append(warnings, fmt.Sprintf("vInfo line %d: duplicate VM %q skipped", t.line[r], name))
				continue
			}
			v := inventory.VNF{Name: name, Host: t.cell(r, "host")}
			if n, ok := parseInt(t.cell(r, "cpus")); ok {
				v.VCPUs = intPtr(n)
			}
			if n, ok := parseInt(t.cell(r, "memory")); ok {
				v.MemoryMB = intPtr(n)
			}
			v.GuestOS = t.cell(r, "os according to the vmware tools", "os according to the configuration file")
			switch fw := strings.ToLower(t.cell(r, "firmware")); fw {
			case "bios":
				v.SecureBoot = boolPtr(false)
			case "efi":
				if sb, ok := parseBool(t.cell(r, "efi secure boot")); ok {
					v.SecureBoot = boolPtr(sb)
				}
			}
			vnfIdx[name] = len(inv.VNFs)
			inv.VNFs = append(inv.VNFs, v)
		}
	}
	vnfFor := func(sheet string, t *table, r int) *inventory.VNF {
		name := t.cell(r, "vm")
		if name == "" || skip[name] || isTemplate(t, r) {
			return nil
		}
		i, ok := vnfIdx[name]
		if !ok {
			if sheets[SheetVInfo] != nil {
				warnings = append(warnings, fmt.Sprintf("%s line %d: VM %q not in vInfo; skipped", sheet, t.line[r], name))
				return nil
			}
			vnfIdx[name] = len(inv.VNFs)
			inv.VNFs = append(inv.VNFs, inventory.VNF{Name: name, Host: t.cell(r, "host")})
			i = vnfIdx[name]
		}
		return &inv.VNFs[i]
	}

	if t := sheets[SheetVCPU]; t != nil {
		for r := range t.rows {
			if v := vnfFor(SheetVCPU, t, r); v != nil && v.VCPUs == nil {
				if n, ok := parseInt(t.cell(r, "cpus")); ok {
					v.VCPUs = intPtr(n)
				}
			}
		}
	}
	if t := sheets[SheetVNetwork]; t != nil {
		for r := range t.rows {
			v := vnfFor(SheetVNetwork, t, r)
			if v == nil {
				continue
			}
			name := t.cell(r, "nic label")
			if name == "" {
				name = fmt.Sprintf("nic%d", len(v.Interfaces))
			}
			v.Interfaces = append(v.Interfaces, inventory.Interface{Name: name, Type: rvAdapterType(t.cell(r, "adapter"))})
		}
		for i := range inv.VNFs {
			if inv.VNFs[i].DriverModel == "" {
				inv.VNFs[i].DriverModel = driverModelFor(inv.VNFs[i].Interfaces)
			}
		}
	}
	if t := sheets[SheetVTools]; t != nil {
		for r := range t.rows {
			v := vnfFor(SheetVTools, t, r)
			if v == nil {
				continue
			}
			switch st := strings.ToLower(t.cell(r, "tools")); {
			case st == "":
			case strings.Contains(st, "notinstalled") || strings.Contains(st, "not installed"):
				v.GuestAgent = "none"
			case strings.Contains(st, "notrunning") || strings.Contains(st, "not running"):
				v.GuestAgent, v.GuestAgentRunning = "vmware-tools", boolPtr(false)
			case strings.HasPrefix(st, "tools") || strings.Contains(st, "ok") || strings.Contains(st, "old"):
				v.GuestAgent, v.GuestAgentRunning = "vmware-tools", boolPtr(true)
			default:
				warnings = append(warnings, fmt.Sprintf("vTools line %d: unrecognised Tools status %q", t.line[r], t.cell(r, "tools")))
			}
		}
	}
	if len(skip) > 0 {
		names := make([]string, 0, len(skip))
		for n := range skip {
			names = append(names, n)
		}
		sort.Strings(names)
		warnings = append(warnings, fmt.Sprintf("skipped %d template(s): %s", len(names), strings.Join(names, ", ")))
	}
	if len(inv.Hosts) == 0 && len(inv.VNFs) == 0 {
		return nil, nil, errors.New("no hosts or VMs found")
	}
	return inv, warnings, nil
}

// rvAdapterType maps an RVTools vNetwork Adapter value to an interface type.
func rvAdapterType(a string) string {
	l := strings.ToLower(strings.ReplaceAll(a, " ", ""))
	switch {
	case l == "":
		return ""
	case strings.Contains(l, "vmxnet"):
		return "vmxnet3"
	case strings.Contains(l, "e1000"):
		return "e1000"
	case strings.Contains(l, "sriov") || strings.Contains(l, "sr-iov"):
		return "sriov-vf"
	case strings.Contains(l, "passthr"):
		return "pci-passthrough"
	}
	return strings.ToLower(strings.TrimSpace(a))
}
