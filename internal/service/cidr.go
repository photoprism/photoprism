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

	"github.com/photoprism/photoprism/pkg/http/client"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/http/safe"
)

var errServiceHostNotAllowed = errors.New("service host is not allowed by services-cidr")

// dialContext opens the connections of service clients; tests may replace it.
var dialContext = (&net.Dialer{}).DialContext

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
	if ip == nil || ip.IsUnspecified() {
		return false
	} else if addr, ok := netip.AddrFromSlice(ip); ok && safe.IsMetadataAddr(addr) {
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
	} else if ip, err := header.ParseAddr(addr.String()); err == nil {
		return ip.AsSlice()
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
			if err := client.LimitRedirects(via); err != nil {
				return err
			}

			return ValidateURLHost(req.URL, cidrs, 5*time.Second)
		},
	}
}
