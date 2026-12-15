package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMergeUnscanned(t *testing.T) {
	baseline := map[string]int{
		"internal/api/a.go\tevent.AuditInfo\tvalue":    2,
		"pro/internal/api/b.go\tevent.AuditWarn\tname": 1,
		"portal/internal/c.go\tevent.AuditErr\tid":     3,
	}
	t.Run("EditionsMissing", func(t *testing.T) {
		keys := map[string]int{"internal/api/a.go\tevent.AuditInfo\tvalue": 1}

		merged := mergeUnscanned(keys, baseline, []string{"internal", "pkg"})

		assert.Equal(t, map[string]int{
			"internal/api/a.go\tevent.AuditInfo\tvalue":    1,
			"pro/internal/api/b.go\tevent.AuditWarn\tname": 1,
			"portal/internal/c.go\tevent.AuditErr\tid":     3,
		}, merged)
	})
	t.Run("AllScanned", func(t *testing.T) {
		keys := map[string]int{"internal/api/a.go\tevent.AuditInfo\tvalue": 1}

		merged := mergeUnscanned(keys, baseline, []string{"internal", "pkg", "pro/internal", "portal/internal"})

		assert.Equal(t, keys, merged)
	})
	t.Run("FileScanned", func(t *testing.T) {
		old := map[string]int{"internal/api/a.go\tevent.AuditInfo\tvalue": 2, "internal/api/b.go\tevent.AuditInfo\tvalue": 1}

		lower := mergeUnscanned(map[string]int{"internal/api/a.go\tevent.AuditInfo\tvalue": 1}, old, []string{"internal/api/a.go"})
		assert.Equal(t, map[string]int{"internal/api/a.go\tevent.AuditInfo\tvalue": 1, "internal/api/b.go\tevent.AuditInfo\tvalue": 1}, lower)

		removed := mergeUnscanned(map[string]int{}, old, []string{"internal/api/a.go"})
		assert.Equal(t, map[string]int{"internal/api/b.go\tevent.AuditInfo\tvalue": 1}, removed)
	})
	t.Run("EmptyBaseline", func(t *testing.T) {
		keys := map[string]int{"internal/api/a.go\tevent.AuditInfo\tvalue": 1}

		assert.Equal(t, keys, mergeUnscanned(keys, map[string]int{}, []string{"internal"}))
	})
}

func TestUnderRoot(t *testing.T) {
	t.Run("Inside", func(t *testing.T) {
		assert.True(t, underRoot("internal/api/a.go", []string{"internal"}))
		assert.True(t, underRoot("pro/internal/api/b.go", []string{"internal", "pro/internal/"}))
		assert.True(t, underRoot("internal/api/a.go", []string{"./internal"}))
		assert.True(t, underRoot("internal/api/a.go", []string{"."}))
		assert.True(t, underRoot("internal/api/a.go", []string{"internal/api/a.go"}))
		assert.True(t, underRoot("internal/api/a.go", []string{"./internal/api/a.go"}))
	})
	t.Run("Outside", func(t *testing.T) {
		assert.False(t, underRoot("pro/internal/api/b.go", []string{"internal", "pkg"}))
		assert.False(t, underRoot("internalx/a.go", []string{"internal"}))
		assert.False(t, underRoot("internal/api/a.go", nil))
		assert.False(t, underRoot("internal/api/a.go.orig", []string{"internal/api/a.go"}))
		assert.False(t, underRoot("internal/api/b.go", []string{"internal/api/a.go"}))
	})
}

func TestCheckRoot(t *testing.T) {
	t.Run("AuditWarnSometimes", func(t *testing.T) {
		dir := t.TempDir()
		src := `package x

func f(s any, name string) {
	event.AuditWarnSometimes(s, []string{"share", "user %s", name}, name)
	event.AuditWarnSometimes(s, []string{"share", "user %s"}, name)
	event.AuditWarnSometimes(s, []string{"share", name})
	event.AuditWarn([]string{"share", name}, name)
}
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600))

		findings, err := checkRoot(dir)

		require.NoError(t, err)
		require.Len(t, findings, 2)
		assert.Equal(t, "event.AuditWarnSometimes", findings[0].Call)
		assert.Equal(t, 4, findings[0].Line)
		assert.Equal(t, "event.AuditWarn", findings[1].Call)
	})
	t.Run("SystemSometimes", func(t *testing.T) {
		dir := t.TempDir()
		src := `package x

func f(s, level any, name string) {
	event.SystemErrorSometimes(s, []string{"places", "resolve %s", name}, name)
	event.SystemErrorSometimes(s, []string{"places", "resolve %s"}, name)
	event.SystemWarnSometimes(s, []string{"places", name}, name)
	event.SystemWarnSometimes(s, []string{"places", name})
	event.SystemError([]string{"places", name}, name)
	event.SystemWarnSometimes(s, []string{name, "resolve %s"}, name)
	event.System(level, []string{"places", name}, name)
	event.Audit(level, []string{"share", name}, name)
}
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600))

		findings, err := checkRoot(dir)

		require.NoError(t, err)
		require.Len(t, findings, 5)
		assert.Equal(t, "event.SystemErrorSometimes", findings[0].Call)
		assert.Equal(t, 4, findings[0].Line)
		assert.Equal(t, "event.SystemWarnSometimes", findings[1].Call)
		assert.Equal(t, 6, findings[1].Line)
		assert.Equal(t, "event.SystemError", findings[2].Call)
		assert.Equal(t, "event.System", findings[3].Call)
		assert.Equal(t, 10, findings[3].Line)
		assert.Equal(t, "event.Audit", findings[4].Call)
		assert.Equal(t, 11, findings[4].Line)
	})
	t.Run("AuditThrottled", func(t *testing.T) {
		dir := t.TempDir()
		src := `package x

func f(name string) {
	event.AuditThrottled("public mode oauth token", []string{"oauth2", "user %s", name}, name)
	event.AuditThrottled("public mode oauth token", []string{"oauth2", "user %s"}, name)
	event.AuditThrottled(name, []string{"oauth2", "user %s"}, name)
}
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600))

		findings, err := checkRoot(dir)

		require.NoError(t, err)
		require.Len(t, findings, 2)
		assert.Equal(t, "event.AuditThrottled", findings[0].Call)
		assert.Equal(t, 4, findings[0].Line)
		assert.Equal(t, "event.AuditThrottled", findings[1].Call)
		assert.Equal(t, 6, findings[1].Line)
		assert.Equal(t, "name", findings[1].Segment)
	})
	t.Run("RateLimitExceeded", func(t *testing.T) {
		dir := t.TempDir()
		src := `package x

func f(ip, path string) {
	event.RateLimitExceeded(ip, "share")
	event.RateLimitExceeded(ip, "ips", path)
	event.RateLimitExceeded(ip, path)
}
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600))

		findings, err := checkRoot(dir)

		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Equal(t, "event.RateLimitExceeded", findings[0].Call)
		assert.Equal(t, "path", findings[0].Segment)
		assert.Equal(t, 6, findings[0].Line)
	})
	t.Run("CrossSiteRefused", func(t *testing.T) {
		dir := t.TempDir()
		src := `package x

func f(ip, name string) {
	event.CrossSiteRefused(ip, "session")
	event.CrossSiteRefused(ip, name)
}
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600))

		findings, err := checkRoot(dir)

		require.NoError(t, err)
		require.Len(t, findings, 1)
		assert.Equal(t, "event.CrossSiteRefused", findings[0].Call)
		assert.Equal(t, "name", findings[0].Segment)
		assert.Equal(t, 5, findings[0].Line)
	})
	t.Run("SessionEvent", func(t *testing.T) {
		dir := t.TempDir()
		src := `package x

func f(ip, name, action, method string, err error) {
	event.SessionWarn(event.SessionEvent{ClientIP: ip, UserName: name, Action: event.SessionLogin, Method: "ldap", Outcome: status.Error(err)})
	event.SessionWarn(event.SessionEvent{ClientIP: ip, Source: authn.SourceWebDAV, Action: event.SessionLogin, Method: authn.ProviderLDAP.String(), Outcome: authn.ErrInvalidPassword.Error()})
	event.SessionWarn(event.SessionEvent{ClientIP: ip, UserName: name, Outcome: "invalid password"})
	event.SessionWarn(event.SessionEvent{ClientIP: ip, Action: action, Method: method, Outcome: name + "!"})
	event.SessionWarn(event.SessionEvent{ClientIP: ip, Action: event.SessionLogin, Method: authn.Provider(name).String(), Outcome: "x"})
	event.SessionWarn(event.SessionEvent{ClientIP: ip, Action: event.SessionLogin, Method: event.MessageSep, Outcome: "x"})
}
`
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600))

		findings, err := checkRoot(dir)

		require.NoError(t, err)
		require.Len(t, findings, 6)
		assert.Equal(t, "Action: missing", findings[0].Segment)
		assert.Equal(t, 6, findings[0].Line)
		assert.Equal(t, "Action: action", findings[1].Segment)
		assert.Equal(t, "Method: method", findings[2].Segment)
		assert.Equal(t, `Outcome: name + "!"`, findings[3].Segment)
		assert.Equal(t, "event.SessionEvent", findings[3].Call)
		assert.Equal(t, "Method: authn.Provider(name).String()", findings[4].Segment, "a call that takes a value is not a named value")
		assert.Equal(t, "Method: event.MessageSep", findings[5].Segment, "only event.Session values are named values")
	})
}
