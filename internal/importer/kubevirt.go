package importer

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

// KubeVirt converts KubeVirt / Kubernetes exports into an inventory. Each
// input may be JSON or YAML (multi-document allowed) holding
// VirtualMachine, VirtualMachineInstance or Node objects, or lists of them
// (`kubectl get vm,vmi,nodes -A -o yaml`).
//
// Mapped:
//   - VM / VMI: metadata.name -> name; domain CPU sockets x cores x threads ->
//     vcpus; dedicatedCpuPlacement -> cpu_policy dedicated (else shared);
//     memory.guest or resources.requests.memory -> memory_mb;
//     memory.hugepages.pageSize -> mem_page_size; firmware.bootloader
//     (efi.secureBoot, default true / bios) -> secure_boot; devices.tpm ->
//     tpm; interfaces (sriov binding -> sriov-vf, otherwise model, default
//     virtio) -> interfaces and driver_model.
//   - VMI only: status.nodeName -> host; AgentConnected condition ->
//     guest_agent qemu-guest-agent and guest_agent_running; status.guestOSInfo
//     -> guest_os. A VMI overrides its VM's fields.
//   - Node: name; capacity cpu -> logical_cpus, memory -> memory_mb,
//     hugepages-1Gi / hugepages-2Mi -> huge page counts; nodeInfo.kernelVersion;
//     label topology.kubernetes.io/zone -> site; platform "KubeVirt".
//
// Kubernetes does not expose NIC capabilities, NUMA layout or kernel
// parameters through these objects, so those stay unreported.
func KubeVirt(estate string, inputs [][]byte) (*inventory.Inventory, []string, error) {
	var objs []obj
	for i, data := range inputs {
		o, err := decodeKubeObjects(data)
		if err != nil {
			return nil, nil, fmt.Errorf("input %d: %w", i+1, err)
		}
		objs = append(objs, o...)
	}
	inv := &inventory.Inventory{SchemaVersion: inventory.SchemaVersion, Estate: estate, SourcePlatform: "KubeVirt"}
	var warnings []string
	vnfIdx := map[string]int{}
	nsOf := map[string]string{} // VM name -> namespace of the first object with it
	renamed := map[string]bool{}
	vmi := map[string]bool{}
	hostSeen := map[string]bool{}
	for _, o := range objs {
		kind := o.str("kind")
		md := o.child("metadata")
		name := md.str("name")
		if name == "" {
			warnings = append(warnings, fmt.Sprintf("%s without metadata.name skipped", firstNonEmptyStr(kind, "object")))
			continue
		}
		switch kind {
		case "Node":
			if hostSeen[name] {
				continue
			}
			hostSeen[name] = true
			inv.Hosts = append(inv.Hosts, kubeNode(name, o))
		case "VirtualMachine", "VirtualMachineInstance":
			ns := md.str("namespace")
			key := name
			if prev, ok := nsOf[name]; !ok {
				nsOf[name] = ns
			} else if prev != ns {
				key = name + "." + ns
				if !renamed[key] {
					renamed[key] = true
					warnings = append(warnings, fmt.Sprintf("%s exists in namespaces %s and %s; the second is named %s", name, prev, ns, key))
				}
			}
			i, ok := vnfIdx[key]
			if !ok {
				i = len(inv.VNFs)
				vnfIdx[key] = i
				inv.VNFs = append(inv.VNFs, inventory.VNF{Name: key})
			} else if kind == "VirtualMachine" && vmi[key] {
				continue // the running instance is more precise
			}
			spec := o.child("spec")
			if kind == "VirtualMachine" {
				spec = spec.child("template").child("spec")
			} else {
				vmi[key] = true
			}
			w := kubeDomain(&inv.VNFs[i], spec)
			warnings = append(warnings, w...)
			if kind == "VirtualMachineInstance" {
				kubeVMIStatus(&inv.VNFs[i], o.child("status"))
			}
		case "":
			warnings = append(warnings, fmt.Sprintf("%s: object without kind skipped", name))
		default:
			// Pods, Services, DataVolumes, ... are not part of the assessment.
		}
	}
	if len(inv.Hosts) == 0 && len(inv.VNFs) == 0 {
		return nil, nil, errors.New("no VirtualMachine, VirtualMachineInstance or Node objects found")
	}
	return inv, warnings, nil
}

func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// decodeKubeObjects reads JSON or (multi-document) YAML and flattens lists.
func decodeKubeObjects(data []byte) ([]obj, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var out []obj
	docs := 0
	for {
		var v any
		err := dec.Decode(&v)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid YAML/JSON: %w", err)
		}
		if v == nil {
			continue
		}
		docs++
		o, ok := asObj(v)
		if !ok {
			if l := asList(v); l != nil {
				out = append(out, objList(l)...)
				continue
			}
			return nil, errors.New("expected Kubernetes objects")
		}
		if items, ok := o.get("items"); ok {
			out = append(out, objList(asList(items))...)
			continue
		}
		out = append(out, o)
	}
	if docs == 0 {
		return nil, errors.New("input is empty")
	}
	return out, nil
}

func objList(l []any) []obj {
	var out []obj
	for _, it := range l {
		if o, ok := asObj(it); ok {
			out = append(out, o)
		}
	}
	return out
}

// quantityBytes parses a Kubernetes resource quantity ("8Gi", "512M", "1e9",
// "2048Ki", 4) into bytes.
func quantityBytes(v any) (*big.Int, bool) {
	var s string
	switch q := v.(type) {
	case string:
		s = strings.TrimSpace(q)
	case int:
		return big.NewInt(int64(q)), q >= 0
	case float64:
		if q < 0 {
			return nil, false
		}
		f := new(big.Float).SetFloat64(q)
		n, _ := f.Int(nil)
		return n, true
	default:
		return nil, false
	}
	suffixes := []struct {
		s string
		m int64
	}{
		{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"Pi", 1 << 50},
		{"k", 1e3}, {"K", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}, {"P", 1e15},
	}
	mult := int64(1)
	for _, sf := range suffixes {
		if strings.HasSuffix(s, sf.s) {
			s, mult = strings.TrimSuffix(s, sf.s), sf.m
			break
		}
	}
	f, ok := new(big.Float).SetString(s)
	if !ok || f.Sign() < 0 {
		return nil, false
	}
	f.Mul(f, new(big.Float).SetInt64(mult))
	n, _ := f.Int(nil)
	return n, true
}

func quantityMiB(v any) (int, bool) {
	b, ok := quantityBytes(v)
	if !ok {
		return 0, false
	}
	return int(new(big.Int).Div(b, big.NewInt(1<<20)).Int64()), true
}

// cpuCount parses a CPU quantity ("64", "63500m") into whole CPUs.
func cpuCount(v any) (int, bool) {
	if s, ok := v.(string); ok && strings.HasSuffix(s, "m") {
		n, ok := parseInt(strings.TrimSuffix(s, "m"))
		return n / 1000, ok
	}
	o := obj{"v": v}
	return o.num("v")
}

func kubeNode(name string, o obj) inventory.Host {
	h := inventory.Host{Name: name, Platform: "KubeVirt"}
	md := o.child("metadata")
	if labels := md.child("labels"); labels != nil {
		h.Site = labels.str("topology.kubernetes.io/zone")
	}
	st := o.child("status")
	cap := st.child("capacity")
	if v, ok := cap.get("cpu"); ok {
		if n, ok := cpuCount(v); ok {
			h.LogicalCPUs = intPtr(n)
		}
	}
	if v, ok := cap.get("memory"); ok {
		if n, ok := quantityMiB(v); ok {
			h.MemoryMB = intPtr(n)
		}
	}
	var hp inventory.Hugepages
	if v, ok := cap.get("hugepages-1Gi"); ok {
		if n, ok := quantityMiB(v); ok {
			hp.Count1G = intPtr(n / 1024)
		}
	}
	if v, ok := cap.get("hugepages-2Mi"); ok {
		if n, ok := quantityMiB(v); ok {
			hp.Count2M = intPtr(n / 2)
		}
	}
	if hp.Count1G != nil || hp.Count2M != nil {
		h.Hugepages = &hp
	}
	h.KernelVersion = st.child("nodeInfo").str("kernelVersion")
	return h
}

func kubeDomain(v *inventory.VNF, spec obj) []string {
	dom := spec.child("domain")
	if dom == nil {
		return []string{fmt.Sprintf("%s: no spec.domain; sizing not mapped", v.Name)}
	}
	cpu := dom.child("cpu")
	if cpu != nil {
		total := 1
		found := false
		for _, k := range []string{"sockets", "cores", "threads"} {
			if n, ok := cpu.num(k); ok && n > 0 {
				total *= n
				found = true
			}
		}
		if found {
			v.VCPUs = intPtr(total)
		}
		if b, ok := cpu.get("dedicatedCpuPlacement"); ok {
			if bv, isBool := b.(bool); isBool && bv {
				v.CPUPolicy = "dedicated"
			} else {
				v.CPUPolicy = "shared"
			}
		} else {
			v.CPUPolicy = "shared"
		}
	} else {
		v.CPUPolicy = "shared"
	}
	if v.VCPUs == nil {
		// KubeVirt derives vCPUs from resources when domain.cpu is absent.
		if lim, ok := dom.child("resources").child("requests").get("cpu"); ok {
			if n, ok := cpuCount(lim); ok && n > 0 {
				v.VCPUs = intPtr(n)
			}
		}
	}
	mem := dom.child("memory")
	if g, ok := mem.get("guest"); ok {
		if n, ok := quantityMiB(g); ok {
			v.MemoryMB = intPtr(n)
		}
	} else if r, ok := dom.child("resources").child("requests").get("memory"); ok {
		if n, ok := quantityMiB(r); ok {
			v.MemoryMB = intPtr(n)
		}
	}
	if ps := mem.child("hugepages").str("pageSize"); ps != "" {
		v.MemPageSize = normalisePageSize(strings.TrimSuffix(strings.TrimSuffix(ps, "i"), "B"))
	}
	boot := dom.child("firmware").child("bootloader")
	switch {
	case boot == nil:
		v.SecureBoot = boolPtr(false) // KubeVirt defaults to BIOS
	case boot.child("efi") != nil || hasKey(boot, "efi"):
		sb := true // efi.secureBoot defaults to true
		if b, ok := boot.child("efi").get("secureBoot"); ok {
			if bv, isBool := b.(bool); isBool {
				sb = bv
			}
		}
		v.SecureBoot = boolPtr(sb)
	default:
		v.SecureBoot = boolPtr(false)
	}
	dev := dom.child("devices")
	v.TPM = boolPtr(hasKey(dev, "tpm"))
	v.Interfaces = nil
	for _, raw := range asList(mustGet(dev, "interfaces")) {
		iface, ok := asObj(raw)
		if !ok {
			continue
		}
		it := inventory.Interface{Name: iface.str("name")}
		switch {
		case hasKey(iface, "sriov"):
			it.Type = "sriov-vf"
		case iface.str("model") != "":
			it.Type = strings.ToLower(iface.str("model"))
		default:
			it.Type = "virtio"
		}
		v.Interfaces = append(v.Interfaces, it)
	}
	v.DriverModel = driverModelFor(v.Interfaces)
	return nil
}

func hasKey(o obj, k string) bool {
	if o == nil {
		return false
	}
	_, ok := o[k]
	return ok
}

func mustGet(o obj, k string) any {
	if o == nil {
		return nil
	}
	v, _ := o.get(k)
	return v
}

func kubeVMIStatus(v *inventory.VNF, st obj) {
	if st == nil {
		return
	}
	if n := st.str("nodeName"); n != "" {
		v.Host = n
	}
	// AgentConnected appears once qemu-guest-agent has connected; without it,
	// whether an agent is installed is unknown, so nothing is mapped.
	for _, raw := range asList(mustGet(st, "conditions")) {
		c, ok := asObj(raw)
		if !ok || c.str("type") != "AgentConnected" {
			continue
		}
		v.GuestAgent = "qemu-guest-agent"
		v.GuestAgentRunning = boolPtr(strings.EqualFold(c.str("status"), "True"))
	}
	if gi := st.child("guestOSInfo"); gi != nil {
		os := gi.str("prettyName")
		if os == "" {
			os = strings.TrimSpace(gi.str("name") + " " + gi.str("version"))
		}
		if os != "" {
			v.GuestOS = os
		}
	}
}
