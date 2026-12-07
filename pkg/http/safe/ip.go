package safe

import (
	"context"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// lookupIPAddr resolves a host name; tests may replace it.
var lookupIPAddr = net.DefaultResolver.LookupIPAddr

// dialControlFunc checks each connection of a download that disallows private networks, and
// disallowedPeer the connected peer address afterwards; tests may replace them.
var (
	dialControlFunc = dialControl
	disallowedPeer  = isPrivateOrDisallowedIP
)

var (
	// disallowedPrefixes lists special-purpose ranges that are refused besides the private, loopback,
	// link-local, multicast, and unspecified addresses.
	disallowedPrefixes = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),     // This network.
		netip.MustParsePrefix("100.64.0.0/10"), // Shared address space (CGNAT).
		netip.MustParsePrefix("198.18.0.0/15"), // Benchmarking.
		netip.MustParsePrefix("240.0.0.0/4"),   // Reserved, including broadcast.
		netip.MustParsePrefix("100::/64"),      // Discard-only.
		netip.MustParsePrefix("2001::/32"),     // Teredo.
		netip.MustParsePrefix("2001:2::/48"),   // Benchmarking.
		localNat64Prefix,                       // Local-use IPv4/IPv6 translation.
		netip.MustParsePrefix("fec0::/10"),     // Site-local.
	}
	// nat64Prefix embeds an IPv4 address in its last 32 bits.
	nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")
	// sixToFourPrefix embeds an IPv4 address in bits 16 to 47.
	sixToFourPrefix = netip.MustParsePrefix("2002::/16")
	// reservedPrefix is reserved by the IETF and holds both NAT64 prefixes, see reservedAddr.
	reservedPrefix = netip.MustParsePrefix("::/8")
	// localNat64Prefix is the local-use NAT64 prefix.
	localNat64Prefix = netip.MustParsePrefix("64:ff9b:1::/48")
	// ipv4CompatPrefix and ipv4TranslatedPrefix embed an IPv4 address in their last 32 bits.
	ipv4CompatPrefix     = netip.MustParsePrefix("::/96")
	ipv4TranslatedPrefix = netip.MustParsePrefix("::ffff:0:0:0/96")
)

// isPrivateOrDisallowedIP reports whether ip is not a public unicast address, or is invalid.
func isPrivateOrDisallowedIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)

	if !ok {
		return true
	}

	return disallowedAddr(addr)
}

// disallowedAddr reports whether addr is not a public unicast address or is a cloud metadata address, including an
// IPv4 address embedded in a NAT64 or 6to4 address; other addresses in ::/8 are refused.
func disallowedAddr(addr netip.Addr) bool {
	addr = addr.WithZone("").Unmap()

	if IsMetadataAddr(addr) {
		return true
	}

	if !addr.IsValid() || addr.IsUnspecified() || addr.IsLoopback() || addr.IsMulticast() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() ||
		addr.IsPrivate() || !addr.IsGlobalUnicast() {
		return true
	}

	for _, p := range disallowedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}

	switch b := addr.As16(); {
	case nat64Prefix.Contains(addr):
		return disallowedAddr(netip.AddrFrom4([4]byte(b[12:])))
	case sixToFourPrefix.Contains(addr):
		return disallowedAddr(netip.AddrFrom4([4]byte(b[2:6])))
	case reservedAddr(addr):
		return true
	}

	return false
}

// reservedAddr reports whether addr is in ::/8 outside the well-known and local-use NAT64 prefixes, which
// have rules of their own.
func reservedAddr(addr netip.Addr) bool {
	return reservedPrefix.Contains(addr) && !nat64Prefix.Contains(addr) && !localNat64Prefix.Contains(addr)
}

// checkHost returns ErrPrivateIP if host is, or resolves to, an address that is not allowed.
func checkHost(host string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return checkHostContext(ctx, host)
}

// checkHostContext checks the host like checkHost within the deadline of the context.
func checkHostContext(ctx context.Context, host string) error {
	if ip := net.ParseIP(host); ip != nil {
		if isPrivateOrDisallowedIP(ip) {
			return ErrPrivateIP
		}

		return nil
	}

	addrs, err := lookupIPAddr(ctx, host)

	if err != nil {
		return err
	}

	for _, a := range addrs {
		if isPrivateOrDisallowedIP(a.IP) {
			return ErrPrivateIP
		}
	}

	return nil
}

// dialControl refuses a connection to an address that is not allowed before it is opened.
func dialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)

	if err != nil {
		return ErrPrivateIP
	} else if ip := net.ParseIP(host); ip == nil || isPrivateOrDisallowedIP(ip) {
		return ErrPrivateIP
	}

	return nil
}
