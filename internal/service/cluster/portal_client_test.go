package cluster

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/clean"
)

func TestNewPortalClient(t *testing.T) {
	t.Run("ReturnsRedirect", func(t *testing.T) {
		var targetHits atomic.Int32

		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			targetHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer target.Close()

		// The target shares the host name with the Portal.
		portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect) //nolint:gosec // test server
		}))
		defer portal.Close()

		req, err := http.NewRequest(http.MethodPost, portal.URL+"/api/v1/oauth/token", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer secret")

		resp, err := NewPortalClient(5 * time.Second).Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()

		assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
		assert.Equal(t, int32(0), targetHits.Load())
	})
	t.Run("Timeout", func(t *testing.T) {
		assert.Equal(t, 3*time.Second, NewPortalClient(3*time.Second).Timeout)
	})
}

func TestPortalRedirect(t *testing.T) {
	request := func(rawUrl string) *http.Request {
		u, err := url.Parse(rawUrl)
		require.NoError(t, err)
		return &http.Request{URL: u}
	}

	t.Run("NotRedirect", func(t *testing.T) {
		assert.NoError(t, PortalRedirect("https://portal.example.com", nil))

		for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError} {
			assert.NoError(t, PortalRedirect("https://portal.example.com", &http.Response{StatusCode: status}))
		}
	})
	t.Run("AbsoluteLocation", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusMovedPermanently,
			Status:     "301 Moved Permanently",
			Header:     http.Header{"Location": {"https://portal.example.com/api/v1/oauth/token"}},
			Request:    request("http://portal.example.com/api/v1/oauth/token"),
		}

		err := PortalRedirect("http://portal.example.com", resp)

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(err, &redirectErr))
		assert.Equal(t, "http://portal.example.com", redirectErr.PortalUrl)
		assert.Equal(t, "https://portal.example.com/api/v1/oauth/token", redirectErr.Location)
		assert.Equal(t, "portal URL http://portal.example.com redirects to https://portal.example.com/api/v1/oauth/token (status 301), configure the URL the portal serves", err.Error())
	})
	t.Run("RelativeLocation", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusPermanentRedirect,
			Status:     "308 Permanent Redirect",
			Header:     http.Header{"Location": {"/portal/api/v1/cluster/theme"}},
			Request:    request("https://example.com/api/v1/cluster/theme"),
		}

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(PortalRedirect("https://example.com", resp), &redirectErr))
		assert.Equal(t, "https://example.com/portal/api/v1/cluster/theme", redirectErr.Location)
	})
	t.Run("SpaceInQuery", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"https://other.example.com/login?a=1 token=abc123"}},
			Request:    request("https://portal.example.com/api/v1/oauth/token"),
		}

		err := PortalRedirect("https://portal.example.com", resp)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "abc123")
	})
	t.Run("UnparsablePortalUrl", func(t *testing.T) {
		var redirectErr *PortalRedirectError
		require.True(t, errors.As(PortalRedirect("https://admin:secret@portal example.com/?key=xyz789", &http.Response{StatusCode: http.StatusFound}), &redirectErr))
		assert.NotContains(t, redirectErr.PortalUrl, "secret")
		assert.NotContains(t, redirectErr.PortalUrl, "xyz789")
	})
	t.Run("NoLocation", func(t *testing.T) {
		resp := &http.Response{StatusCode: http.StatusNotModified, Status: "304 Not Modified", Header: http.Header{}}

		err := PortalRedirect("https://portal.example.com", resp)

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(err, &redirectErr))
		assert.Empty(t, redirectErr.Location)
		assert.Equal(t, "portal URL https://portal.example.com answers with a redirect (status 304), configure the URL the portal serves", err.Error())
	})
	t.Run("RedactsCredentials", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusFound,
			Status:     "302 Found",
			Header:     http.Header{"Location": {"https://user:pass@other.example.com/login?state=abc123&code=def456#access_token=ghi789"}},
			Request:    request("https://portal.example.com/api/v1/cluster/nodes/register"),
		}

		err := PortalRedirect("https://admin:secret@portal.example.com/?access_token=xyz789", resp)
		require.Error(t, err)

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(err, &redirectErr))

		assert.Equal(t, "https://portal.example.com/?***", redirectErr.PortalUrl)
		assert.Equal(t, "https://other.example.com/login?***", redirectErr.Location)

		msg := err.Error()

		for _, secret := range []string{"admin", "secret", "xyz789", "user", "pass", "abc123", "def456", "ghi789"} {
			assert.NotContains(t, msg, secret)
		}

		assert.Contains(t, msg, "other.example.com/login")
		assert.Contains(t, msg, "portal.example.com")
	})
}

func TestPortalRedirectError_Error(t *testing.T) {
	t.Run("RedactsFields", func(t *testing.T) {
		err := &PortalRedirectError{ //nolint:gosec // test URL
			PortalUrl:  "https://admin:secret@portal.example.com",
			Location:   "https://portal.example.com/login?token=abc123",
			StatusCode: http.StatusFound,
		}

		msg := err.Error()
		assert.NotContains(t, msg, "secret")
		assert.NotContains(t, msg, "abc123")
		assert.Contains(t, msg, "portal.example.com/login")
		assert.Contains(t, msg, "(status 302)")
	})
	t.Run("NoLocation", func(t *testing.T) {
		err := &PortalRedirectError{PortalUrl: "https://portal.example.com", StatusCode: http.StatusMultipleChoices}
		assert.Equal(t, "portal URL https://portal.example.com answers with a redirect (status 300), configure the URL the portal serves", err.Error())
	})
}

func TestRedactedUrl(t *testing.T) {
	t.Run("Plain", func(t *testing.T) {
		u, err := url.Parse("https://portal.example.com:8443/portal/api/v1/cluster/theme")
		require.NoError(t, err)
		assert.Equal(t, "https://portal.example.com:8443/portal/api/v1/cluster/theme", redactedUrl(u))
	})
	t.Run("Credentials", func(t *testing.T) {
		u, err := url.Parse("http://user:pass@portal.example.com/?#frag")
		require.NoError(t, err)
		assert.Equal(t, "http://portal.example.com/?***", redactedUrl(u))
	})
}

func TestRedactedConfiguredUrl(t *testing.T) {
	t.Run("Parsed", func(t *testing.T) {
		assert.Equal(t, "https://portal.example.com/base", RedactedConfiguredUrl("https://admin:secret@portal.example.com/base#x"))
	})
	t.Run("Unparsable", func(t *testing.T) {
		s := RedactedConfiguredUrl("https://admin:secret@portal example.com/?key=xyz789")
		assert.NotContains(t, s, "secret")
		assert.NotContains(t, s, "xyz789")
	})
	t.Run("NoScheme", func(t *testing.T) {
		assert.Equal(t, "user:***@portal.example.com", RedactedConfiguredUrl("user:secret@portal.example.com"))
	})
	t.Run("MistypedSeparator", func(t *testing.T) {
		assert.Equal(t, "https//node:***@host", RedactedConfiguredUrl("https//node:p@ss/x@host"))
	})
	t.Run("ParsedWithDelimiterInPassword", func(t *testing.T) {
		for _, s := range []string{"https://node:12/34@host", "https://node:/34@host"} {
			assert.Equal(t, "https://node:***@host", RedactedConfiguredUrl(s), s)
		}

		// The at sign may be part of a query or fragment, so no host is taken from what follows it.
		for _, s := range []string{"https://node:12?34@host", "https://node:12#34@host"} {
			assert.Equal(t, "https://node:***", RedactedConfiguredUrl(s), s)
		}
	})
	t.Run("AtSignInQuery", func(t *testing.T) {
		for s, want := range map[string]string{ //nolint:gosec // test URLs
			"https://portal.example.com/?mail=me@corp&token=xyz789":             "https://portal.example.com/?***",
			"https://portal.example.com:8443/?mail=me@corp&token=xyz789":        "https://portal.example.com:***",
			"https://portal.example.com:8443/#access_token=ab@xyz789":           "https://portal.example.com:***",
			"https://portal.example.com:8443/?ab@xyz789":                        "https://portal.example.com:***",
			"https://node:pw@portal.example.com/?token=ab@xyz789":               "https://node:***",
			"https://node:pw@portal.example.com/?token=xyz789":                  "https://portal.example.com/?***",
			"https//portal.example.com:8443/?mail=me@corp&token=xyz789":         "https//portal.example.com:***",
			"https//portal.example.com:8443/?me@corp&token=xyz789":              "https//portal.example.com:***",
			"https://portal.example.com:abc/?mail=me@corp&token=xyz789":         "https://portal.example.com:***",
			"https://tok@portal.example.com/?mail=a:b@corp&token=xyz789":        "https://***",
			"https//portal.example.com/?token=xyz 789":                          "https//portal.example.com/?***",
			"https//portal.example.com/?token='xyz'789#access_token=xyz789":     "https//portal.example.com/?***",
			"https//node:p?w@portal.example.com:8443/base?mail=me&token=xyz789": "https//node:***@portal.example.com:8443/base?***",
		} {
			assert.Equal(t, want, RedactedConfiguredUrl(s), s)
		}
	})
	t.Run("FragmentRemoved", func(t *testing.T) {
		assert.Equal(t, "https://portal.example.com:***@b?***", RedactedConfiguredUrl("https://portal.example.com:8443/a@b?x=1#access_token=xyz789"))
		assert.Equal(t, "https://portal.example.com:***@b", RedactedConfiguredUrl("https://portal.example.com:8443/a@b#access_token=xyz789"))
	})
	t.Run("NoCredentials", func(t *testing.T) {
		for _, s := range []string{"https://host", "https://host:8443/path", "https://[::1]:8443/a", "https://host/a@b", "http://host:abc/", "not a url", "https//host:8443/a b"} {
			assert.Equal(t, s, RedactedConfiguredUrl(s))
		}
	})
}

func TestRedactedUserinfo(t *testing.T) {
	t.Run("EmptyScheme", func(t *testing.T) {
		assert.Equal(t, "://***@portal.example.com", RedactedUserinfo("://tokenonly@portal.example.com"))
	})
	t.Run("AtSignInPath", func(t *testing.T) {
		// Without a colon in the authority, an at sign further along is not a credential.
		assert.Equal(t, "https://portal.example.com/a@b", RedactedUserinfo("https://portal.example.com/a@b"))
	})
	t.Run("SeveralAtSigns", func(t *testing.T) {
		assert.Equal(t, "https://a:***@portal.example.com", RedactedUserinfo("https://a:b@c@portal.example.com"))
	})
	t.Run("Idempotent", func(t *testing.T) {
		once := RedactedUserinfo("https://node:s3cret@portal.example.com")
		assert.Equal(t, once, RedactedUserinfo(once))
	})
	t.Run("NoAuthority", func(t *testing.T) {
		assert.Equal(t, "not a url", RedactedUserinfo("not a url"))
	})
	t.Run("DelimiterInPassword", func(t *testing.T) {
		for _, s := range []string{
			"https://node:s3/cret@portal.example.com",
			"https://node:s3?cret@portal.example.com",
			"https://node:s3#cret@portal.example.com",
			"https://node:12/34@portal.example.com/x",
			"//node:s3/cret@portal.example.com",
			"node:s3/cret@portal.example.com",
			"https://node:s3@c/r%t@portal.example.com",
			"node:s3cret@portal.example.com/?next=https://x",
			"node:s3://cret@portal.example.com",
			"https://node:s3]/cret@portal.example.com",
		} {
			redacted := RedactedUserinfo(s)
			assert.NotContains(t, redacted, "cret", s)
			assert.NotContains(t, redacted, "34", s)
			assert.Contains(t, redacted, "node:***@portal.example.com", s)
		}
	})
	t.Run("TokenAndAtSignInPath", func(t *testing.T) {
		assert.Equal(t, "https://***@portal.example.com:8443/a@b", RedactedUserinfo("https://tok@portal.example.com:8443/a@b"))
	})
	t.Run("EmptyUserinfo", func(t *testing.T) {
		assert.Equal(t, "https://@portal.example.com", RedactedUserinfo("https://@portal.example.com"))
	})
	t.Run("PortAndAtSignInPath", func(t *testing.T) {
		// A colon outside a bracketed address may begin a password, so a later at sign ends the userinfo.
		assert.Equal(t, "https://portal.example.com:***@b", RedactedUserinfo("https://portal.example.com:8443/a@b"))
		assert.Equal(t, "https://[::1]/a@b", RedactedUserinfo("https://[::1]/a@b"))
	})
	t.Run("MistypedSeparator", func(t *testing.T) {
		for s, want := range map[string]string{
			"https//node:p@ss/x@host":       "https//node:***@host",
			"HTTP//node:p@ss/x@host":        "HTTP//node:***@host",
			"https;//node:p@ss/x@host":      "https;//node:***@host",
			"https:/node:p@ss@host":         "https:/node:***@host",
			"https:///node:p@ss/x@host":     "https:///node:***@host",
			"https:node:p@ss/x@host":        "https:***@host",
			"htps//node:p@ss/x@host":        "htps//node:***@host",
			"htps://node:p@ss/x@host":       "htps:***@host",
			"https//tok@host/x":             "https//***@host/x",
			"HTTP//tok@host/x":              "HTTP//***@host/x",
			"https;//tok@host/x":            "https;//***@host/x",
			"https//node:p@ss/x@[::1]:8443": "https//node:***@[::1]:8443",
		} {
			assert.Equal(t, want, RedactedUserinfo(s), s)
		}
	})
	t.Run("AtSignInName", func(t *testing.T) {
		for s, want := range map[string]string{
			"https://me@example.com:p/w@host":   "https://***@host",
			"https://@node:p/w@host":            "https://***@host",
			"https://tok@host/a:b@c":            "https://***@c",
			"https://tok@[::1]:8443/a@b":        "https://***@b",
			"https://tok@[::1]:8443/a":          "https://***@[::1]:8443/a",
			"https://me@example.com:8443@host":  "https://***@host",
			"https://me@example.com:99999/@b":   "https://***@b",
			"https://me@example.com:12x/34@b":   "https://***@b",
			"https//me@example.com:12/34@b":     "https//***@b",
			"me@example.com:12/34@b":            "***@b",
			"https://tok@portal.example.com/@b": "https://***@portal.example.com/@b",
		} {
			assert.Equal(t, want, RedactedUserinfo(s), s)
		}
	})
	t.Run("EmptyPassword", func(t *testing.T) {
		for s, want := range map[string]string{ //nolint:gosec // test URLs
			"https://tok:@host/login":     "https://***@host/login",
			"https//tok:@host:8443/login": "https//***@host:8443/login",
			"tok:@host":                   "***@host",
			"https://tok:@host/a@b":       "https://***@b",
			"https//a/tok:@host":          "https//***@host",
			"https://tok:@host/?a=b@c":    "https://***",
			"https://node:@pw@host":       "https://node:***@host",
		} {
			assert.Equal(t, want, RedactedUserinfo(s), s)
		}
	})
	t.Run("BracketedAddress", func(t *testing.T) {
		assert.Equal(t, "https://[::1]:***@b", RedactedUserinfo("https://[::1]:8443/a@b"))
		assert.Equal(t, "https://[node:***@host", RedactedUserinfo("https://[node:p]w/x@host"))
		assert.Equal(t, "https://[::1]:8443/path", RedactedUserinfo("https://[::1]:8443/path"))
	})
	t.Run("NoCredentials", func(t *testing.T) {
		for _, s := range []string{
			"https://host",
			"https://host:8443/path",
			"https//host:8443/path?a=b:c#d",
			"host:8443",
			"https://host/a@b:c",
			"https://host/?mail=a@b",
		} {
			assert.Equal(t, s, RedactedUserinfo(s))
		}
	})
	t.Run("EveryPrefixAndPassword", func(t *testing.T) {
		prefixes := []string{"", ":", "/", ":/", "//", "://", ":///", "https:", "https:/", "https://", "https:///", "https/", "https//", "https;//", "htps://", "ftp://", " https://"}
		names := []string{"node", "", "me@corp", "[node", "a/b", "a?b", "a#b", "n%6"}
		passwords := []string{"XX", "@XX", "/XX", "//XX", "?XX", "#XX", "]XX", "[XX", ":XX", "XX@", "XX/", "XX/1@XX", "XX:1@XX/XX", "://XX", "%XX", "XX XX", "1XX/XX", "12/XX", "12?XX", "12#XX", "?a=XX", "a?b&XX"}
		hosts := map[string]string{"host": "host", "host:8443": "host:8443", "[2001:db8::1]:8443": "[2001:db8::1]:8443", "host/path?q=1": "host/path?"}
		failed := map[string]string{}

		for _, prefix := range prefixes {
			for _, name := range names {
				for _, password := range passwords {
					for host, want := range hosts {
						s := prefix + name + ":" + password + "@" + host

						// With an empty name and scheme, the value is also a URL whose path holds an at sign.
						if strings.HasPrefix(s, "://") && !strings.Contains(strings.TrimLeft(s, ":/"), ":") {
							continue
						}

						// A name that parses as a token is followed by a host and port.
						if u, err := url.Parse(s); err == nil && u.User != nil && u.User.String() != "" && !strings.Contains(u.User.String(), ":") {
							continue
						}

						// The host is not shown where the last at sign may be part of a query or fragment.
						hostKept := !strings.ContainsAny(name+password, "?#")

						for _, redacted := range []string{RedactedUserinfo(s), RedactedConfiguredUrl(s)} {
							if strings.Contains(redacted, "XX") || hostKept && !strings.Contains(redacted, want) {
								failed[s] = redacted
							}
						}
					}
				}
			}
		}

		assert.Empty(t, failed)
	})
}

func TestRedactedOptionUrl(t *testing.T) {
	// Well formed, so url.Parse splits it and the shared helpers apply.
	t.Run("Userinfo", func(t *testing.T) {
		assert.Equal(t, "https://node:***@portal.example.com/x", RedactedOptionUrl("https://node:s3cret@portal.example.com/x"))
	})
	t.Run("QueryParameter", func(t *testing.T) {
		assert.Equal(t, "https://portal.example.com/x?access_token=***", RedactedOptionUrl("https://portal.example.com/x?access_token=s3cret"))
	})
	// Malformed, so the textual removal applies.
	t.Run("NoScheme", func(t *testing.T) {
		assert.Equal(t, "node:***@portal.example.com", RedactedOptionUrl("node:s3cret@portal.example.com"))
	})
	t.Run("SpaceInCredential", func(t *testing.T) {
		assert.Equal(t, "https://node:***@portal.example.com", RedactedOptionUrl("https://node:pa ss@portal.example.com"))
	})
	t.Run("NoCredential", func(t *testing.T) {
		assert.Equal(t, "://nope", RedactedOptionUrl("://nope"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", RedactedOptionUrl(""))
	})
	t.Run("DelimiterInPassword", func(t *testing.T) {
		assert.Equal(t, "https://node:***@portal.example.com/x", RedactedOptionUrl("https://node:s3/cret@portal.example.com/x"))
		assert.Equal(t, "https://node:***@portal.example.com/x", RedactedOptionUrl("https://node:s3?cret@portal.example.com/x"))
		assert.Equal(t, "node:***@portal.example.com", RedactedOptionUrl("node:s3?secret@portal.example.com"))
	})
	t.Run("RejectedWithQuery", func(t *testing.T) {
		assert.NotContains(t, RedactedOptionUrl("https://portal.example.com:abc/x?token=s3cret"), "s3cret")
		assert.Equal(t, "https://portal.example.com:abc/x?***", RedactedOptionUrl("https://portal.example.com:abc/x?token=s3 cret"))
		assert.Equal(t, "https://portal.example.com:***", RedactedOptionUrl("https://portal.example.com:abc/x?mail=me@corp&token=s3cret"))
	})
	t.Run("ColonInQuery", func(t *testing.T) {
		for s, want := range map[string]string{ //nolint:gosec // test URLs
			"https://portal.example.com/base?t=12:30&access_token=ab@s3cret": "https://portal.example.com/base?t=12:***",
			"https//portal.example.com/base?t=12:30&access_token=ab@s3cret":  "https//portal.example.com/base?t=12:***",
			"https://portal.example.com/?next=https://x&token=ab@s3cret":     "https://portal.example.com/?next=https:***",
			"https//portal.example.com/#/a:b@s3cret":                         "https//portal.example.com/#/a:***",
			"https://portal.example.com/?access_token=s3cret:s3cret@s3cret":  "https://portal.example.com/?access_token=***",
			"https://tok@portal.example.com/?t=12:30&access_token=ab@s3cret": "https://***",
			"https://portal.example.com/base?t=12:30&access_token=s3cret":    "https://portal.example.com/base?access_token=***&t=12%3A30",
		} {
			redacted := RedactedOptionUrl(s)
			assert.Equal(t, want, redacted, s)
			assert.NotContains(t, redacted, "s3cret", s)
		}
	})
	t.Run("Whitespace", func(t *testing.T) {
		assert.Equal(t, "https://node:***@portal.example.com", RedactedOptionUrl(" https://node:s3cret@portal.example.com "))
	})
	t.Run("NotParsable", func(t *testing.T) {
		assert.Equal(t, "https://portal.example.com:abc", RedactedOptionUrl("https://portal.example.com:abc"))
	})
}

func TestUserinfoColon(t *testing.T) {
	assert.Equal(t, 4, userinfoColon("node:a:b"))
	assert.Equal(t, 0, userinfoColon(":a"))
	assert.Equal(t, 5, userinfoColon("[::1]:a"))
	assert.Equal(t, 5, userinfoColon("[node:a]"))
	assert.Equal(t, -1, userinfoColon("[::1]/a"))
	assert.Equal(t, -1, userinfoColon("node"))
	assert.Equal(t, -1, userinfoColon(""))
}

func TestHasQueryParams(t *testing.T) {
	assert.True(t, hasQueryParams("a=b@host"))
	assert.True(t, hasQueryParams("a@host&b"))
	assert.False(t, hasQueryParams("cret@host/path?a=b"))
	assert.False(t, hasQueryParams(""))
}

func TestIsPort(t *testing.T) {
	assert.True(t, isPort("8443"))
	assert.False(t, isPort(""))
	assert.False(t, isPort("65536"))
	assert.False(t, isPort("+80"))
	assert.False(t, isPort("84a"))
}

func TestRedirectFrom(t *testing.T) {
	t.Run("Range", func(t *testing.T) {
		for status, want := range map[int]bool{
			http.StatusOK:                  false,
			http.StatusIMUsed:              false,
			http.StatusMultipleChoices:     true,
			http.StatusFound:               true,
			http.StatusNotModified:         true,
			http.StatusPermanentRedirect:   true,
			399:                            true,
			http.StatusBadRequest:          false,
			http.StatusInternalServerError: false,
		} {
			_, ok := redirectFrom(&http.Response{StatusCode: status, Header: http.Header{}})
			assert.Equal(t, want, ok, "status %d", status)
		}
	})
	t.Run("Nil", func(t *testing.T) {
		_, ok := redirectFrom(nil)
		assert.False(t, ok)
	})
	t.Run("LongLocation", func(t *testing.T) {
		location, ok := redirectFrom(&http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"https://other.example.com/" + strings.Repeat("a", clean.LengthLimit)}},
		})

		assert.True(t, ok)
		assert.Empty(t, location)
	})
	t.Run("Location", func(t *testing.T) {
		u, err := url.Parse("https://portal.example.com/api/v1/oauth/token")
		require.NoError(t, err)

		location, ok := redirectFrom(&http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"/login?token=abc123"}},
			Request:    &http.Request{URL: u},
		})

		assert.True(t, ok)
		assert.Equal(t, "https://portal.example.com/login?***", location)
	})
}
