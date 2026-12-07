package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httpclient "github.com/photoprism/photoprism/pkg/http/client"
)

func TestParseCIDRs(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		cidrs, err := ParseCIDRs("")

		require.NoError(t, err)
		assert.Empty(t, cidrs)
	})
	t.Run("CIDRAndIP", func(t *testing.T) {
		cidrs, err := ParseCIDRs("172.18.0.0/16, 127.0.0.1")

		require.NoError(t, err)
		require.Len(t, cidrs, 2)
		assert.Equal(t, "172.18.0.0/16", cidrs[0].String())
		assert.Equal(t, "127.0.0.1/32", cidrs[1].String())
	})
	t.Run("Invalid", func(t *testing.T) {
		_, err := ParseCIDRs("not-a-cidr")
		require.Error(t, err)
	})
}

func TestIPAllowed(t *testing.T) {
	t.Run("NoCIDRConfigured", func(t *testing.T) {
		for _, ip := range []string{"203.0.113.10", "127.0.0.1", "::1", "192.168.1.10", "172.17.0.1", "10.0.0.5", "169.254.1.5", "fe80::1", "100.64.0.1", "fd00:ec2::1"} {
			assert.True(t, IPAllowed(net.ParseIP(ip), nil), ip)
		}
	})
	t.Run("MetadataAddresses", func(t *testing.T) {
		cidrs, err := ParseCIDRs("169.254.0.0/16, 100.100.100.0/24, 168.63.129.0/24, fd00::/8, fd20::/16")
		require.NoError(t, err)

		for _, ip := range []string{"169.254.169.254", "169.254.170.2", "169.254.170.23", "fd00:ec2::254", "fd00:ec2::23", "fd20:ce::254", "fe80::a9fe:a9fe", "168.63.129.16", "169.254.42.42", "fd00:42::42", "169.254.0.23", "100.100.100.200", "fd00:c1::a9fe:a9fe", "fd00:a9fe:a9fe::1", "::ffff:169.254.169.254"} {
			assert.False(t, IPAllowed(net.ParseIP(ip), nil), ip)
			assert.False(t, IPAllowed(net.ParseIP(ip), cidrs), ip)
		}

		assert.True(t, IPAllowed(net.ParseIP("100.100.100.201"), cidrs))
		assert.True(t, IPAllowed(net.ParseIP("168.63.129.17"), nil))
	})
	t.Run("CIDRConfigured", func(t *testing.T) {
		cidrs, err := ParseCIDRs("172.18.0.0/16")
		require.NoError(t, err)

		assert.True(t, IPAllowed(net.ParseIP("172.18.0.10"), cidrs))
		assert.False(t, IPAllowed(net.ParseIP("192.168.1.10"), cidrs))
		assert.False(t, IPAllowed(net.ParseIP("127.0.0.1"), cidrs))
		assert.False(t, IPAllowed(net.ParseIP("169.254.169.254"), cidrs))
	})
	t.Run("LoopbackExplicitlyAllowed", func(t *testing.T) {
		cidrs, err := ParseCIDRs("127.0.0.0/8")
		require.NoError(t, err)
		assert.True(t, IPAllowed(net.ParseIP("127.0.0.1"), cidrs))
	})
	t.Run("LinkLocalAlwaysDeniedWhenCIDRConfigured", func(t *testing.T) {
		cidrs, err := ParseCIDRs("169.254.0.0/16, fe80::/10")
		require.NoError(t, err)
		assert.False(t, IPAllowed(net.ParseIP("169.254.1.5"), cidrs))
		assert.False(t, IPAllowed(net.ParseIP("fe80::1"), cidrs))
	})
}

func TestNewHTTPClient(t *testing.T) {
	var redirectUrl string

	// The redirect target has no listener, so only the redirect check reports it as refused.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, redirectUrl, http.StatusFound)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	require.NoError(t, err)
	redirectUrl = "http://127.0.0.2:" + port + "/target"

	t.Run("NoCIDRConfigured", func(t *testing.T) {
		resp, err := NewHTTPClient(5*time.Second, nil).Get(server.URL)
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	})
	t.Run("PeerAllowed", func(t *testing.T) {
		cidrs, err := ParseCIDRs("127.0.0.0/8")
		require.NoError(t, err)

		resp, err := NewHTTPClient(5*time.Second, cidrs).Get(server.URL)
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	})
	t.Run("PeerRefused", func(t *testing.T) {
		cidrs, err := ParseCIDRs("198.51.100.0/24")
		require.NoError(t, err)

		resp, err := NewHTTPClient(5*time.Second, cidrs).Get(server.URL)
		if resp != nil {
			_ = resp.Body.Close()
		}
		require.Error(t, err)
		assert.ErrorIs(t, err, errServiceHostNotAllowed)
	})
	t.Run("RedirectRefused", func(t *testing.T) {
		cidrs, err := ParseCIDRs("127.0.0.1")
		require.NoError(t, err)

		resp, err := NewHTTPClient(5*time.Second, cidrs).Get(server.URL + "/redirect")
		if resp != nil {
			_ = resp.Body.Close()
		}
		require.Error(t, err)
		assert.ErrorIs(t, err, errServiceHostNotAllowed)
	})
}

func TestIPAllowed_Metadata(t *testing.T) {
	t.Run("Metadata", func(t *testing.T) {
		for _, ip := range []string{"169.254.169.254", "::ffff:169.254.169.254", "fd00:ec2::254", "168.63.129.16", "100.100.100.200", "fd00:c1::a9fe:a9fe", "fd00:a9fe:a9fe::1"} {
			require.NotNil(t, net.ParseIP(ip), ip)
			assert.False(t, IPAllowed(net.ParseIP(ip), nil), ip)
		}
	})
	t.Run("Translated", func(t *testing.T) {
		// NAT64, 6to4, IPv4-compatible and IPv4-translated forms of metadata addresses.
		for _, ip := range []string{"64:ff9b::a83f:8110", "64:ff9b::6464:64c8", "2002:a83f:8110::1", "2002:6464:64c8::", "64:ff9b::a9fe:a9fe", "::a9fe:a9fe", "::a83f:8110", "::ffff:0:a9fe:a9fe", "::ffff:0:6464:64c8"} {
			require.NotNil(t, net.ParseIP(ip), ip)
			assert.False(t, IPAllowed(net.ParseIP(ip), nil), ip)
		}

		cidrs, err := ParseCIDRs("64:ff9b::/96, 2002::/16")
		require.NoError(t, err)
		assert.False(t, IPAllowed(net.ParseIP("64:ff9b::a83f:8110"), cidrs))
		assert.True(t, IPAllowed(net.ParseIP("64:ff9b::808:808"), cidrs))

		cidrs, err = ParseCIDRs("::/8")
		require.NoError(t, err)
		assert.False(t, IPAllowed(net.ParseIP("::a9fe:a9fe"), cidrs))
		assert.False(t, IPAllowed(net.ParseIP("::ffff:0:a9fe:a9fe"), cidrs))
		assert.True(t, IPAllowed(net.ParseIP("::808:808"), cidrs))
	})
	t.Run("Other", func(t *testing.T) {
		for _, ip := range []string{"169.254.169.253", "192.168.1.10", "64:ff9b::808:808", "2002:808:808::1"} {
			require.NotNil(t, net.ParseIP(ip), ip)
			assert.True(t, IPAllowed(net.ParseIP(ip), nil), ip)
		}
		assert.False(t, IPAllowed(nil, nil))
	})
}

func TestValidateURLHost_Metadata(t *testing.T) {
	t.Run("Literal", func(t *testing.T) {
		for _, raw := range []string{"http://169.254.169.254/latest/", "http://[fd00:ec2::254]/", "http://100.100.100.200/", "http://168.63.129.16/", "http://[fd00:c1::a9fe:a9fe]/", "http://[fd00:a9fe:a9fe::1]/"} {
			u, err := url.Parse(raw)
			require.NoError(t, err)
			assert.ErrorIs(t, ValidateURLHost(u, nil, time.Second), errServiceHostNotAllowed, raw)
		}
	})
	t.Run("LinkLocal", func(t *testing.T) {
		u, err := url.Parse("http://169.254.1.5:5005/webdav/")
		require.NoError(t, err)
		assert.NoError(t, ValidateURLHost(u, nil, time.Second))
	})
}

func TestNewHTTPClient_Peer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	// get requests a URL through a connection to the test server that reports the given peer address.
	get := func(t *testing.T, remote net.Addr) (int, error) {
		prevDial := dialContext
		t.Cleanup(func() { dialContext = prevDial })
		dialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			conn, err := prevDial(ctx, network, server.Listener.Addr().String())
			if err != nil {
				return nil, err
			}
			return peerConn{Conn: conn, remote: remote}, nil
		}

		resp, err := NewHTTPClient(5*time.Second, nil).Get("http://service.example.test/")
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}

	t.Run("Metadata", func(t *testing.T) {
		_, err := get(t, &net.TCPAddr{IP: net.ParseIP("169.254.169.254"), Port: 80})
		assert.ErrorIs(t, err, errServiceHostNotAllowed)
	})
	t.Run("MetadataWithZone", func(t *testing.T) {
		_, err := get(t, &net.TCPAddr{IP: net.ParseIP("fd00:ec2::254"), Port: 80, Zone: "eth0"})
		assert.ErrorIs(t, err, errServiceHostNotAllowed)
	})
	t.Run("LinkLocalMetadataWithZone", func(t *testing.T) {
		_, err := get(t, &net.TCPAddr{IP: net.ParseIP("fe80::a9fe:a9fe"), Port: 80, Zone: "eth0"})
		assert.ErrorIs(t, err, errServiceHostNotAllowed)
	})
	t.Run("LinkLocalWithZone", func(t *testing.T) {
		code, err := get(t, &net.TCPAddr{IP: net.ParseIP("fe80::1"), Port: 5005, Zone: "eth0"})
		require.NoError(t, err)
		assert.Equal(t, http.StatusNoContent, code)
	})
}

// testAddr is a net.Addr that returns its value as the address string.
type testAddr string

// Network returns the network name of the test address.
func (a testAddr) Network() string { return "test" }

// String returns the test address.
func (a testAddr) String() string { return string(a) }

func TestPeerIP(t *testing.T) {
	t.Run("TCPAddrWithZone", func(t *testing.T) {
		assert.Equal(t, "fe80::1", peerIP(&net.TCPAddr{IP: net.ParseIP("fe80::1"), Port: 80, Zone: "eth0"}).String())
	})
	t.Run("OtherAddrWithZone", func(t *testing.T) {
		addr := &net.UDPAddr{IP: net.ParseIP("fe80::1"), Port: 80, Zone: "eth0"}
		require.Equal(t, "[fe80::1%eth0]:80", addr.String())
		assert.Equal(t, "fe80::1", peerIP(addr).String())
	})
	t.Run("OtherAddrMetadata", func(t *testing.T) {
		ip := peerIP(&net.UDPAddr{IP: net.ParseIP("fd00:ec2::254"), Port: 80, Zone: "eth0"})
		assert.Equal(t, "fd00:ec2::254", ip.String())
		assert.False(t, IPAllowed(ip, nil))
	})
	t.Run("OtherAddrMapped", func(t *testing.T) {
		ip := peerIP(testAddr("[::ffff:169.254.169.254]:80"))
		assert.Len(t, ip, net.IPv4len)
		assert.Equal(t, "169.254.169.254", ip.String())
		assert.False(t, IPAllowed(ip, nil))
	})
	t.Run("OtherAddrWithoutPort", func(t *testing.T) {
		assert.Equal(t, "fe80::1", peerIP(&net.IPAddr{IP: net.ParseIP("fe80::1"), Zone: "eth0"}).String())
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Nil(t, peerIP(&net.UnixAddr{Name: "/tmp/socket", Net: "unix"}))
		assert.Nil(t, peerIP(nil))
		assert.Nil(t, peerIP((*net.TCPAddr)(nil)))
	})
}

// peerConn reports a fixed remote address for a connection.
type peerConn struct {
	net.Conn
	remote net.Addr
}

// RemoteAddr returns the fixed remote address.
func (c peerConn) RemoteAddr() net.Addr {
	return c.remote
}

func TestNewHTTPClient_RedirectToMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/", http.StatusFound)
	}))
	defer server.Close()

	// The redirect target is refused before a connection is attempted; other addresses are never dialed.
	prevDial := dialContext
	t.Cleanup(func() { dialContext = prevDial })
	dials := 0
	dialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		dials++
		if addr != server.Listener.Addr().String() {
			return nil, errors.New("unexpected dial")
		}
		return prevDial(ctx, network, addr)
	}

	resp, err := NewHTTPClient(5*time.Second, nil).Get(server.URL)
	if resp != nil {
		_ = resp.Body.Close()
	}
	assert.ErrorIs(t, err, errServiceHostNotAllowed)
	assert.Equal(t, 1, dials)
}

func TestNewHTTPClient_Redirects(t *testing.T) {
	// /hop/n redirects to /hop/n-1 until /hop/0 answers.
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/hop/"))
		if err != nil || n <= 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Redirect(w, r, server.URL+"/hop/"+strconv.Itoa(n-1), http.StatusFound)
	}))
	defer server.Close()

	client := NewHTTPClient(5*time.Second, nil)

	t.Run("Followed", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/hop/" + strconv.Itoa(httpclient.MaxRedirects-1))
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusNoContent, resp.StatusCode)
	})
	t.Run("Stopped", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/hop/" + strconv.Itoa(httpclient.MaxRedirects))
		if resp != nil {
			_ = resp.Body.Close()
		}
		require.Error(t, err)
		assert.Contains(t, err.Error(), "stopped after 10 redirects")
	})
}
