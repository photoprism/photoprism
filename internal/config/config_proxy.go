package config

import (
	"os"
)

// HttpsProxy returns the HTTPS proxy to use for outgoing connections.
func (c *Config) HttpsProxy() string {
	if c.options.HttpsProxy != "" {
		return c.options.HttpsProxy
	} else if httpsProxy := os.Getenv("HTTPS_PROXY"); httpsProxy != "" {
		return httpsProxy
	}

	return ""
}

// HttpsProxyInsecure reports whether HTTPS certificate verification is disabled for requests through the
// default transport, proxied or not, which requires an HTTPS proxy.
func (c *Config) HttpsProxyInsecure() bool {
	if c.HttpsProxy() == "" {
		return false
	}

	return c.options.HttpsProxyInsecure
}
