// Package inventory defines the JSON inventory schema that describes a telco
// estate (hosts, NICs, VNFs, storage and latency targets) and the parser and
// validator that load it.
//
// Optional measurements are pointers (or nil-able slices) so that "not
// reported" can be told apart from "reported as zero/false". The rules engine
// relies on that distinction: missing data is never treated as Ready.
//
// Unknown JSON fields are ignored so inventories produced by other tooling
// can carry extra data; structurally invalid JSON and clearly invalid values
// (negative counts, duplicate names, dangling host references) are rejected.
package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// SchemaVersion is the highest inventory schema version this build understands.
const SchemaVersion = 1

// maxInventoryBytes bounds how much of an inventory file is read.
const maxInventoryBytes = 64 << 20

// Inventory is the root document.
type Inventory struct {
	SchemaVersion  int             `json:"schema_version,omitempty"`
	Estate         string          `json:"estate"`
	SourcePlatform string          `json:"source_platform,omitempty"` // e.g. VMware, OpenStack
	Hosts          []Host          `json:"hosts"`
	VNFs           []VNF           `json:"vnfs"`
	Storage        []Storage       `json:"storage"`
	LatencyTargets []LatencyTarget `json:"latency_targets,omitempty"`
}

// Host is a hypervisor / compute node.
type Host struct {
	Name     string `json:"name"`
	Platform string `json:"platform,omitempty"` // source platform, e.g. VMware ESXi, OpenStack Nova

	CPU       CPU        `json:"cpu"`
	NUMANodes *int       `json:"numa_nodes,omitempty"`
	Hugepages *Hugepages `json:"hugepages,omitempty"`

	// Kernel cmdline / scheduling. A nil pointer means "not reported"; an
	// empty string, "none" or "-" means "reported as not configured".
	Isolcpus              *string `json:"isolcpus,omitempty"`
	NohzFull              *string `json:"nohz_full,omitempty"`
	IRQAffinityConfigured *bool   `json:"irq_affinity_configured,omitempty"`

	// eBPF readiness for Netra.
	KernelVersion    string   `json:"kernel_version,omitempty"`
	BTFPresent       *bool    `json:"btf_present,omitempty"`
	EBPFCapabilities []string `json:"ebpf_capabilities,omitempty"` // e.g. bpf, xdp, tc, kprobe

	NICs []NIC `json:"nics,omitempty"`
}

// CPU describes the host processor.
type CPU struct {
	Model   string `json:"model,omitempty"`
	Cores   *int   `json:"cores,omitempty"`
	Sockets *int   `json:"sockets,omitempty"`
}

// Hugepages holds the number of pre-allocated huge pages per size.
type Hugepages struct {
	Count2M *int `json:"count_2m,omitempty"`
	Count1G *int `json:"count_1g,omitempty"`
}

// NIC is a physical network adapter (or port) on a host.
type NIC struct {
	Name   string `json:"name"`
	Vendor string `json:"vendor,omitempty"`
	Model  string `json:"model,omitempty"`
	Driver string `json:"driver,omitempty"`

	SRIOVCapable    *bool `json:"sriov_capable,omitempty"`
	SRIOVMaxVFs     *int  `json:"sriov_max_vfs,omitempty"`
	SRIOVVFsCreated *int  `json:"sriov_vfs_created,omitempty"`

	DPDKSupported   *bool  `json:"dpdk_supported,omitempty"`
	DPDKBoundDriver string `json:"dpdk_bound_driver,omitempty"` // vfio-pci, uio_pci_generic, ...
	NUMANode        *int   `json:"numa_node,omitempty"`
	SpeedGbps       *int   `json:"speed_gbps,omitempty"`
}

// VNF is a virtual network function (a guest VM, or later a CNF).
type VNF struct {
	Name               string   `json:"name"`
	Type               string   `json:"type,omitempty"` // vEPC, vIMS, vUPF, vFW, ...
	GuestOS            string   `json:"guest_os,omitempty"`
	DriverModel        string   `json:"driver_model,omitempty"` // virtio, sriov-vf, vendor_pv (vmxnet3, pvscsi, ...)
	TPM                *bool    `json:"tpm,omitempty"`
	SecureBoot         *bool    `json:"secure_boot,omitempty"`
	ComplianceRequired bool     `json:"compliance_required,omitempty"`
	DependsOn          []string `json:"depends_on,omitempty"`
}

// Storage is a storage backend used by the estate.
type Storage struct {
	Name         string `json:"name"`
	Type         string `json:"type,omitempty"` // nvme, ceph, zfs, fc, iscsi, nfs, vmfs, ...
	Multipath    *bool  `json:"multipath,omitempty"`
	LatencyClass string `json:"latency_class,omitempty"` // low, medium, high
}

// LatencyTarget declares a latency objective (e.g. a URLLC slice).
type LatencyTarget struct {
	Name         string   `json:"name"`
	MaxLatencyUs *int     `json:"max_latency_us,omitempty"`
	Hosts        []string `json:"hosts,omitempty"` // empty means every host
}

// Load reads and parses the inventory at path.
func Load(path string) (*Inventory, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	inv, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return inv, nil
}

// Parse decodes and validates an inventory document.
func Parse(r io.Reader) (*Inventory, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxInventoryBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxInventoryBytes {
		return nil, fmt.Errorf("inventory larger than %d MiB", maxInventoryBytes>>20)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("inventory is empty")
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	var inv Inventory
	if err := dec.Decode(&inv); err != nil {
		return nil, describeJSONError(data, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("invalid JSON: unexpected data after the top-level object")
	}
	if err := inv.Validate(); err != nil {
		return nil, err
	}
	return &inv, nil
}

func describeJSONError(data []byte, err error) error {
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &syn):
		l, c := lineCol(data, syn.Offset)
		return fmt.Errorf("invalid JSON at line %d, column %d: %s", l, c, syn.Error())
	case errors.As(err, &typ):
		l, c := lineCol(data, typ.Offset)
		field := typ.Field
		if field == "" {
			return fmt.Errorf("invalid inventory at line %d, column %d: expected a JSON object at the top level, got %s", l, c, typ.Value)
		}
		return fmt.Errorf("invalid inventory at line %d, column %d: field %q must be %s, got %s", l, c, field, typ.Type, typ.Value)
	case errors.Is(err, io.ErrUnexpectedEOF):
		l, c := lineCol(data, int64(len(data)))
		return fmt.Errorf("invalid JSON at line %d, column %d: unexpected end of input", l, c)
	}
	return fmt.Errorf("invalid JSON: %w", err)
}

func lineCol(data []byte, off int64) (line, col int) {
	if off > int64(len(data)) {
		off = int64(len(data))
	}
	line, col = 1, 1
	for _, b := range data[:off] {
		if b == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

// Validate checks structural invariants that JSON decoding cannot express.
// All problems found are reported together.
func (inv *Inventory) Validate() error {
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }

	if inv.SchemaVersion < 0 || inv.SchemaVersion > SchemaVersion {
		bad("schema_version %d is not supported (this build supports up to %d)", inv.SchemaVersion, SchemaVersion)
	}
	if len(inv.Hosts) == 0 && len(inv.VNFs) == 0 && len(inv.Storage) == 0 {
		bad("inventory has no hosts, vnfs or storage; nothing to assess")
	}

	nonNeg := func(where string, v *int) {
		if v != nil && *v < 0 {
			bad("%s must not be negative (got %d)", where, *v)
		}
	}

	hostNames := map[string]bool{}
	for i, h := range inv.Hosts {
		where := fmt.Sprintf("hosts[%d]", i)
		if strings.TrimSpace(h.Name) == "" {
			bad("%s: name is required", where)
		} else {
			if hostNames[h.Name] {
				bad("%s: duplicate host name %q", where, h.Name)
			}
			hostNames[h.Name] = true
			where = fmt.Sprintf("host %q", h.Name)
		}
		nonNeg(where+" cpu.cores", h.CPU.Cores)
		nonNeg(where+" cpu.sockets", h.CPU.Sockets)
		nonNeg(where+" numa_nodes", h.NUMANodes)
		if h.Hugepages != nil {
			nonNeg(where+" hugepages.count_2m", h.Hugepages.Count2M)
			nonNeg(where+" hugepages.count_1g", h.Hugepages.Count1G)
		}
		nicNames := map[string]bool{}
		for j, n := range h.NICs {
			nw := fmt.Sprintf("%s nics[%d]", where, j)
			if strings.TrimSpace(n.Name) == "" {
				bad("%s: name is required", nw)
			} else {
				if nicNames[n.Name] {
					bad("%s: duplicate NIC name %q", nw, n.Name)
				}
				nicNames[n.Name] = true
				nw = fmt.Sprintf("%s nic %q", where, n.Name)
			}
			nonNeg(nw+" sriov_max_vfs", n.SRIOVMaxVFs)
			nonNeg(nw+" sriov_vfs_created", n.SRIOVVFsCreated)
			nonNeg(nw+" numa_node", n.NUMANode)
			nonNeg(nw+" speed_gbps", n.SpeedGbps)
			if n.SRIOVMaxVFs != nil && n.SRIOVVFsCreated != nil && *n.SRIOVVFsCreated > *n.SRIOVMaxVFs {
				bad("%s: sriov_vfs_created (%d) exceeds sriov_max_vfs (%d)", nw, *n.SRIOVVFsCreated, *n.SRIOVMaxVFs)
			}
			if h.NUMANodes != nil && n.NUMANode != nil && *n.NUMANode >= *h.NUMANodes {
				bad("%s: numa_node %d is outside the host's %d NUMA node(s)", nw, *n.NUMANode, *h.NUMANodes)
			}
		}
	}

	vnfNames := map[string]bool{}
	for i, v := range inv.VNFs {
		where := fmt.Sprintf("vnfs[%d]", i)
		if strings.TrimSpace(v.Name) == "" {
			bad("%s: name is required", where)
			continue
		}
		if vnfNames[v.Name] {
			bad("%s: duplicate VNF name %q", where, v.Name)
		}
		vnfNames[v.Name] = true
	}

	storNames := map[string]bool{}
	for i, s := range inv.Storage {
		where := fmt.Sprintf("storage[%d]", i)
		if strings.TrimSpace(s.Name) == "" {
			bad("%s: name is required", where)
			continue
		}
		if storNames[s.Name] {
			bad("%s: duplicate storage name %q", where, s.Name)
		}
		storNames[s.Name] = true
	}

	for i, t := range inv.LatencyTargets {
		where := fmt.Sprintf("latency_targets[%d]", i)
		if strings.TrimSpace(t.Name) == "" {
			bad("%s: name is required", where)
		} else {
			where = fmt.Sprintf("latency target %q", t.Name)
		}
		if t.MaxLatencyUs != nil && *t.MaxLatencyUs <= 0 {
			bad("%s: max_latency_us must be positive (got %d)", where, *t.MaxLatencyUs)
		}
		for _, hn := range t.Hosts {
			if !hostNames[hn] {
				bad("%s: references unknown host %q", where, hn)
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("invalid inventory:\n  - %s", strings.Join(errs, "\n  - "))
	}
	return nil
}
