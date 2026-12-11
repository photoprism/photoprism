package config

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/http/header"
)

func TestConfig_CdnUrl(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.options.SiteUrl)
	assert.Equal(t, "", c.CdnUrl(""))
	assert.True(t, c.NoCdn())
	assert.False(t, c.UseCdn())
	c.options.SiteUrl = "http://superhost:2342/"
	assert.Equal(t, "/", c.CdnUrl("/"))
	c.options.CdnUrl = "http://foo:2342/foo/"
	assert.Equal(t, "http://foo:2342/foo", c.CdnUrl(""))
	assert.Equal(t, "http://foo:2342/foo/", c.CdnUrl("/"))
	assert.False(t, c.NoCdn())
	assert.True(t, c.UseCdn())
	c.options.SiteUrl = c.options.CdnUrl
	assert.Equal(t, "/", c.CdnUrl("/"))
	assert.Equal(t, "", c.CdnUrl(""))
	assert.True(t, c.NoCdn())
	assert.False(t, c.UseCdn())
	c.options.SiteUrl = ""
	assert.False(t, c.NoCdn())
	assert.True(t, c.UseCdn())
	c.options.CdnUrl = "http://foo:2342//foo/"
	assert.Equal(t, "http://foo:2342/foo", c.CdnUrl(""))
}

func TestConfig_CdnUrl_DefaultPortEqualsSite(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.options.SiteUrl = "https://host/"
	c.options.CdnUrl = "https://host:443/"
	assert.False(t, c.UseCdn())
	assert.True(t, c.NoCdn())
	assert.Equal(t, "/api/v1", c.CdnUrl(ApiUri))
	assert.Equal(t, "", c.CdnDomain())
	assert.False(t, c.CdnVideo())

	c.options.SiteUrl = "https://host:443/"
	c.options.CdnUrl = "https://host/"
	assert.False(t, c.UseCdn())
	assert.True(t, c.NoCdn())

	c.options.SiteUrl = "http://host/"
	c.options.CdnUrl = "http://host:80/"
	assert.False(t, c.UseCdn())
}

func TestConfig_CdnBaseUrl(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.CdnBaseUrl())
	c.options.CdnUrl = "  "
	assert.Equal(t, "", c.CdnBaseUrl())
	c.options.CdnUrl = "https://cdn.example.com:443/"
	assert.Equal(t, "https://cdn.example.com/", c.CdnBaseUrl())
	c.options.CdnUrl = "http://foo:2342/foo/"
	assert.Equal(t, "http://foo:2342/foo/", c.CdnBaseUrl())
}

func TestConfig_CdnDomain(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.options.SiteUrl)
	assert.Equal(t, "", c.CdnDomain())
	c.options.CdnUrl = "http://superhost:2342/"
	assert.Equal(t, "superhost", c.CdnDomain())
	c.options.CdnUrl = "https://foo.bar.com:2342/foo/"
	assert.Equal(t, "foo.bar.com", c.CdnDomain())
	c.options.SiteUrl = c.options.CdnUrl
	assert.Equal(t, "", c.CdnDomain())
	c.options.SiteUrl = ""
	c.options.CdnUrl = "http:/invalid:2342/foo/"
	assert.Equal(t, "", c.CdnDomain())
	c.options.CdnUrl = ""
	assert.Equal(t, "", c.CdnDomain())
}

func TestConfig_CdnVideo(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.CdnVideo())
	c.options.SiteUrl = "http://superhost:2342/"
	assert.False(t, c.CdnVideo())
	c.options.CdnUrl = "http://foo:2342/foo/"
	assert.False(t, c.CdnVideo())
	c.options.CdnVideo = true
	assert.True(t, c.CdnVideo())
	c.options.SiteUrl = c.options.CdnUrl
	assert.False(t, c.CdnVideo())
	c.options.SiteUrl = ""
	assert.True(t, c.CdnVideo())
	c.options.CdnVideo = false
	assert.False(t, c.CdnVideo())
	c.options.CdnUrl = ""
	assert.False(t, c.CdnVideo())
}

func TestConfig_CORSOrigin(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.Options().CORSOrigin = ""
	assert.Equal(t, "", c.CORSOrigin())
	c.Options().CORSOrigin = "*"
	assert.Equal(t, "*", c.CORSOrigin())
	c.Options().CORSOrigin = "https://developer.mozilla.org"
	assert.Equal(t, "https://developer.mozilla.org", c.CORSOrigin())
	c.Options().CORSOrigin = ""
	assert.Equal(t, "", c.CORSOrigin())
}

func TestConfig_CORSHeaders(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.CORSHeaders())
	c.Options().CORSHeaders = header.DefaultAccessControlAllowHeaders
	assert.Equal(t, header.DefaultAccessControlAllowHeaders, c.CORSHeaders())
	c.Options().CORSHeaders = ""
	assert.Equal(t, "", c.CORSHeaders())
}

func TestConfig_CORSExpose(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.CORSExpose())
	c.Options().CORSExpose = header.DefaultAccessControlExposeHeaders
	assert.Equal(t, header.DefaultAccessControlExposeHeaders, c.CORSExpose())
	c.Options().CORSExpose = "X-Count,\tX-Limit"
	assert.Equal(t, "X-Count,X-Limit", c.CORSExpose())
	c.Options().CORSExpose = ""
	assert.Equal(t, "", c.CORSExpose())
}

func TestConfig_CORSMethods(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.CORSMethods())
	c.Options().CORSMethods = header.DefaultAccessControlAllowMethods
	assert.Equal(t, header.DefaultAccessControlAllowMethods, c.CORSMethods())
	c.Options().CORSMethods = ""
	assert.Equal(t, "", c.CORSMethods())
}
