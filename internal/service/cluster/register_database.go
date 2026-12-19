package cluster

import (
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/http/dns"
)

// Server returns the database server address of a registration response, the host with the port if one
// is set, and whether an instance can connect to it, which requires a host.
func (d RegisterDatabase) Server() (server string, ok bool) {
	server = d.Host

	if d.Port > 0 {
		server = dns.JoinHostPort(d.Host, d.Port)
	}

	return server, dsn.ValidServer(server) && (&dsn.DSN{Server: server}).Host() != ""
}

// HasCredentials reports whether a registration response has database credentials an instance can use.
func (d RegisterDatabase) HasCredentials() bool {
	return !d.Incomplete && (d.Password != "" || d.DSN != "")
}
