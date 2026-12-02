package inventory

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ParseCPUList parses a Linux CPU list such as "2-7,10,12-15". Flag tokens
// used by isolcpus ("managed_irq", "domain", "nohz") are skipped. The
// result is sorted and de-duplicated.
func ParseCPUList(s string) ([]int, error) {
	seen := map[int]bool{}
	for _, tok := range strings.Split(s, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if tok[0] < '0' || tok[0] > '9' {
			continue // isolcpus flag
		}
		lo, hi := tok, tok
		if i := strings.IndexByte(tok, '-'); i >= 0 {
			lo, hi = tok[:i], tok[i+1:]
		}
		a, err1 := strconv.Atoi(lo)
		b, err2 := strconv.Atoi(hi)
		if err1 != nil || err2 != nil || a > b || a < 0 {
			return nil, fmt.Errorf("invalid CPU list element %q", tok)
		}
		if b-a > 1<<16 {
			return nil, fmt.Errorf("CPU range %q too large", tok)
		}
		for c := a; c <= b; c++ {
			seen[c] = true
		}
	}
	out := make([]int, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Ints(out)
	return out, nil
}

// ApplyKernelCmdline fills host fields that were not reported explicitly
// from kernel_cmdline. Explicit fields always win. Absence of a parameter on
// the command line never sets a value (hugepages, for example, can also be
// allocated at runtime), so it does not turn "not reported" into "off".
func (inv *Inventory) ApplyKernelCmdline() {
	for i := range inv.Hosts {
		inv.Hosts[i].applyKernelCmdline()
	}
}

func (h *Host) applyKernelCmdline() {
	if strings.TrimSpace(h.KernelCmdline) == "" {
		return
	}
	var (
		isol, nohz, rcu *string
		smt             *bool
		pageSize        = "2M" // x86 default_hugepagesz
		count1G, count2 *int
		cstate          *int
		iommu           *bool
	)
	setMin := func(v int) {
		if cstate == nil || v < *cstate {
			cstate = &v
		}
	}
	for _, f := range strings.Fields(h.KernelCmdline) {
		key, val, _ := strings.Cut(f, "=")
		switch key {
		case "isolcpus":
			v := val
			isol = &v
		case "nohz_full":
			v := val
			nohz = &v
		case "rcu_nocbs":
			v := val
			rcu = &v
		case "nosmt":
			f := false
			smt = &f
		case "default_hugepagesz", "hugepagesz":
			pageSize = strings.ToUpper(val)
		case "hugepages":
			if n, err := strconv.Atoi(val); err == nil && n >= 0 {
				switch pageSize {
				case "1G", "1024M":
					count1G = &n
				case "2M", "2048K":
					count2 = &n
				}
			}
		case "intel_idle.max_cstate", "processor.max_cstate":
			if n, err := strconv.Atoi(val); err == nil && n >= 0 {
				setMin(n)
			}
		case "idle":
			if val == "poll" {
				setMin(0)
			}
		case "intel_iommu", "amd_iommu", "iommu":
			switch val {
			case "on", "force", "pt":
				if key != "iommu" || val == "force" {
					t := true
					iommu = &t
				}
			case "off":
				f := false
				iommu = &f
			}
		}
	}
	// AMD enables the IOMMU by default unless turned off.
	if iommu == nil {
		m := strings.ToLower(h.CPU.Model)
		if strings.Contains(m, "amd") || strings.Contains(m, "epyc") {
			t := true
			iommu = &t
		}
	}
	if h.Isolcpus == nil {
		h.Isolcpus = isol
	}
	if h.NohzFull == nil {
		h.NohzFull = nohz
	}
	if h.RCUNocbs == nil {
		h.RCUNocbs = rcu
	}
	if h.SMTEnabled == nil {
		h.SMTEnabled = smt
	}
	if (count1G != nil || count2 != nil) && (h.Hugepages == nil || (h.Hugepages.Count1G == nil && h.Hugepages.Count2M == nil)) {
		h.Hugepages = &Hugepages{Count1G: count1G, Count2M: count2}
	}
	if h.MaxCState == nil {
		h.MaxCState = cstate
	}
	if h.IOMMUEnabled == nil {
		h.IOMMUEnabled = iommu
	}
}
