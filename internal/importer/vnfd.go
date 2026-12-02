package importer

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

// VNFD converts ETSI NFV SOL006 VNF descriptors (YANG data as YAML or JSON,
// as used by OSM Release NINE and later) into VNF entries. Each VDU becomes
// one VNF named "<vnfd id>/<vdu id>".
//
// Accepted top-level shapes: {"vnfd": {...}} or {"vnfd": [...]},
// {"etsi-nfv-vnfd:vnfd": ...}, and {"nfv": {"vnfd": [...]}}.
//
// Mapped per VDU: product-name (type), sw-image-desc name / operating-system,
// virtual-compute-desc num-virtual-cpu, pinning policy (static -> dedicated,
// dynamic -> shared), OSM mempage-size, and int-cpd interfaces with the OSM
// virtual-interface type (PARAVIRT/VIRTIO -> virtio, SR-IOV -> sriov-vf,
// PCI-PASSTHROUGH -> pci-passthrough, E1000 -> e1000). Descriptors carry no
// placement, so host and NUMA fields stay unreported.
func VNFD(data []byte) ([]inventory.VNF, []string, error) {
	var root any
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&root); err != nil {
		return nil, nil, fmt.Errorf("invalid YAML/JSON: %w", err)
	}
	top, ok := asObj(root)
	if !ok {
		return nil, nil, errors.New("expected a mapping at the top level")
	}
	if _, legacy := top.get("vnfd:vnfd-catalog", "vnfd-catalog"); legacy {
		return nil, nil, errors.New("pre-SOL006 OSM descriptor (vnfd:vnfd-catalog) is not supported; migrate it with OSM's IM translator or export SOL006")
	}
	var raw any
	if v, ok := top.get("etsi-nfv-vnfd:vnfd", "vnfd"); ok {
		raw = v
	} else if nfv := top.child("nfv"); nfv != nil {
		raw, _ = nfv.get("vnfd")
	}
	if raw == nil {
		return nil, nil, errors.New(`no "vnfd" found (expected SOL006 "vnfd", "etsi-nfv-vnfd:vnfd" or "nfv.vnfd")`)
	}
	var descs []any
	if l := asList(raw); l != nil {
		descs = l
	} else {
		descs = []any{raw}
	}

	var out []inventory.VNF
	var warnings []string
	for i, d := range descs {
		vnfd, ok := asObj(d)
		if !ok {
			return nil, nil, fmt.Errorf("vnfd[%d]: expected a mapping", i)
		}
		id := vnfd.str("id")
		if id == "" {
			return nil, nil, fmt.Errorf("vnfd[%d]: missing id", i)
		}
		vnfs, w, err := convertVNFD(id, vnfd)
		if err != nil {
			return nil, nil, fmt.Errorf("vnfd %q: %w", id, err)
		}
		out = append(out, vnfs...)
		warnings = append(warnings, w...)
	}
	return out, warnings, nil
}

func byID(o obj, key string) map[string]obj {
	m := map[string]obj{}
	v, _ := o.get(key)
	for _, e := range asList(v) {
		if c, ok := asObj(e); ok {
			if id := c.str("id"); id != "" {
				m[id] = c
			}
		}
	}
	return m
}

func convertVNFD(id string, vnfd obj) ([]inventory.VNF, []string, error) {
	vcds := byID(vnfd, "virtual-compute-desc")
	imgs := byID(vnfd, "sw-image-desc")
	product := vnfd.str("product-name")
	if product == "" {
		product = id
	}
	vdusRaw, _ := vnfd.get("vdu")
	vdus := asList(vdusRaw)
	if len(vdus) == 0 {
		return nil, nil, errors.New("no vdu entries")
	}
	var out []inventory.VNF
	var warnings []string
	for j, r := range vdus {
		vdu, ok := asObj(r)
		if !ok {
			return nil, nil, fmt.Errorf("vdu[%d]: expected a mapping", j)
		}
		vduID := vdu.str("id")
		if vduID == "" {
			return nil, nil, fmt.Errorf("vdu[%d]: missing id", j)
		}
		v := inventory.VNF{Name: id + "/" + vduID, Type: product}

		if ref := firstRef(vdu, "sw-image-desc"); ref != "" {
			if img, ok := imgs[ref]; ok {
				v.Image = img.str("name", "image")
				v.GuestOS = img.str("operating-system")
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: sw-image-desc %q not defined", v.Name, ref))
			}
		}
		if ref := firstRef(vdu, "virtual-compute-desc"); ref != "" {
			if vcd, ok := vcds[ref]; ok {
				if cpu := vcd.child("virtual-cpu"); cpu != nil {
					if n, ok := cpu.num("num-virtual-cpu"); ok {
						v.VCPUs = intPtr(n)
					}
					if pin := cpu.child("pinning"); pin != nil {
						switch strings.ToLower(pin.str("policy")) {
						case "static", "dedicated":
							v.CPUPolicy = "dedicated"
						case "dynamic", "shared":
							v.CPUPolicy = "shared"
						}
					}
				}
				if mem := vcd.child("virtual-memory"); mem != nil {
					v.MemPageSize = normalisePageSize(mem.str("mempage-size"))
				}
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: virtual-compute-desc %q not defined", v.Name, ref))
			}
		}
		v.Interfaces = vduInterfaces(vdu)
		v.DriverModel = driverModelFor(v.Interfaces)
		out = append(out, v)
	}
	return out, warnings, nil
}

// firstRef reads a leaf or leaf-list reference.
func firstRef(o obj, key string) string {
	v, ok := o.get(key)
	if !ok {
		return ""
	}
	if l := asList(v); l != nil {
		if len(l) == 0 {
			return ""
		}
		v = l[0]
	}
	return obj{"v": v}.str("v")
}

func vduInterfaces(vdu obj) []inventory.Interface {
	v, ok := vdu.get("int-cpd")
	if !ok {
		return nil // not reported
	}
	ifaces := []inventory.Interface{}
	for _, r := range asList(v) {
		cpd, ok := asObj(r)
		if !ok {
			continue
		}
		it := inventory.Interface{Name: cpd.str("id")}
		reqs, _ := cpd.get("virtual-network-interface-requirement")
		for _, rr := range asList(reqs) {
			req, ok := asObj(rr)
			if !ok {
				continue
			}
			if vi := req.child("virtual-interface"); vi != nil {
				it.Type = mapVirtualInterface(vi.str("type"))
				break
			}
		}
		if it.Name != "" {
			ifaces = append(ifaces, it)
		}
	}
	return ifaces
}

func mapVirtualInterface(t string) string {
	switch strings.ToUpper(strings.TrimSpace(t)) {
	case "PARAVIRT", "VIRTIO", "OM-MGMT":
		return "virtio"
	case "SR-IOV":
		return "sriov-vf"
	case "PCI-PASSTHROUGH":
		return "pci-passthrough"
	case "":
		return ""
	}
	return strings.ToLower(t) // e1000, rtl8139, pcnet
}

// driverModelFor summarises interface types into the VNF driver model:
// an emulated/vendor NIC wins, then virtio, then SR-IOV; "" if any is unknown.
func driverModelFor(ifaces []inventory.Interface) string {
	if len(ifaces) == 0 {
		return ""
	}
	model := ""
	for _, it := range ifaces {
		switch it.Type {
		case "":
			return ""
		case "virtio":
			if model == "" || model == "sriov-vf" || model == "pci-passthrough" {
				model = "virtio"
			}
		case "sriov-vf", "pci-passthrough":
			if model == "" {
				model = "sriov-vf"
			}
		default:
			return it.Type
		}
	}
	return model
}
