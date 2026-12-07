package safe

import "net/netip"

// metadataAddrs lists the instance metadata, credential and host agent endpoints of cloud platforms.
var metadataAddrs = map[netip.Addr]struct{}{
	netip.MustParseAddr("169.254.169.254"):    {}, // AWS, Azure, Google Cloud, Oracle and others
	netip.MustParseAddr("169.254.170.2"):      {}, // AWS ECS
	netip.MustParseAddr("169.254.170.23"):     {}, // AWS EKS
	netip.MustParseAddr("fd00:ec2::254"):      {}, // AWS
	netip.MustParseAddr("fd00:ec2::23"):       {}, // AWS EKS
	netip.MustParseAddr("168.63.129.16"):      {}, // Azure WireServer
	netip.MustParseAddr("fd20:ce::254"):       {}, // Google Cloud
	netip.MustParseAddr("fe80::a9fe:a9fe"):    {}, // OpenStack
	netip.MustParseAddr("169.254.42.42"):      {}, // Scaleway
	netip.MustParseAddr("fd00:42::42"):        {}, // Scaleway
	netip.MustParseAddr("169.254.0.23"):       {}, // Tencent Cloud
	netip.MustParseAddr("100.100.100.200"):    {}, // Alibaba Cloud
	netip.MustParseAddr("fd00:c1::a9fe:a9fe"): {}, // Oracle Cloud
	netip.MustParseAddr("fd00:a9fe:a9fe::1"):  {}, // Akamai (Linode)
}

// IsMetadataAddr reports whether addr is a cloud metadata, credential or host agent address, also with a zone, in its
// IPv4-mapped, IPv4-compatible or IPv4-translated form, or embedded in a NAT64 or 6to4 address.
func IsMetadataAddr(addr netip.Addr) bool {
	addr = addr.WithZone("").Unmap()

	if _, found := metadataAddrs[addr]; found {
		return true
	}

	switch b := addr.As16(); {
	case !addr.Is6():
		return false
	case nat64Prefix.Contains(addr):
		return IsMetadataAddr(netip.AddrFrom4([4]byte(b[12:])))
	case sixToFourPrefix.Contains(addr):
		return IsMetadataAddr(netip.AddrFrom4([4]byte(b[2:6])))
	case ipv4CompatPrefix.Contains(addr), ipv4TranslatedPrefix.Contains(addr):
		return IsMetadataAddr(netip.AddrFrom4([4]byte(b[12:])))
	}

	return false
}
