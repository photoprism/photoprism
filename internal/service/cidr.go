package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var errServiceHostNotAllowed = errors.New("service host is not allowed by services-cidr")

// maxRedirects is the number of requests after which a service client stops following redirects.
const maxRedirects = 10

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

// dialContext opens the connections of service clients; tests may replace it.
var dialContext = (&net.Dialer{}).DialContext

// isMetadataAddr reports whether ip is a cloud metadata address, also in its IPv4-mapped IPv6 form.
func isMetadataAddr(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)

	if !ok {
		return false
	}

	_, found := metadataAddrs[addr.Unmap()]

	return found
}

// ParseCIDRs parses comma-separated CIDR ranges and IPs.
func ParseCIDRs(raw string) (result []*net.IPNet, err error) {
	raw = strings.TrimSpace(raw)

	if raw == "" {
		return result, nil
	}

	for token := range strings.SplitSeq(raw, ",") {
		token = strings.TrimSpace(token)

		if token == "" {
			continue
		}

		if ip := net.ParseIP(token); ip != nil {
			result = append(result, singleIPNet(ip))
			continue
		}

		if _, network, parseErr := net.ParseCIDR(token); parseErr != nil {
			return nil, fmt.Errorf("invalid services-cidr value %q", token)
		} else {
			result = append(result, network)
		}
	}

	return result, nil
}

// singleIPNet returns the narrowest CIDR network for a single IP.
func singleIPNet(ip net.IP) *net.IPNet {
	if ip == nil {
		return nil
	}

	if ip = ip.To4(); ip != nil {
		return &net.IPNet{IP: ip, Mask: net.CIDRMask(32, 32)}
	}

	if ip = ip.To16(); ip != nil {
		return &net.IPNet{IP: ip, Mask: net.CIDRMask(128, 128)}
	}

	return nil
}

// IPAllowed reports whether an IP is allowed by the configured CIDR rules; cloud metadata addresses never are.
func IPAllowed(ip net.IP, cidrs []*net.IPNet) bool {
	if ip == nil || ip.IsUnspecified() || isMetadataAddr(ip) {
		return false
	}

	if len(cidrs) == 0 {
		return true
	}

	if ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}

	for _, network := range cidrs {
		if network != nil && network.Contains(ip) {
			return true
		}
	}

	return false
}

// ValidateURLHost validates a URL host against the configured CIDR allowlist.
func ValidateURLHost(u *url.URL, cidrs []*net.IPNet, timeout time.Duration) error {
	if u == nil {
		return errServiceHostNotAllowed
	}

	host := strings.TrimSpace(u.Hostname())

	if host == "" {
		return errServiceHostNotAllowed
	}

	if ip := net.ParseIP(host); ip != nil {
		if IPAllowed(ip, cidrs) {
			return nil
		}

		return errServiceHostNotAllowed
	}

	if len(cidrs) == 0 {
		return nil
	}

	ctx := context.Background()

	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
		defer cancel()
	}

	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)

	if err != nil {
		return err
	}

	for _, addr := range addrs {
		if IPAllowed(addr.IP, cidrs) {
			return nil
		}
	}

	return errServiceHostNotAllowed
}

// peerIP returns the IP address of a connection peer without its zone, or nil if there is none.
func peerIP(addr net.Addr) net.IP {
	if tcp, ok := addr.(*net.TCPAddr); ok {
		if tcp == nil {
			return nil
		}

		return tcp.IP
	} else if addr == nil {
		return nil
	} else if addrPort, err := netip.ParseAddrPort(addr.String()); err == nil {
		return addrPort.Addr().AsSlice()
	}

	return nil
}

// NewHTTPClient creates an outbound HTTP client with optional CIDR restrictions and a redirect limit.
func NewHTTPClient(timeout time.Duration, cidrs []*net.IPNet) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, err := dialContext(ctx, network, addr)

				if err != nil {
					return nil, err
				}

				if !IPAllowed(peerIP(conn.RemoteAddr()), cidrs) {
					_ = conn.Close()
					return nil, errServiceHostNotAllowed
				}

				return conn, nil
			},
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}

			return ValidateURLHost(req.URL, cidrs, 5*time.Second)
		},
	}
}
