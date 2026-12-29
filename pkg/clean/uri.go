package clean

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/photoprism/photoprism/pkg/txt"
)

// UriRedactedValue replaces a credential removed from a URI.
const UriRedactedValue = txt.Masked

// uriRedactedEncoded is the marker as URL encoding renders it, which the query writer applies.
var uriRedactedEncoded = url.QueryEscape(UriRedactedValue)

// uriUserinfo matches the userinfo of a URL wherever one appears in a longer text. The class
// excludes the characters RFC 3986 keeps out of a URI, so a compact JSON or key=value list that
// happens to hold a scheme and an at sign is not treated as one.
var uriUserinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)([^\s/?#"'<>\\{}|^` + "`" + `]*)@`)

// UriCredentials replaces the credentials of every URL a text contains. It matches on the text
// rather than on a known value, so it applies wherever a URL was rendered into a message.
//
// A password is the secret and the name beside it is not, so that name is kept. A userinfo with no
// password cannot be told apart from a token, so all of it goes.
func UriCredentials(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}

	return uriUserinfo.ReplaceAllStringFunc(s, func(match string) string {
		m := uriUserinfo.FindStringSubmatch(match)
		user, password, _ := strings.Cut(m[2], ":")

		switch {
		case user == "" && password == "":
			// Nothing was there, so a marker would report a removal that did not happen.
			return match
		case password != "":
			return m[1] + user + ":" + UriRedactedValue + "@"
		}

		return m[1] + UriRedactedValue + "@"
	})
}

// UriPathStart returns the start of a URL path for logs, i.e. the first segment, or the resource if it is a path of the
// API, followed by "/..." if there is more. The rest can identify a user, a file, or a share.
func UriPathStart(s string) string {
	segments := strings.Split(strings.TrimLeft(s, "/"), "/")
	n := 1

	if len(segments) > 1 && segments[0] == "api" && segments[1] == "v1" {
		n = 3
	}

	if len(segments) <= n {
		return "/" + strings.Join(segments, "/")
	}

	return "/" + strings.Join(segments[:n], "/") + "/..."
}

// uriCredentialParams are the query parameter names whose value is treated as a credential.
// Matched as substrings of the lowercased name, so "X-Api-Key" and "access_token" are covered.
var uriCredentialParams = []string{"key", "token", "secret", "password", "passwd", "pwd", "auth", "credential", "sig", "signature"}

// Uri removes invalid character from an uri string.
func Uri(s string) string {
	if s == "" || len(s) > LengthLimit {
		return ""
	} else if strings.Contains(s, "..") {
		return ""
	}

	// Trim whitespace.
	s = strings.TrimSpace(s)

	if uri, err := url.Parse(s); err != nil {
		return ""
	} else {
		return uri.String()
	}
}

// UriRedacted removes the credentials a URI carries, in the userinfo and in a query parameter,
// while preserving its other components. A service endpoint commonly authenticates through a
// query parameter rather than through the userinfo, so removing only the latter would leave a
// value that reads as redacted next to one that is not.
func UriRedacted(s string) string {
	if s == "" || len(s) > LengthLimit {
		return ""
	}

	// Trim whitespace.
	s = strings.TrimSpace(s)

	uri, err := url.Parse(s)

	if err != nil {
		return ""
	}

	q, err := url.ParseQuery(uri.RawQuery)

	// Only a query that parses can be examined parameter by parameter, so one that does not is
	// masked as a whole.
	if err != nil {
		uri.RawQuery = UriRedactedValue
	} else if len(q) > 0 {
		redacted := false

		for name, values := range q {
			if !UriCredentialParam(name) {
				continue
			}

			for i := range values {
				values[i] = UriRedactedValue
			}

			q[name] = values
			redacted = true
		}

		if redacted {
			uri.RawQuery = q.Encode()
		}
	}

	// The marker is percent-encoded by the query writer, so it is restored afterwards, and the
	// userinfo is replaced on the rendered text for the same reason.
	return UriCredentials(strings.ReplaceAll(uri.String(), uriRedactedEncoded, UriRedactedValue))
}

// uriText matches a URI wherever it appears in a longer text, ending at the first character a URI
// cannot hold, so the words and quotes around it stay outside the match. An apostrophe is a valid
// sub-delimiter and is matched, because stopping at one would leave the rest of the query
// unexamined; a trailing one is given back below, as that is the message quoting the URI.
var uriText = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"<>\\{}|^` + "`" + `]*`)

// UriDelimiter reports whether r ends a URI in text as UriRedactedText reads it, i.e. an ASCII space
// or one of the characters uriText excludes.
func UriDelimiter(r rune) bool {
	switch r {
	case '\t', '\n', '\f', '\r', ' ', '"', '<', '>', '\\', '{', '}', '|', '^', '`':
		return true
	default:
		return false
	}
}

// uriQuery matches a query string, including one in a relative or malformed URL.
var uriQuery = regexp.MustCompile(`\?[^\s'"<>]+`)

// UriQueriesRedacted replaces every query string in s with the redaction marker, including those in
// relative or malformed URLs that UriRedactedText does not recognize.
func UriQueriesRedacted(s string) string {
	if !strings.Contains(s, "?") {
		return s
	}

	return uriQuery.ReplaceAllString(s, "?"+UriRedactedValue)
}

// UriRedactedText replaces every URI a text contains with its redacted form, and masks the whole
// query of one the parser refuses, which includes a URI over LengthLimit. Text holding no URI is
// returned as it is, so an ordinary message is neither re-encoded nor truncated.
func UriRedactedText(s string) string {
	if !strings.Contains(s, "://") {
		return s
	}

	return uriText.ReplaceAllStringFunc(s, func(uri string) string {
		// A trailing apostrophe closes a quote in the message around the URI rather than
		// belonging to it, so it is set aside and restored afterwards.
		quoted := ""

		for strings.HasSuffix(uri, "'") {
			uri, quoted = uri[:len(uri)-1], quoted+"'"
		}

		// Without a query or an at sign there is nothing to redact, so the URI keeps the spelling of the text.
		if !strings.ContainsAny(uri, "?@") {
			return uri + quoted
		} else if redacted := UriRedacted(uri); redacted != "" {
			return redacted + quoted
		} else if i := strings.IndexByte(uri, '?'); i > 0 {
			return UriCredentials(uri[:i]) + "?" + UriRedactedValue + quoted
		}

		return UriCredentials(uri) + quoted
	})
}

// LogUri returns text sanitized for a log line, with the credentials in the userinfo and query of
// every URI with a scheme it holds removed. Fragments and references without a scheme are left as they are.
func LogUri(s string) string {
	// Applied to the whole text first, since re-encoding a query would hide a URL nested in it.
	return Log(UriRedactedText(UriCredentials(s)))
}

// UriCredentialParam reports whether a query parameter name is one whose value must not be shown.
func UriCredentialParam(name string) bool {
	name = strings.ToLower(name)

	for _, s := range uriCredentialParams {
		if strings.Contains(name, s) {
			return true
		}
	}

	return false
}
