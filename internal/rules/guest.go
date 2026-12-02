package rules

import (
	"fmt"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/report"
)

var (
	agentSpec = spec{
		id: "guest-agent-001", category: "NFV / Guest",
		titleOK:    "QEMU guest agent present and running",
		titleIssue: "Guest agent missing or not KVM-ready",
		okFix:      "No action required.",
		fix:        "Install and enable qemu-guest-agent in each guest (GuestKit can inject it during conversion) and remove VMware Tools after cut-over; it enables graceful shutdown, filesystem freeze for consistent snapshots and IP reporting. Report guest_agent and guest_agent_running.",
	}
	hostComplianceSpec = spec{
		id: "compliance-001", category: "Security / Compliance",
		titleOK:    "Compliance-scoped VNFs land on Secure Boot hosts with TPM 2.0",
		titleIssue: "Host attestation gaps for compliance-scoped VNFs",
		okFix:      "No action required.",
		fix:        "Place compliance_required VNFs only on hosts with UEFI Secure Boot enabled and a TPM 2.0 (for measured boot / remote attestation); report the host's secure_boot and tpm_version.",
	}
)

func guestRules(c *context) []report.Finding {
	if len(c.inv.VNFs) == 0 {
		return []report.Finding{agentSpec.notReported("VNFs"), hostComplianceSpec.notReported("VNFs")}
	}
	return []report.Finding{guestAgent(c), hostCompliance(c)}
}

func guestAgent(c *context) report.Finding {
	chk := newCheck()
	for _, v := range c.inv.VNFs {
		a := strings.ToLower(strings.TrimSpace(v.GuestAgent))
		switch {
		case a == "":
			chk.flag(report.Review, v.Name, "guest agent not reported")
		case a == "none" || a == "-" || a == "no":
			chk.flag(report.Review, v.Name, "no guest agent (no graceful shutdown, fs-freeze or IP reporting)")
		case strings.Contains(a, "vmware") || strings.Contains(a, "open-vm-tools") || a == "vmtools":
			chk.flag(report.Review, v.Name, "VMware Tools; replace with qemu-guest-agent during conversion")
		case strings.Contains(a, "qemu-guest-agent") || a == "qemu-ga" || a == "qga":
			switch {
			case v.GuestAgentRunning == nil:
				chk.flag(report.Review, v.Name, "qemu-guest-agent installed; running state not reported")
			case !*v.GuestAgentRunning:
				chk.flag(report.Review, v.Name, "qemu-guest-agent installed but not running")
			}
		default:
			chk.flag(report.Review, v.Name, fmt.Sprintf("unrecognised guest agent %q", v.GuestAgent))
		}
	}
	return agentSpec.build(chk, fmt.Sprintf("All %s run qemu-guest-agent.", plural(len(c.inv.VNFs), "VNF", "VNFs")), "")
}

func hostCompliance(c *context) report.Finding {
	chk := newCheck()
	n := 0
	for _, v := range c.inv.VNFs {
		if !v.ComplianceRequired {
			continue
		}
		n++
		if v.Host == "" {
			chk.flag(report.Review, v.Name, "compliance-scoped VNF has no host placement")
			continue
		}
		h := c.hosts[v.Host]
		if h == nil {
			chk.flag(report.Review, v.Name, fmt.Sprintf("host %q not in the inventory", v.Host))
			continue
		}
		switch {
		case h.SecureBoot == nil:
			chk.flag(report.Review, h.Name, "host Secure Boot not reported (runs compliance-scoped "+v.Name+")")
		case !*h.SecureBoot:
			chk.flag(report.Blocked, h.Name, "host Secure Boot off (runs compliance-scoped "+v.Name+")")
		}
		switch t := strings.ToLower(strings.TrimSpace(h.TPMVersion)); t {
		case "":
			chk.flag(report.Review, h.Name, "host TPM not reported")
		case "none", "no", "-":
			chk.flag(report.Blocked, h.Name, "host has no TPM; measured boot/attestation impossible")
		case "2", "2.0":
		case "1.2":
			chk.flag(report.Review, h.Name, "host TPM 1.2 (SHA-1 only); TPM 2.0 recommended for attestation")
		default:
			chk.flag(report.Review, h.Name, fmt.Sprintf("unrecognised TPM version %q", h.TPMVersion))
		}
	}
	if n == 0 {
		return hostComplianceSpec.build(chk, "No VNF is marked compliance_required.", "")
	}
	return hostComplianceSpec.build(chk, fmt.Sprintf("Hosts of %s have Secure Boot on and TPM 2.0.", plural(n, "compliance-scoped VNF", "compliance-scoped VNFs")), "")
}
