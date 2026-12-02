package rules

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	driverSpec = spec{
		id: "vnf-guest-001", category: "NFV / Guest",
		titleOK:    "VNFs use VirtIO or SR-IOV VF drivers",
		titleIssue: "Vendor paravirtual or unknown VNF drivers",
		okFix:      "No action required.",
		fix:        "Run a GuestKit offline scan and convert vendor paravirtual drivers (vmxnet3, pvscsi, e1000) to VirtIO before first boot on FluxVM. Report driver_model for every VNF.",
	}
	osSpec = spec{
		id: "vnf-os-001", category: "NFV / Guest",
		titleOK:    "VNF guest operating systems supported",
		titleIssue: "VNF guest OS needs review",
		okFix:      "No action required.",
		fix:        "Confirm the guest OS has VirtIO drivers and a vendor support statement for KVM-based platforms; report guest_os for every VNF.",
	}
	securitySpec = spec{
		id: "vnf-security-001", category: "NFV / Guest",
		titleOK:    "TPM and Secure Boot present for all VNFs",
		titleIssue: "TPM / Secure Boot gaps on VNFs",
		okFix:      "No action required.",
		fix:        "Enable a virtual TPM (vTPM) and UEFI Secure Boot on the VNF, or document a compensating control. Required where compliance_required is set.",
	}
	depsSpec = spec{
		id: "vnf-deps-001", category: "NFV / Dependencies",
		titleOK:    "VNF dependencies resolved into migration waves",
		titleIssue: "VNF dependency problems",
		okFix:      "Migrate in the suggested wave order.",
		fix:        "Declare every depends_on target as a VNF in the inventory and break circular dependencies so a migration order exists.",
	}
)

// Linux families FluxVM guests are expected to run; Windows and unknown OSes get Review.
var supportedGuestOS = regexp.MustCompile(`(?i)\b(rhel|red ?hat|rocky|alma|centos|oracle linux|ubuntu|debian|sles|suse|fedora|wind river|linux)\b`)

type driverClass int

const (
	driverUnknown driverClass = iota
	driverVirtio
	driverVendor
)

func classifyDriver(model string) driverClass {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case m == "":
		return driverUnknown
	case strings.HasPrefix(m, "virtio"), strings.HasPrefix(m, "sriov"), m == "passthrough", m == "vf":
		return driverVirtio
	case strings.Contains(m, "vmxnet"), strings.Contains(m, "pvscsi"), strings.Contains(m, "vendor"),
		strings.Contains(m, "paravirtual"), strings.Contains(m, "e1000"), strings.Contains(m, "pv"):
		return driverVendor
	}
	return driverUnknown
}

func vnfRules(c *context) []report.Finding {
	vnfs := c.inv.VNFs
	if len(vnfs) == 0 {
		return []report.Finding{
			driverSpec.notReported("VNFs"),
			osSpec.notReported("VNFs"),
			securitySpec.notReported("VNFs"),
			depsSpec.notReported("VNFs"),
		}
	}
	drv, gos, sec := newCheck(), newCheck(), newCheck()
	for _, v := range vnfs {
		switch classifyDriver(v.DriverModel) {
		case driverVendor:
			drv.flag(report.Review, v.Name, fmt.Sprintf("vendor paravirtual driver model %q", v.DriverModel))
		case driverUnknown:
			if strings.TrimSpace(v.DriverModel) == "" {
				drv.flag(report.Review, v.Name, "driver model not reported")
			} else {
				drv.flag(report.Review, v.Name, fmt.Sprintf("unrecognised driver model %q", v.DriverModel))
			}
		}

		switch {
		case strings.TrimSpace(v.GuestOS) == "":
			gos.flag(report.Review, v.Name, "guest OS not reported")
		case !supportedGuestOS.MatchString(v.GuestOS):
			gos.flag(report.Review, v.Name, fmt.Sprintf("guest OS %q is not a recognised Linux distribution", v.GuestOS))
		}

		var gaps []string
		gapSev := report.Review
		for _, f := range []struct {
			name string
			val  *bool
		}{{"TPM", v.TPM}, {"Secure Boot", v.SecureBoot}} {
			switch {
			case f.val == nil:
				gaps = append(gaps, f.name+" not reported")
			case !*f.val:
				gaps = append(gaps, f.name+" disabled")
				if v.ComplianceRequired {
					gapSev = report.Blocked
				}
			}
		}
		if len(gaps) > 0 {
			msg := strings.Join(gaps, ", ")
			if gapSev == report.Blocked {
				msg += " (compliance required)"
			}
			sec.flag(gapSev, v.Name, msg)
		}
	}
	n := len(vnfs)
	deps, waves := dependencyCheck(c)
	return []report.Finding{
		driverSpec.build(drv, fmt.Sprintf("All %d VNF(s) use VirtIO or SR-IOV VF drivers.", n), ""),
		osSpec.build(gos, fmt.Sprintf("All %d VNF(s) run a recognised Linux guest OS.", n), ""),
		securitySpec.build(sec, fmt.Sprintf("All %d VNF(s) report both TPM and Secure Boot enabled.", n), ""),
		depsSpec.build(deps, fmt.Sprintf("%s have no unresolved dependencies.", plural(n, "VNF", "VNFs")), waves),
	}
}

// dependencyCheck validates depends_on references and orders VNFs into
// migration waves (dependencies first).
func dependencyCheck(c *context) (*check, string) {
	chk := newCheck()
	known := map[string]bool{}
	for _, v := range c.inv.VNFs {
		known[v.Name] = true
	}
	remaining := map[string]map[string]bool{} // vnf -> unresolved known deps
	for _, v := range c.inv.VNFs {
		deps := map[string]bool{}
		for _, d := range v.DependsOn {
			if !known[d] {
				chk.flag(report.Review, v.Name, fmt.Sprintf("depends on %q, which is not in the inventory", d))
				continue
			}
			deps[d] = true
		}
		remaining[v.Name] = deps
	}

	var waves []string
	for len(remaining) > 0 {
		var wave []string
		for _, v := range c.inv.VNFs { // inventory order keeps output stable
			if deps, ok := remaining[v.Name]; ok && len(deps) == 0 {
				wave = append(wave, v.Name)
			}
		}
		if len(wave) == 0 {
			break
		}
		for _, name := range wave {
			delete(remaining, name)
		}
		for _, deps := range remaining {
			for _, name := range wave {
				delete(deps, name)
			}
		}
		waves = append(waves, fmt.Sprintf("Wave %d: %s", len(waves)+1, strings.Join(wave, ", ")))
	}
	if len(remaining) > 0 {
		for _, v := range c.inv.VNFs {
			if _, stuck := remaining[v.Name]; stuck {
				chk.flag(report.Blocked, v.Name, "in or behind a circular dependency; no migration order exists")
			}
		}
	}
	note := ""
	if len(waves) > 0 {
		note = "Suggested migration order — " + strings.Join(waves, "; ") + "."
	}
	return chk, note
}
