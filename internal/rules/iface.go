package rules

import "strings"

type ifaceKind int

const (
	ifaceOther ifaceKind = iota
	ifaceVirtio
	ifaceVF        // SR-IOV virtual function (incl. OpenStack direct/macvtap/vdpa)
	ifacePF        // PCI passthrough of a whole device
	ifaceVhostUser // OVS-DPDK / vhost-user
)

func classifyIface(t string) ifaceKind {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "virtio", "virtio-net", "normal", "paravirt":
		return ifaceVirtio
	case "sriov-vf", "sriov", "sr-iov", "vf", "direct", "macvtap", "vdpa", "virtio-forwarder":
		return ifaceVF
	case "pci-passthrough", "passthrough", "direct-physical", "pci":
		return ifacePF
	case "vhost-user", "vhostuser", "dpdkvhostuser":
		return ifaceVhostUser
	}
	return ifaceOther
}

// localityMatters reports whether the interface is backed by a physical
// device (or a host PMD) whose NUMA node matters for the guest.
func (k ifaceKind) localityMatters() bool {
	return k == ifaceVF || k == ifacePF || k == ifaceVhostUser
}
