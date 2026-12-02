package rules

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	kernelSpec = spec{
		id: "ebpf-001", category: "Observability",
		titleOK:    "eBPF ready for Netra",
		titleIssue: "eBPF kernel prerequisites not met for Netra",
		okFix:      "Deploy Netra after migration for telco-grade observability.",
		fix:        "Run Linux 5.10+ with BTF (CONFIG_DEBUG_INFO_BTF=y, /sys/kernel/btf/vmlinux). Report kernel_version and btf_present for every host.",
	}
	capSpec = spec{
		id: "ebpf-002", category: "Observability",
		titleOK:    "eBPF capabilities available for Netra",
		titleIssue: "eBPF capabilities incomplete for Netra",
		okFix:      "No action required.",
		fix:        "Allow Netra's loader CAP_BPF (or CAP_SYS_ADMIN) and enable XDP and tc/clsact hooks. Report ebpf_capabilities (bpf, xdp, tc) for every host.",
	}
)

// Minimum kernel for Netra: 5.10 (BTF/CO-RE, ring buffer, LTS). Below
// 4.18 eBPF is too limited to assess further and is Blocked.
const (
	netraMinMajor, netraMinMinor         = 5, 10
	blockedBelowMajor, blockedBelowMinor = 4, 18
)

var kernelRe = regexp.MustCompile(`^\s*v?(\d+)\.(\d+)`)

// Capabilities Netra needs. "cap_sys_admin" also satisfies "bpf".
var requiredCaps = []string{"bpf", "xdp", "tc"}

func ebpfRules(c *context) []report.Finding {
	if len(c.inv.Hosts) == 0 {
		return []report.Finding{kernelSpec.notReported("hosts"), capSpec.notReported("hosts")}
	}
	kern, caps := newCheck(), newCheck()
	for _, h := range c.inv.Hosts {
		sev, msg := hostKernel(h.KernelVersion, h.BTFPresent)
		kern.flag(sev, h.Name, msg)

		if h.EBPFCapabilities == nil {
			caps.flag(report.Review, h.Name, "eBPF capabilities not reported")
			continue
		}
		have := map[string]bool{}
		for _, cp := range h.EBPFCapabilities {
			cp = strings.ToLower(strings.TrimSpace(cp))
			cp = strings.TrimPrefix(cp, "cap_")
			have[cp] = true
		}
		if have["sys_admin"] {
			have["bpf"] = true
		}
		var missing []string
		for _, r := range requiredCaps {
			if !have[r] {
				missing = append(missing, r)
			}
		}
		if len(missing) > 0 {
			caps.flag(report.Review, h.Name, "missing "+strings.Join(missing, ", "))
		}
	}
	n := len(c.inv.Hosts)
	return []report.Finding{
		kernelSpec.build(kern, fmt.Sprintf("All %d host(s) run kernel >= %d.%d with BTF. Suitable for Netra real-time connection monitoring and emergency control.", n, netraMinMajor, netraMinMinor), ""),
		capSpec.build(caps, fmt.Sprintf("All %d host(s) expose bpf, xdp and tc.", n), ""),
	}
}

// hostKernel returns the severity and message ("" when Ready) for one host.
func hostKernel(version string, btf *bool) (report.Severity, string) {
	if strings.TrimSpace(version) == "" {
		return report.Review, "kernel version not reported"
	}
	m := kernelRe.FindStringSubmatch(version)
	if m == nil {
		return report.Review, fmt.Sprintf("kernel version %q not recognised", version)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	before := func(maj, min int) bool { return major < maj || (major == maj && minor < min) }
	switch {
	case before(blockedBelowMajor, blockedBelowMinor):
		return report.Blocked, fmt.Sprintf("kernel %s is too old for eBPF-based Netra (need >= %d.%d)", version, netraMinMajor, netraMinMinor)
	case before(netraMinMajor, netraMinMinor):
		return report.Review, fmt.Sprintf("kernel %s is older than %d.%d; verify vendor eBPF/BTF backports or upgrade", version, netraMinMajor, netraMinMinor)
	case btf == nil:
		return report.Review, fmt.Sprintf("kernel %s but BTF presence not reported", version)
	case !*btf:
		return report.Review, fmt.Sprintf("kernel %s without BTF (CO-RE programs cannot load)", version)
	}
	return report.Ready, ""
}
