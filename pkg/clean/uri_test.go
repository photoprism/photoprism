package clean

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUri(t *testing.T) {
	t.Run("IssuerTrailingSlash", func(t *testing.T) {
		for _, issuer := range []string{"https://keycloak.localssl.dev/realms/master", "https://accounts.google.com", "https://portal.photoprism.berlin/"} {
			assert.Equal(t, issuer, Uri(issuer))
		}
	})
	t.Run("Valid", func(t *testing.T) {
		result := Uri("https://docs.photoprism.app/getting-started/config-options/#file-converters")
		assert.Equal(t, "https://docs.photoprism.app/getting-started/config-options/#file-converters", result)
	})
	t.Run("Invalid", func(t *testing.T) {
		result := Uri("https://..docs.photoprism.app/gettin\\g-started/config-options/\tfile-converters")
		assert.Equal(t, "", result)
	})
	t.Run("Emoji", func(t *testing.T) {
		result := Uri("Hello 👍")
		assert.Equal(t, "Hello%20%F0%9F%91%8D", result)
	})
	t.Run("Empty", func(t *testing.T) {
		result := Uri("")
		assert.Equal(t, "", result)
	})
}

func TestUriRedacted(t *testing.T) {
	t.Run("WithCredentials", func(t *testing.T) {
		result := UriRedacted("https://user:secret@example.com/path?q=1")
		assert.Equal(t, "https://user:***@example.com/path?q=1", result)
	})
	t.Run("WithoutCredentials", func(t *testing.T) {
		result := UriRedacted("https://docs.photoprism.app/getting-started/config-options/#file-converters")
		assert.Equal(t, "https://docs.photoprism.app/getting-started/config-options/#file-converters", result)
	})
	t.Run("Invalid", func(t *testing.T) {
		result := UriRedacted("https://..docs.photoprism.app/gettin\\g-started/config-options/\tfile-converters")
		assert.Equal(t, "", result)
	})
	t.Run("Empty", func(t *testing.T) {
		result := UriRedacted("")
		assert.Equal(t, "", result)
	})
}

func BenchmarkUri(b *testing.B) {
	for b.Loop() {
		Uri("https://docs.photoprism.app/getting-started/config-options/#file-converters")
	}
}

func BenchmarkUriRedacted(b *testing.B) {
	for b.Loop() {
		UriRedacted("https://user:secret@docs.photoprism.app/getting-started/config-options/#file-converters")
	}
}

func BenchmarkUriEmpty(b *testing.B) {
	for b.Loop() {
		Uri("")
	}
}

func TestUriCredentialParam(t *testing.T) {
	t.Run("Credential", func(t *testing.T) {
		for _, name := range []string{
			"key", "api_key", "X-Api-Key", "apikey", "token", "access_token", "AccessToken",
			"secret", "client_secret", "password", "passwd", "pwd", "auth", "authorization",
			"credential", "credentials", "sig", "signature",
		} {
			assert.Truef(t, UriCredentialParam(name), "%s must be treated as a credential", name)
		}
	})
	t.Run("NotACredential", func(t *testing.T) {
		for _, name := range []string{"tier", "model", "format", "stream", "temperature", "n", ""} {
			assert.Falsef(t, UriCredentialParam(name), "%s must be shown", name)
		}
	})
}

func TestUriRedactedQuery(t *testing.T) {
	t.Run("Unparsable", func(t *testing.T) {
		assert.Equal(t, "", UriRedacted("://nope"))
	})
	t.Run("NoQuery", func(t *testing.T) {
		assert.Equal(t, "https://api.example.com/v1", UriRedacted("https://api.example.com/v1"))
	})
	t.Run("QueryOrderIsNotRelevant", func(t *testing.T) {
		// Re-encoding sorts the parameters, so the assertion is on what each one holds.
		result := UriRedacted("https://api.example.com/v1?z=1&api_key=notreal&a=2")
		assert.Contains(t, result, "api_key=***")
		assert.Contains(t, result, "z=1")
		assert.Contains(t, result, "a=2")
		assert.NotContains(t, result, "notreal")
	})
	t.Run("MalformedQuery", func(t *testing.T) {
		for _, s := range []string{
			"https://api.example.com/v1?token=notreal;tail",
			"https://api.example.com/v1?token=notreal%zz",
			"https://api.example.com/v1?other=ok&token=notreal;tail",
			"https://api.example.com/v1?notreal;tail",
		} {
			result := UriRedacted(s)
			assert.NotContainsf(t, result, "notreal", "%s must not keep its query", s)
			assert.Containsf(t, result, "https://api.example.com/v1?***", "%s must report the removal", s)
		}
	})
	t.Run("MalformedQueryKeepsUserinfoRedaction", func(t *testing.T) {
		result := UriRedacted("https://user:pass@api.example.com/v1?token=notreal;tail")
		assert.Equal(t, "https://user:***@api.example.com/v1?***", result)
	})
	t.Run("UserinfoAndQuery", func(t *testing.T) {
		// A value that reads as redacted must not sit beside one that is not.
		result := UriRedacted("https://user:pass@api.example.com/v1?access_token=notreal")
		assert.NotContains(t, result, "pass@")
		assert.NotContains(t, result, "notreal")
		assert.Contains(t, result, "user:***@")
		assert.Contains(t, result, "access_token=***")
	})
}

func TestUriCredentials(t *testing.T) {
	// The split follows net/url: the first colon bounds the name, the last at sign bounds the
	// userinfo. A name with no password beside it is treated as the secret, because nothing
	// distinguishes an access token in that position from an account name.
	t.Run("Password", func(t *testing.T) {
		assert.Equal(t, "https://user:"+UriRedactedValue+"@example.com/a",
			UriCredentials("https://user:notreal@example.com/a"))
	})
	t.Run("PasswordHoldingAColon", func(t *testing.T) {
		assert.Equal(t, "https://user:"+UriRedactedValue+"@example.com/a",
			UriCredentials("https://user:not:real@example.com/a"))
	})
	t.Run("PasswordHoldingAnAtSign", func(t *testing.T) {
		assert.Equal(t, "https://user:"+UriRedactedValue+"@example.com/a",
			UriCredentials("https://user:not@real@example.com/a"))
	})
	t.Run("NameHoldingAnAtSign", func(t *testing.T) {
		assert.Equal(t, "smtps://noreply@example.com:"+UriRedactedValue+"@mail.example.com/a",
			UriCredentials("smtps://noreply@example.com:notreal@mail.example.com/a"))
	})
	t.Run("NameWithoutPassword", func(t *testing.T) {
		assert.Equal(t, "https://"+UriRedactedValue+"@example.com/a",
			UriCredentials("https://ghp000000000000000000@example.com/a"))
	})
	t.Run("EmptyPassword", func(t *testing.T) {
		// Nothing follows the colon, so the name is what is left to hide.
		assert.Equal(t, "https://"+UriRedactedValue+"@example.com/a",
			UriCredentials("https://user:@example.com/a"))
	})
	t.Run("NothingToHide", func(t *testing.T) {
		// A marker here would report a removal that did not happen.
		assert.Equal(t, "https://@example.com/a", UriCredentials("https://@example.com/a"))
		assert.Equal(t, "https://:@example.com/a", UriCredentials("https://:@example.com/a"))
	})
	t.Run("PasswordWithoutAName", func(t *testing.T) {
		assert.Equal(t, "https://:"+UriRedactedValue+"@example.com/a",
			UriCredentials("https://:notreal@example.com/a"))
	})
	t.Run("InLongerText", func(t *testing.T) {
		out := UriCredentials("failed to download https://user:notreal@example.com/a (timeout)")
		assert.NotContains(t, out, "notreal")
		assert.Contains(t, out, "example.com/a")
	})
	t.Run("TwoUrls", func(t *testing.T) {
		out := UriCredentials("from https://a:1234@x.example to https://b:5678@y.example")
		assert.NotContains(t, out, "1234")
		assert.NotContains(t, out, "5678")
	})
	t.Run("NotAUrl", func(t *testing.T) {
		for _, s := range []string{
			"invalid key=value pair at a:b@c",
			"user@example.com",
			"dial https://example.com:8080 failed",
			"https://example.com/a?q=1:2@3",
			`{"endpoint":"https://api.example.com","user":"bob@example.com"}`,
			"https://[2001:db8::1]:8443/a",
			// An AD principal name is an identifier rather than a credential, and every shape a
			// directory renders it in keeps it out of the userinfo position.
			"ldap: bind as jdoe@example.com failed",
			"ldap://dc.example.com/dc=example,dc=com??sub?(userprincipalname=jdoe@example.com)",
			"ldaps://dc.example.com:636/CN=Users,DC=example,DC=com?(mail=jdoe@example.com)",
			"ldap: search ldap://dc.example.com/dc=example,dc=com failed for (userprincipalname=jdoe@example.com)",
		} {
			assert.Equal(t, s, UriCredentials(s))
		}
	})
	t.Run("Idempotent", func(t *testing.T) {
		out := UriCredentials("https://user:notreal@example.com/a")
		assert.Equal(t, out, UriCredentials(out))
	})
}

func TestUriRedactedName(t *testing.T) {
	// A name with no password beside it carries the secret in some conventions, and the two are
	// indistinguishable from the value alone.
	t.Run("NameWithoutPassword", func(t *testing.T) {
		assert.Equal(t, "https://"+UriRedactedValue+"@github.example.com/org/repo.git",
			UriRedacted("https://ghp000000000000000000@github.example.com/org/repo.git"))
	})
	t.Run("NameWithPasswordIsKept", func(t *testing.T) {
		assert.Equal(t, "https://proxy-user:"+UriRedactedValue+"@proxy.example.com:3128",
			UriRedacted("https://proxy-user:notreal@proxy.example.com:3128"))
	})
	t.Run("NoUserinfo", func(t *testing.T) {
		assert.Equal(t, "https://proxy.example.com:3128", UriRedacted("https://proxy.example.com:3128"))
	})
	t.Run("NothingToHide", func(t *testing.T) {
		// Redacted marks a password that is set and empty, which would report a removal that did
		// not happen, so the component is dropped instead.
		assert.Equal(t, "https://@proxy.example.com", UriRedacted("https://@proxy.example.com"))
		assert.Equal(t, "https://:@proxy.example.com", UriRedacted("https://:@proxy.example.com"))
	})
}

func TestLogUri(t *testing.T) {
	t.Run("ErrorShapes", func(t *testing.T) {
		// The URI shapes Error redacts in a message, which a log line can hold as well.
		for _, s := range []string{
			"get http://user:s3cret@host/x failed",
			"get 'http://user:s3cret@host/x' failed",
			"Get \"http://user:s3cret@host/x\": dial tcp: lookup host",
			"parse \"http://user:s3cret@host:x/\": invalid port \":x\" after host",
			"parse \"http://user:s3cret@ho st/\": invalid character",
			"get http://user:s3cret@[::1/x failed",
			"get http://user:s3cret@host/x?a=%zz&token=s3cret failed",
			"get http://user:s3c'ret@host/x failed",
			"get http://user:s3c%ret@host/x failed",
			"get http://user:s3c@ret@host/x failed",
			"get http://s3cret@host/x failed",
			"get HTTP://user:s3cret@host/x failed",
			"get http://host/x?ToKeN=s3cret#f failed",
			"get http://host/x?token=s3cret'. failed",
			"get http://user:s3cret@host/x" + strings.Repeat("a", LengthLimit) + " failed",
			"get http://host/x?token=s3cret" + strings.Repeat("a", LengthLimit) + " failed",
			"get http://a/?next=http://user:s3cret@host/&token=x failed",
			"get http://user:s3cret@host:x/?a=1 failed",
		} {
			assert.NotContains(t, LogUri(s), "ret", s[:min(len(s), 60)])
		}
	})
	t.Run("Userinfo", func(t *testing.T) {
		assert.Equal(t, "https://user:***@example.com/path?q=1", LogUri("https://user:secret@example.com/path?q=1"))
	})
	t.Run("QueryParam", func(t *testing.T) {
		assert.Equal(t, "https://api.example.com/v1?token=***", LogUri("https://api.example.com/v1?token=t0ken"))
	})
	t.Run("Plain", func(t *testing.T) {
		assert.Equal(t, "https://www.photoprism.app/", LogUri("https://www.photoprism.app/"))
	})
	t.Run("Malformed", func(t *testing.T) {
		result := LogUri("https://user:secret@exa mple.com/\tpath")
		assert.NotContains(t, result, "secret")
		assert.Contains(t, result, "user:***@")
	})
	t.Run("TwoUris", func(t *testing.T) {
		result := LogUri("https://a:pw@h1/x?token=T1 then https://b:pw@h2/y?token=T2")
		assert.Equal(t, "'https://a:***@h1/x?token=*** then https://b:***@h2/y?token=***'", result)
	})
	t.Run("TrailingText", func(t *testing.T) {
		assert.Equal(t, "'failed: https://h1/x?token=*** (timeout)'", LogUri("failed: https://h1/x?token=T (timeout)"))
	})
	t.Run("OverLengthLimit", func(t *testing.T) {
		// A URI the parser refuses by length keeps no query, which is where a token sits.
		long := "https://videos.example.com/v/1?token=capabilityT0ken&pad=" + strings.Repeat("a", LengthLimit)
		result := LogUri(long)
		assert.NotContains(t, result, "capabilityT0ken")
		assert.Contains(t, result, "https://videos.example.com/v/1?"+UriRedactedValue)
	})
	t.Run("MessageWithUri", func(t *testing.T) {
		result := LogUri(`Get "https://user:secret@example.com/a": i/o timeout`)
		assert.NotContains(t, result, "secret")
	})
	t.Run("NotAUri", func(t *testing.T) {
		// Text without a scheme is left to the text scrub, which does not re-encode it.
		assert.Equal(t, "'no scheme here'", LogUri("no scheme here"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "''", LogUri(""))
	})
	t.Run("InvalidPort", func(t *testing.T) {
		// The parser refuses the value, so the whole query goes rather than none of it.
		assert.Equal(t, "https://host:notaport/x?***", LogUri("https://host:notaport/x?token=T"))
	})
}

func TestUriRedactedText(t *testing.T) {
	t.Run("UnparsableWithoutQuery", func(t *testing.T) {
		for _, s := range []string{
			`parse "http://user:s3cret@host:x/": invalid port`,
			"get http://user:s3cret@host/x" + strings.Repeat("a", LengthLimit) + " failed",
		} {
			assert.NotContains(t, UriRedactedText(s), "s3cret", s[:min(len(s), 60)])
		}
	})
	t.Run("NoUri", func(t *testing.T) {
		assert.Equal(t, "no scheme here", UriRedactedText("no scheme here"))
	})
	t.Run("Userinfo", func(t *testing.T) {
		assert.Equal(t, "https://alice:***@host/v/1", UriRedactedText("https://alice:hunter2@host/v/1"))
	})
	t.Run("QueryParam", func(t *testing.T) {
		assert.Equal(t, "https://host/v/1?a=b&token=***", UriRedactedText("https://host/v/1?a=b&token=T"))
	})
	t.Run("InMessage", func(t *testing.T) {
		assert.Equal(t, `Get "https://host/v?token=***": i/o timeout`, UriRedactedText(`Get "https://host/v?token=T": i/o timeout`))
	})
	t.Run("EveryUri", func(t *testing.T) {
		assert.Equal(t, "a https://h1/?key=*** b https://h2/?key=***", UriRedactedText("a https://h1/?key=K b https://h2/?key=K"))
	})
	t.Run("Unparsable", func(t *testing.T) {
		result := UriRedactedText("https://user:pw@h\x7f/x?token=T")
		assert.NotContains(t, result, "token=T")
		assert.NotContains(t, result, "pw@")
	})
	t.Run("PlainText", func(t *testing.T) {
		assert.Equal(t, "token=T is not a uri", UriRedactedText("token=T is not a uri"))
	})
	t.Run("NoQueryKeepsSpelling", func(t *testing.T) {
		assert.Equal(t, "see https://{host}:{port}/{path}", UriRedactedText("see https://{host}:{port}/{path}"))
		assert.Equal(t, "${https://<host>", UriRedactedText("${https://<host>"))
	})
	t.Run("ApostropheInUserinfo", func(t *testing.T) {
		assert.Equal(t, "connect https://user:***@host/x", UriRedactedText("connect https://user:pa'ss@host/x"))
		assert.Equal(t, "https://***@host/x", UriRedactedText("https://o'brien@host/x"))
		assert.NotContains(t, LogUri("connect https://user:pa'ss@host/x"), "pa'ss")
		assert.NotContains(t, UriRedactedText("https://alice@example.com:pa'ss@host/x"), "pa'ss")
		assert.NotContains(t, UriRedactedText("https://u:pa'ss@h/r=ftp://x@y"), "pa'ss")
	})
}

func TestUriRedactedTextApostrophe(t *testing.T) {
	t.Run("InQueryValue", func(t *testing.T) {
		// An apostrophe is a valid sub-delimiter, so a parameter after one is still examined.
		s := UriRedactedText("https://example.com/video?filter='sample'&token=secret-value")

		assert.NotContains(t, s, "secret-value")
		assert.Contains(t, s, "filter=")
	})
	t.Run("QuotedByTheMessage", func(t *testing.T) {
		s := UriRedactedText("downloading 'https://example.com/v?token=secret-value' now")

		assert.NotContains(t, s, "secret-value")
		assert.Contains(t, s, "' now")
	})
	t.Run("LogUri", func(t *testing.T) {
		assert.NotContains(t, LogUri("https://example.com/v?a='b'&key=secret-value"), "secret-value")
	})
}

func TestUriQueriesRedacted(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "parse 'https://exa mple.com/cat.jpg?"+UriRedactedValue+"': invalid", UriQueriesRedacted("parse 'https://exa mple.com/cat.jpg?sig=abc123': invalid"))
		assert.Equal(t, "location /next?"+UriRedactedValue, UriQueriesRedacted("location /next?sig=abc123&a=b"))
		assert.Equal(t, "\"https://example.com/?"+UriRedactedValue+"\"", UriQueriesRedacted("\"https://example.com/?a=1\""))
	})
	t.Run("NoQuery", func(t *testing.T) {
		assert.Equal(t, "", UriQueriesRedacted(""))
		assert.Equal(t, "no query here", UriQueriesRedacted("no query here"))
		assert.Equal(t, "what? ok", UriQueriesRedacted("what? ok"))
		assert.Equal(t, "trailing?", UriQueriesRedacted("trailing?"))
	})
}

func TestUriDelimiter(t *testing.T) {
	t.Run("MatchesUriText", func(t *testing.T) {
		for r := rune(1); r <= 0x3000; r++ {
			if r >= 0xD800 && r <= 0xDFFF {
				continue
			}

			s := "https://a" + string(r) + "b"
			assert.Equal(t, uriText.FindString(s) != s, UriDelimiter(r), "%U", r)
		}
	})
	t.Run("Delimiters", func(t *testing.T) {
		for _, r := range " \t\n\f\r\"<>\\{}|^`" {
			assert.True(t, UriDelimiter(r), "%U", r)
		}
	})
	t.Run("NotDelimiters", func(t *testing.T) {
		for _, r := range "a:/@?=&'()\v\u0085\u00a0\u2028\u3000" {
			assert.False(t, UriDelimiter(r), "%U", r)
		}
	})
}

func TestUriPathStart(t *testing.T) {
	for path, expected := range map[string]string{
		"":                              "/",
		"/":                             "/",
		"/wp-login.php":                 "/wp-login.php",
		"/library":                      "/library",
		"/library/":                     "/library/...",
		"/library/albums/as6sg6bxpogaa": "/library/...",
		"/s/abc123/holiday":             "/s/...",
		"//s/abc123":                    "/s/...",
		"/i/acme/s/abc123":              "/i/...",
		"/api":                          "/api",
		"/api/s/abc123":                 "/api/...",
		"/api/v1/photos":                "/api/v1/photos",
		"/api/v1/t/hash/abc123/fit_720": "/api/v1/t/...",
		"/api/v1/videos/hash/abc/avc":   "/api/v1/videos/...",
	} {
		assert.Equal(t, expected, UriPathStart(path), path)
	}
}
