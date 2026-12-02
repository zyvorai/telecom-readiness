package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

// AnsibleFile is one Ansible facts document.
type AnsibleFile struct {
	Name string // file name; the host name fallback for `--tree` output
	Data []byte
}

// adhocRe matches the ad-hoc output header `host | SUCCESS => {`.
var adhocRe = regexp.MustCompile(`(?m)^(\S+)\s*\|\s*(SUCCESS|CHANGED)\s*=>\s*\{`)

// Ansible converts gathered facts (the setup module) into hosts. Accepted:
//   - `ansible all -m setup --tree DIR` files ({"ansible_facts": {...}}),
//   - a single facts object (with or without the ansible_facts wrapper),
//   - a hostvars-style map {"host": {"ansible_facts": {...}}, ...},
//   - saved ad-hoc output (`host | SUCCESS => {...}` blocks).
//
// Mapped: hostname, processor model, processor_count -> sockets,
// processor_count x processor_cores -> cores, processor_threads_per_core ->
// smt_enabled, processor_vcpus -> logical_cpus, memtotal_mb -> memory_mb,
// kernel -> kernel_version, proc_cmdline/cmdline -> kernel_cmdline (which
// fills isolcpus, nohz_full, rcu_nocbs, huge pages, C-states and IOMMU), and
// physical interfaces (those with a pciid) -> NICs with driver (module), mtu
// and speed. Facts carry no SR-IOV, DPDK or NUMA details; those stay
// unreported.
func Ansible(estate string, files []AnsibleFile) (*inventory.Inventory, []string, error) {
	if len(files) == 0 {
		return nil, nil, errors.New("no facts files given")
	}
	inv := &inventory.Inventory{SchemaVersion: inventory.SchemaVersion, Estate: estate, SourcePlatform: "Linux"}
	var warnings []string
	seen := map[string]bool{}
	for _, f := range files {
		hosts, err := ansibleDocs(f)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		for _, hf := range hosts {
			h, w := ansibleHost(hf.name, hf.named, hf.facts)
			warnings = append(warnings, w...)
			if h.Name == "" {
				warnings = append(warnings, fmt.Sprintf("%s: facts without a host name skipped", f.Name))
				continue
			}
			if seen[h.Name] {
				warnings = append(warnings, fmt.Sprintf("%s: duplicate host %q skipped", f.Name, h.Name))
				continue
			}
			seen[h.Name] = true
			inv.Hosts = append(inv.Hosts, h)
		}
	}
	if len(inv.Hosts) == 0 {
		return nil, nil, errors.New("no hosts found in the facts")
	}
	return inv, warnings, nil
}

type hostFacts struct {
	name  string // inventory host name (ad-hoc / hostvars) or file name
	named bool   // name is the Ansible inventory name and wins over facts
	facts obj
}

func ansibleDocs(f AnsibleFile) ([]hostFacts, error) {
	data := bytes.TrimSpace(bytes.TrimPrefix(f.Data, []byte("\xef\xbb\xbf")))
	if len(data) == 0 {
		return nil, errors.New("file is empty")
	}
	if locs := adhocRe.FindAllSubmatchIndex(data, -1); len(locs) > 0 {
		var out []hostFacts
		for _, loc := range locs {
			name := string(data[loc[2]:loc[3]])
			start := loc[1] - 1 // the opening brace
			dec := json.NewDecoder(bytes.NewReader(data[start:]))
			var v map[string]any
			if err := dec.Decode(&v); err != nil {
				return nil, fmt.Errorf("ad-hoc output for %s: invalid JSON: %w", name, err)
			}
			out = append(out, hostFacts{name: name, named: true, facts: unwrapFacts(obj(v))})
		}
		return out, nil
	}
	v, err := decodeJSON(data)
	if err != nil {
		return nil, err
	}
	o, ok := asObj(v)
	if !ok {
		return nil, errors.New("expected a JSON object")
	}
	if isFacts(o) {
		base := f.Name
		if i := strings.LastIndexAny(base, `/\`); i >= 0 {
			base = base[i+1:]
		}
		base = strings.TrimSuffix(base, ".json")
		return []hostFacts{{name: base, facts: unwrapFacts(o)}}, nil
	}
	// hostvars-style map: host -> facts.
	keys := make([]string, 0, len(o))
	for k := range o {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []hostFacts
	for _, k := range keys {
		if c, ok := asObj(o[k]); ok && isFacts(c) {
			out = append(out, hostFacts{name: k, named: true, facts: unwrapFacts(c)})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no Ansible facts found (expected setup module output)")
	}
	return out, nil
}

func isFacts(o obj) bool {
	if _, ok := o["ansible_facts"]; ok {
		return true
	}
	for _, k := range []string{"ansible_hostname", "ansible_kernel", "ansible_processor", "ansible_memtotal_mb"} {
		if _, ok := o[k]; ok {
			return true
		}
	}
	return false
}

func unwrapFacts(o obj) obj {
	if c := o.child("ansible_facts"); c != nil {
		return c
	}
	return o
}

// fact looks a fact up with or without the ansible_ prefix.
func fact(o obj, name string) (any, bool) {
	if v, ok := o["ansible_"+name]; ok && v != nil {
		return v, true
	}
	if v, ok := o[name]; ok && v != nil {
		return v, true
	}
	return nil, false
}

func factStr(o obj, name string) string {
	v, ok := fact(o, name)
	if !ok {
		return ""
	}
	return obj{"v": v}.str("v")
}

func factNum(o obj, name string) (int, bool) {
	v, ok := fact(o, name)
	if !ok {
		return 0, false
	}
	return obj{"v": v}.num("v")
}

func ansibleHost(name string, named bool, f obj) (inventory.Host, []string) {
	var warnings []string
	h := inventory.Host{Name: firstNonEmptyStr(factStr(f, "hostname"), name)}
	if named && name != "" {
		h.Name = name
	}
	if d := factStr(f, "distribution"); d != "" {
		h.Platform = strings.TrimSpace(d + " " + factStr(f, "distribution_version"))
	}
	if p, ok := fact(f, "processor"); ok {
		// ["0", "GenuineIntel", "Intel(R) Xeon(R) Gold 6338N CPU @ 2.20GHz", "1", ...]
		for _, it := range asList(p) {
			s, _ := it.(string)
			if s != "" && !isDigits(s) && s != "GenuineIntel" && s != "AuthenticAMD" {
				h.CPU.Model = s
				break
			}
		}
	}
	sockets, sOK := factNum(f, "processor_count")
	if sOK && sockets > 0 {
		h.CPU.Sockets = intPtr(sockets)
	}
	if cores, ok := factNum(f, "processor_cores"); ok && sOK && cores > 0 {
		h.CPU.Cores = intPtr(cores * max(sockets, 1))
	}
	if tpc, ok := factNum(f, "processor_threads_per_core"); ok && tpc > 0 {
		h.SMTEnabled = boolPtr(tpc > 1)
	}
	if n, ok := factNum(f, "processor_vcpus"); ok && n > 0 {
		h.LogicalCPUs = intPtr(n)
	}
	if n, ok := factNum(f, "memtotal_mb"); ok && n > 0 {
		h.MemoryMB = intPtr(n)
	}
	h.KernelVersion = factStr(f, "kernel")
	cl, w := cmdlineFromFacts(f)
	h.KernelCmdline = cl
	warnings = append(warnings, w...)

	if names, ok := fact(f, "interfaces"); ok {
		var ifs []string
		for _, n := range asList(names) {
			if s, ok := n.(string); ok {
				ifs = append(ifs, s)
			}
		}
		sort.Strings(ifs)
		for _, name := range ifs {
			d, ok := fact(f, strings.NewReplacer("-", "_", ".", "_", ":", "_").Replace(name))
			if !ok {
				continue
			}
			nf, ok := asObj(d)
			if !ok || nf.str("pciid") == "" {
				continue // virtual, loopback, bridge, bond, VLAN, ...
			}
			n := inventory.NIC{Name: firstNonEmptyStr(nf.str("device"), name), Driver: nf.str("module")}
			if m, ok := nf.num("mtu"); ok && m > 0 {
				n.MTU = intPtr(m)
			}
			if sp, ok := nf.num("speed"); ok && sp >= 1000 {
				n.SpeedGbps = intPtr(sp / 1000)
			}
			h.NICs = append(h.NICs, n)
		}
	}
	return h, warnings
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// cmdlineFromFacts rebuilds a kernel command line from the proc_cmdline (or
// cmdline) fact. Facts are a dict, so parameter order is lost: huge page
// pools are only reconstructed when a single hugepagesz/hugepages pair is
// present.
func cmdlineFromFacts(f obj) (string, []string) {
	v, ok := fact(f, "proc_cmdline")
	if !ok {
		v, ok = fact(f, "cmdline")
	}
	m, isObj := asObj(v)
	if !ok || !isObj || len(m) == 0 {
		return "", nil
	}
	var warnings []string
	render := func(k string, val any) []string {
		switch x := val.(type) {
		case []any:
			var out []string
			for _, e := range x {
				out = append(out, render1(k, e)...)
			}
			return out
		}
		return render1(k, val)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	_, multiSize := m["hugepagesz"].([]any)
	_, multiCount := m["hugepages"].([]any)
	for _, k := range keys {
		switch k {
		case "BOOT_IMAGE", "root", "default_hugepagesz", "hugepagesz", "hugepages":
			continue
		}
		parts = append(parts, render(k, m[k])...)
	}
	// Huge page parameters go last, in kernel order.
	if multiSize || multiCount {
		warnings = append(warnings, "several hugepagesz/hugepages values on the kernel command line; their pairing is lost in Ansible facts, so huge pages are not mapped")
	} else {
		for _, k := range []string{"default_hugepagesz", "hugepagesz", "hugepages"} {
			if val, ok := m[k]; ok {
				parts = append(parts, render(k, val)...)
			}
		}
	}
	return strings.Join(parts, " "), warnings
}

func render1(k string, e any) []string {
	switch x := e.(type) {
	case bool:
		if x {
			return []string{k}
		}
	case string:
		return []string{k + "=" + x}
	case float64, int:
		return []string{k + "=" + obj{"v": x}.str("v")}
	}
	return nil
}
