package form

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchAuditEvents_Validate(t *testing.T) {
	t.Run("Count", func(t *testing.T) {
		for count, expected := range map[int]int{-1: AuditEventsCount, 0: AuditEventsCount, 1: 1, 500: 500, 501: MaxAuditEventsCount} {
			f := SearchAuditEvents{Count: count}
			require.NoError(t, f.Validate())
			assert.Equal(t, expected, f.Count, count)
		}
	})
	t.Run("Success", func(t *testing.T) {
		f := SearchAuditEvents{
			User: " alice ", Client: "My Phone", Source: "web", Channel: "download, webdav/upload,download,", Action: "empty_archive",
			Outcome: "denied", IP: "2001:DB8:0::1", UID: "camera/12", Path: " 2026/100% ", After: "2026-12-01", Until: "2026-12-29T10:15:00+01:00",
		}
		require.NoError(t, f.Validate())
		assert.Equal(t, "alice", f.User)
		assert.Equal(t, "2001:db8::1", f.IP)
		assert.Equal(t, "2026/100%", f.Path)
		assert.Equal(t, []string{"download", "webdav/upload"}, f.Channels())
	})
	t.Run("Invalid", func(t *testing.T) {
		for name, f := range map[string]SearchAuditEvents{
			"Channel":        {Channel: "download,other"},
			"ChannelCase":    {Channel: "Download"},
			"ChannelComma":   {Channel: " , "},
			"ChannelAction":  {Channel: "webdav/"},
			"ActionChannel":  {Channel: "other/upload"},
			"ActionValue":    {Channel: "webdav/up'load"},
			"UTF8":           {Path: "\xff"},
			"Source":         {Source: "other"},
			"Outcome":        {Outcome: "success"},
			"Action":         {Action: "zip'"},
			"UID":            {UID: "ps6sg6be2lvl0yh7,ps6sg6be2lvl0yh8"},
			"UIDPath":        {UID: "a/b/c"},
			"IP":             {IP: "10.0.0"},
			"After":          {After: "yesterday"},
			"Until":          {Until: "2026-13-01"},
			"TimeWithoutUTC": {After: "2026-12-29T10:15:00"},
			"EmptyPeriod":    {After: "2026-12-02", Until: "2026-12-02"},
			"ReversedPeriod": {After: "2026-12-02", Until: "2026-12-01"},
			"NUL":            {Path: "a\x00b"},
			"Length":         {User: strings.Repeat("a", 1025)},
		} {
			assert.Error(t, f.Validate(), name)
		}
	})
}

func TestSearchAuditEvents_Channels(t *testing.T) {
	assert.Nil(t, (&SearchAuditEvents{}).Channels())
	assert.Nil(t, (&SearchAuditEvents{Channel: " , "}).Channels())
	assert.Equal(t, []string{"webdav"}, (&SearchAuditEvents{Channel: "webdav"}).Channels())
}

func TestSearchAuditEvents_Period(t *testing.T) {
	after, until, err := (&SearchAuditEvents{}).Period()
	require.NoError(t, err)
	assert.True(t, after.IsZero())
	assert.True(t, until.IsZero())

	after, until, err = (&SearchAuditEvents{After: "2026-12-01", Until: "2026-12-02T01:00:00+02:00"}).Period()
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), after)
	assert.Equal(t, time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC), until)

	_, _, err = (&SearchAuditEvents{After: "x"}).Period()
	assert.Error(t, err)
	_, _, err = (&SearchAuditEvents{Until: "x"}).Period()
	assert.Error(t, err)
}

func TestAuditEventTime(t *testing.T) {
	result, err := auditEventTime("2026-12-29T10:15:00Z")
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 29, 10, 15, 0, 0, time.UTC), result)

	result, err = auditEventTime("")
	require.NoError(t, err)
	assert.True(t, result.IsZero())

	_, err = auditEventTime("29.12.2026")
	assert.ErrorContains(t, err, "invalid time")
}
