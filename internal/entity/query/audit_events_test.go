package query

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// auditTestTime is the time of the first audit event in the tests.
var auditTestTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// addAuditEvents replaces all audit events until the test ends.
func addAuditEvents(t *testing.T, events entity.AuditEvents, targets ...entity.AuditEventTarget) {
	t.Helper()

	reset := func() {
		require.NoError(t, UnscopedDb().Where("1 = 1").Delete(&entity.AuditEventTarget{}).Error)
		require.NoError(t, UnscopedDb().Where("1 = 1").Delete(&entity.AuditEvent{}).Error)
	}

	reset()
	t.Cleanup(reset)

	require.NoError(t, UnscopedDb().Create(&events).Error)

	if len(targets) > 0 {
		require.NoError(t, UnscopedDb().Create(&targets).Error)
	}
}

// findAuditEvents returns the IDs that the search finds.
func findAuditEvents(t *testing.T, f form.SearchAuditEvents) []uint {
	t.Helper()

	require.NoError(t, f.Validate())
	events, err := AuditEvents(f)
	require.NoError(t, err)

	return auditEventIDs(events)
}

// auditEventIDs returns the IDs of the events.
func auditEventIDs(events entity.AuditEvents) (ids []uint) {
	ids = []uint{}

	for _, e := range events {
		ids = append(ids, e.ID)
	}

	return ids
}

func TestAuditEvents(t *testing.T) {
	t.Run("Filters", func(t *testing.T) {
		alice, former := entity.UserFixtures.Get("alice"), rnd.GenerateUID(entity.UserUID)
		client := rnd.GenerateUID(entity.ClientUID)

		addAuditEvents(t, entity.AuditEvents{
			{ID: 1, EventTime: auditTestTime, UserUID: alice.UserUID, UserName: "old-name", Channel: "session", Action: "login", Outcome: "succeeded", Source: "web", ClientIP: "10.0.0.1"},
			{ID: 2, EventTime: auditTestTime.Add(time.Hour), UserUID: alice.UserUID, UserName: "alice", Channel: "download", Action: "zip", Outcome: "canceled", Source: "app", ClientName: "Phone", ClientIP: "10.0.0.2"},
			{ID: 3, EventTime: auditTestTime.Add(24 * time.Hour), UserUID: former, UserName: "former", Channel: "upload", Action: "upload", Outcome: "denied", Source: "oauth", ClientUID: client, ClientName: "Tablet"},
			{ID: 4, EventTime: auditTestTime.Add(48 * time.Hour), Channel: "session", Action: "login", Outcome: "denied", Source: "web", UserName: "guess"},
		})

		for name, c := range map[string]struct {
			f        form.SearchAuditEvents
			expected []uint
		}{
			"None":          {form.SearchAuditEvents{}, []uint{4, 3, 2, 1}},
			"Count":         {form.SearchAuditEvents{Count: 2}, []uint{4, 3}},
			"Before":        {form.SearchAuditEvents{Before: 3}, []uint{2, 1}},
			"BeforeFirst":   {form.SearchAuditEvents{Before: 1}, []uint{}},
			"BeforeOthers":  {form.SearchAuditEvents{Before: 100}, []uint{4, 3, 2, 1}},
			"UserUID":       {form.SearchAuditEvents{User: alice.UserUID}, []uint{2, 1}},
			"UserName":      {form.SearchAuditEvents{User: "Alice"}, []uint{2, 1}},
			"FormerUser":    {form.SearchAuditEvents{User: "Former"}, []uint{3}},
			"RemovedUID":    {form.SearchAuditEvents{User: former}, []uint{3}},
			"UnknownUser":   {form.SearchAuditEvents{User: "nobody"}, []uint{}},
			"ClientUID":     {form.SearchAuditEvents{Client: client}, []uint{3}},
			"ClientName":    {form.SearchAuditEvents{Client: "Phone"}, []uint{2}},
			"Source":        {form.SearchAuditEvents{Source: "web"}, []uint{4, 1}},
			"Channel":       {form.SearchAuditEvents{Channel: "session"}, []uint{4, 1}},
			"Channels":      {form.SearchAuditEvents{Channel: "session,upload"}, []uint{4, 3, 1}},
			"ChannelAction": {form.SearchAuditEvents{Channel: "session/logout,download/zip"}, []uint{2}},
			"ChannelsMixed": {form.SearchAuditEvents{Channel: "session/login,upload", Outcome: "denied"}, []uint{4, 3}},
			"OtherAction":   {form.SearchAuditEvents{Channel: "session/login", Action: "logout"}, []uint{}},
			"Action":        {form.SearchAuditEvents{Action: "zip"}, []uint{2}},
			"Outcome":       {form.SearchAuditEvents{Outcome: "denied"}, []uint{4, 3}},
			"IP":            {form.SearchAuditEvents{IP: "10.0.0.1"}, []uint{1}},
			"Combined":      {form.SearchAuditEvents{Channel: "session", Outcome: "denied"}, []uint{4}},
			"NoCombination": {form.SearchAuditEvents{User: "alice", Outcome: "denied"}, []uint{}},
			"After":         {form.SearchAuditEvents{After: "2026-01-02"}, []uint{4, 3}},
			"Until":         {form.SearchAuditEvents{Until: "2026-01-02"}, []uint{2, 1}},
			"Period":        {form.SearchAuditEvents{After: "2026-01-01T01:00:00Z", Until: "2026-01-02T00:00:01Z"}, []uint{3, 2}},
			"PeriodBefore":  {form.SearchAuditEvents{After: "2026-01-02", Before: 3}, []uint{}},
			"LaterPeriod":   {form.SearchAuditEvents{After: "2026-02-01"}, []uint{}},
		} {
			assert.Equal(t, c.expected, findAuditEvents(t, c.f), name)
		}
	})
	t.Run("Path", func(t *testing.T) {
		addAuditEvents(t, entity.AuditEvents{
			{ID: 1, EventTime: auditTestTime, Channel: "download", Action: "original", Path: "2026/Sommer/IMG_100%.jpg"},
			{ID: 2, EventTime: auditTestTime, Channel: "download", Action: "original", Path: "2026/Winter/IMG-1000.jpg"},
			{ID: 3, EventTime: auditTestTime, Channel: "download", Action: "original", Path: "2026/Fr\u00fchling/a!b.jpg"},
		})

		for path, expected := range map[string][]uint{
			"2026": {3, 2, 1}, "sommer": {1}, "WINTER": {2}, "IMG_": {1}, "100%": {1}, "%": {1}, "_": {1}, "a!b": {3},
			"fr\u00fchling": {3}, "6/S": {1}, `\`: {}, "img": {2, 1},
		} {
			assert.Equal(t, expected, findAuditEvents(t, form.SearchAuditEvents{Path: path}), path)
		}
	})
	t.Run("Files", func(t *testing.T) {
		addAuditEvents(t, entity.AuditEvents{
			{ID: 1, EventTime: auditTestTime, Channel: "update", Action: "batch", Data: []byte(`{"count":2,"files":["/2026/Sommer/IMG_100%.jpg","/2026/a \"b\".jpg"],"name":"Trip [2026]"}`)},
			{ID: 2, EventTime: auditTestTime, Channel: "upload", Action: "upload", Path: "2026/x.jpg", Data: []byte(`{"files":[{"name":"/2026/x.jpg","original":"IMG_7.jpg"}],"folder":"Sommer"}`)},
			{ID: 3, EventTime: auditTestTime, Channel: "webdav", Action: "delete", Path: "2026/Winter", Data: []byte(`{"files":7,"root":"originals"}`)},
			{ID: 4, EventTime: auditTestTime, Channel: "album", Action: "update", Data: []byte(`{"files":["/2026/Frühling.jpg"],"name":"IMG_7"}`)},
			{ID: 5, EventTime: auditTestTime, Channel: "album", Action: "update", Data: []byte(`not json "files":[`)},
			{ID: 6, EventTime: auditTestTime, Channel: "album", Action: "update", Data: []byte("\xff\x00{\"files\":[\"")},
		})

		for path, expected := range map[string][]uint{
			"sommer": {1}, "IMG_100%": {1}, `a "B"`: {1}, "img_7": {2}, "2026": {4, 3, 2, 1}, "_": {2, 1}, "fr\u00fchling": {4},
			"originals": {}, "folder": {}, "count": {}, `"]`: {}, "/2026/x": {2}, "trip": {}, "/x.jpg": {2}, "/026/x.jpg": {}, "/": {4, 3, 2, 1},
		} {
			assert.Equal(t, expected, findAuditEvents(t, form.SearchAuditEvents{Path: path}), path)
		}
	})
	t.Run("Picture", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo03")

		var files []string
		require.NoError(t, UnscopedDb().Model(&entity.File{}).Where("photo_uid = ?", photo.PhotoUID).Order("id").Pluck("file_uid", &files).Error)
		require.GreaterOrEqual(t, len(files), 2)

		// One of the files is deleted.
		var file entity.File
		require.NoError(t, UnscopedDb().Where("file_uid = ?", files[1]).Take(&file).Error)
		require.NoError(t, UnscopedDb().Model(&entity.File{}).Where("id = ?", file.ID).UpdateColumn("deleted_at", entity.Now()).Error)
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Model(&entity.File{}).Where("id = ?", file.ID).UpdateColumn("deleted_at", file.DeletedAt).Error)
		})

		other, gone := rnd.GenerateUID(entity.PhotoUID), rnd.GenerateUID(entity.PhotoUID)
		addAuditEvents(t, entity.AuditEvents{
			{ID: 1, EventTime: auditTestTime, Channel: "upload", Action: "upload"},
			{ID: 2, EventTime: auditTestTime, Channel: "download", Action: "zip"},
			{ID: 3, EventTime: auditTestTime, Channel: "delete", Action: "archive"},
			{ID: 4, EventTime: auditTestTime, Channel: "delete", Action: "delete"},
		},
			entity.AuditEventTarget{EventID: 1, TargetUID: files[1]},
			entity.AuditEventTarget{EventID: 2, TargetUID: photo.PhotoUID}, entity.AuditEventTarget{EventID: 2, TargetUID: files[0]},
			entity.AuditEventTarget{EventID: 2, TargetUID: files[1]}, entity.AuditEventTarget{EventID: 2, TargetUID: other},
			entity.AuditEventTarget{EventID: 3, TargetUID: other}, entity.AuditEventTarget{EventID: 4, TargetUID: gone},
			entity.AuditEventTarget{EventID: 4, TargetUID: "camera/12"},
		)

		assert.Equal(t, []uint{2, 1}, findAuditEvents(t, form.SearchAuditEvents{UID: photo.PhotoUID}))
		assert.Equal(t, []uint{2}, findAuditEvents(t, form.SearchAuditEvents{UID: files[0]}))
		assert.Equal(t, []uint{4}, findAuditEvents(t, form.SearchAuditEvents{UID: gone}))
		assert.Equal(t, []uint{4}, findAuditEvents(t, form.SearchAuditEvents{UID: "camera/12"}))
		assert.Equal(t, []uint{2}, findAuditEvents(t, form.SearchAuditEvents{UID: photo.PhotoUID, Channel: "download"}))
		assert.Empty(t, findAuditEvents(t, form.SearchAuditEvents{UID: rnd.GenerateUID(entity.PhotoUID)}))
	})
	t.Run("Steps", func(t *testing.T) {
		// The IDs on both sides of the limit between the two steps, also exactly there, and a clock that was set back.
		last := uint(3*auditEventsWindow + 10)
		limit := last - auditEventsWindow
		ids := []uint{1, 2, 3, 9000, 20000, 20001, 30000, limit - 2, limit - 1, limit, limit + 1, limit + 2, last - 100, last - 1, last}
		events := make(entity.AuditEvents, len(ids))

		for i, id := range ids {
			events[i] = entity.AuditEvent{ID: id, EventTime: auditTestTime.Add(time.Duration(i) * time.Minute), Channel: "download", Action: "original", Outcome: "succeeded"}

			if i%3 == 0 {
				events[i].Outcome = "denied"
			}

			if i >= 6 && i < 10 {
				events[i].EventTime = auditTestTime.Add(-time.Hour)
			}
		}

		addAuditEvents(t, events)

		// simple searches without limiting the IDs, and in a single step.
		simple := func(f form.SearchAuditEvents) (result []uint) {
			after, until, err := f.Period()
			require.NoError(t, err)

			result = []uint{}

			for _, e := range slices.Backward(events) {
				if (f.Before == 0 || e.ID < f.Before) && (f.Outcome == "" || e.Outcome == f.Outcome) &&
					(after.IsZero() || !e.EventTime.Before(after)) && (until.IsZero() || e.EventTime.Before(until)) && len(result) < f.Count {
					result = append(result, e.ID)
				}
			}

			return result
		}

		for _, f := range []form.SearchAuditEvents{
			{}, {Outcome: "denied"}, {Outcome: "succeeded"}, {Outcome: "failed"}, {After: "2026-01-01"}, {Until: "2026-01-01"},
			{After: "2026-01-01T00:03:00Z"}, {Until: "2026-01-01T00:12:00Z"}, {After: "2026-01-01T00:01:00Z", Until: "2026-01-01T00:11:00Z", Outcome: "denied"},
		} {
			for _, before := range append([]uint{0, last + 1}, ids...) {
				for _, count := range []int{1, 2, 5, 7, 8, 100} {
					f.Before, f.Count = before, count
					require.Equal(t, simple(f), findAuditEvents(t, f), "%+v", f)
				}
			}
		}
	})
	t.Run("Pages", func(t *testing.T) {
		var events entity.AuditEvents

		// Several entries have the same time.
		for id := uint(1); id <= 25; id++ {
			events = append(events, entity.AuditEvent{ID: id, EventTime: auditTestTime.Add(time.Duration(id/10) * time.Second), Channel: "download", Action: "original"})
		}

		addAuditEvents(t, events)

		var found []uint
		f := form.SearchAuditEvents{Count: 10, Channel: "download"}

		for page := range uint(4) {
			ids := findAuditEvents(t, f)

			if len(ids) == 0 {
				break
			}

			found = append(found, ids...)
			f.Before = ids[len(ids)-1]

			// Another entry is added in between, and one that was returned already is removed.
			require.NoError(t, UnscopedDb().Create(&entity.AuditEvent{ID: 26 + page, EventTime: auditTestTime, Channel: "download", Action: "original"}).Error)
			require.NoError(t, UnscopedDb().Where("id = ?", 25-page).Delete(&entity.AuditEvent{}).Error)
		}

		expected := auditEventIDs(events)
		slices.Reverse(expected)
		assert.Equal(t, expected, found)
	})
	t.Run("Empty", func(t *testing.T) {
		require.NoError(t, UnscopedDb().Where("1 = 1").Delete(&entity.AuditEvent{}).Error)
		assert.Empty(t, findAuditEvents(t, form.SearchAuditEvents{}))
	})
	t.Run("InvalidTime", func(t *testing.T) {
		_, err := AuditEvents(form.SearchAuditEvents{After: "x"})
		assert.Error(t, err)
	})
}

func TestAuditEvent(t *testing.T) {
	addAuditEvents(t, entity.AuditEvents{{ID: 7, EventTime: auditTestTime, Channel: "download", Action: "zip", Data: []byte(`{"count":2}`), RowHash: "hash"}})

	event, err := AuditEvent(7)
	require.NoError(t, err)
	assert.Equal(t, "zip", event.Action)
	assert.JSONEq(t, `{"count":2}`, string(event.Data))
	assert.Equal(t, "hash", event.RowHash)

	_, err = AuditEvent(8)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = AuditEvent(0)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestAuditEventsRange(t *testing.T) {
	addAuditEvents(t, entity.AuditEvents{
		{ID: 3, EventTime: auditTestTime.Add(time.Hour)}, {ID: 4, EventTime: auditTestTime}, {ID: 9, EventTime: auditTestTime.Add(2 * time.Hour)},
	})

	for name, c := range map[string]struct {
		f           form.SearchAuditEvents
		first, last uint
	}{
		"All":    {form.SearchAuditEvents{}, 3, 9},
		"After":  {form.SearchAuditEvents{After: "2026-01-01T01:00:00Z"}, 3, 9},
		"Until":  {form.SearchAuditEvents{Until: "2026-01-01T01:00:00Z"}, 4, 4},
		"Before": {form.SearchAuditEvents{Before: 9}, 3, 8},
		"Later":  {form.SearchAuditEvents{Before: 20}, 3, 9},
		"None":   {form.SearchAuditEvents{Before: 3}, 0, 0},
		"Empty":  {form.SearchAuditEvents{After: "2027-01-01"}, 0, 0},
	} {
		first, last, err := auditEventsRange(c.f)
		require.NoError(t, err, name)
		assert.Equal(t, c.first, first, name)
		assert.Equal(t, c.last, last, name)
	}

	_, _, err := auditEventsRange(form.SearchAuditEvents{Until: "x"})
	assert.Error(t, err)
}

func TestAuditEventsFilter(t *testing.T) {
	addAuditEvents(t, entity.AuditEvents{{ID: 1, EventTime: auditTestTime, Channel: "upload"}, {ID: 2, EventTime: auditTestTime, Channel: "download"}})

	stmt, err := auditEventsFilter(form.SearchAuditEvents{Channel: "upload"})
	require.NoError(t, err)

	// The conditions of one query are not added to the next.
	for _, id := range []uint{2, 1} {
		var events entity.AuditEvents
		require.NoError(t, stmt.Where("id = ?", id).Find(&events).Error)
		assert.Len(t, events, int(2-id))
	}

	_, err = auditEventsFilter(form.SearchAuditEvents{Until: "x"})
	assert.Error(t, err)
}

func TestAuditEventsChannels(t *testing.T) {
	cond, args := auditEventsChannels(nil)
	assert.Empty(t, cond)
	assert.Empty(t, args)

	cond, args = auditEventsChannels([]string{"upload", "webdav/upload", "service"})
	assert.Equal(t, "((channel = ? AND action = ?) OR channel IN ?)", cond)
	assert.Equal(t, []any{"webdav", "upload", []string{"upload", "service"}}, args)
}

func TestAuditEventsUser(t *testing.T) {
	alice, uid := entity.UserFixtures.Get("alice"), rnd.GenerateUID(entity.UserUID)

	// A username that is also a valid UID.
	named := entity.NewUser()
	named.UserName, named.UserRole = "ursulaschneider1", "guest"
	require.True(t, rnd.IsUID(named.UserName, entity.UserUID))
	require.NoError(t, named.Create())
	t.Cleanup(func() {
		UnscopedDb().Where("user_uid = ?", named.UserUID).Delete(&entity.UserDetails{})
		UnscopedDb().Where("user_uid = ?", named.UserUID).Delete(&entity.UserSettings{})
		UnscopedDb().Where("user_uid = ?", named.UserUID).Delete(&entity.User{})
	})

	for name, expected := range map[string][]string{named.UserName: {named.UserUID, named.UserName}, "alice": {alice.UserUID}, "ALICE": {alice.UserUID}, uid: {uid}, "nobody": {}, "": {}} {
		uids, err := auditEventsUser(name)
		require.NoError(t, err, name)
		assert.ElementsMatch(t, expected, uids, name)
	}
}

func TestAuditEventAccounts(t *testing.T) {
	alice, former := entity.UserFixtures.Get("alice"), rnd.GenerateUID(entity.UserUID)

	addAuditEvents(t, entity.AuditEvents{
		{ID: 1, EventTime: auditTestTime, UserUID: former, UserName: "zoe"},
		{ID: 2, EventTime: auditTestTime.Add(time.Hour), UserUID: former, UserName: "aaron"},
		{ID: 3, EventTime: auditTestTime, UserUID: alice.UserUID, UserName: "old-name"},
		{ID: 4, EventTime: auditTestTime, UserName: "guess"},
	})

	accounts, err := AuditEventAccounts()
	require.NoError(t, err)
	assert.Equal(t, []AuditEventAccount{{UID: former, Name: "aaron"}, {UID: alice.UserUID, Name: "alice"}}, accounts)

	addAuditEvents(t, entity.AuditEvents{{ID: 1, EventTime: auditTestTime}})
	accounts, err = AuditEventAccounts()
	require.NoError(t, err)
	assert.NotNil(t, accounts)
	assert.Empty(t, accounts)
}

func TestAuditEventClients(t *testing.T) {
	addAuditEvents(t, entity.AuditEvents{
		{ID: 1, EventTime: auditTestTime, ClientName: "Phone"}, {ID: 2, EventTime: auditTestTime, ClientName: "Phone"},
		{ID: 3, EventTime: auditTestTime, ClientName: "Desktop"}, {ID: 4, EventTime: auditTestTime},
	})

	clients, err := AuditEventClients()
	require.NoError(t, err)
	assert.Equal(t, []string{"Desktop", "Phone"}, clients)
}

func TestAuditEventsFile(t *testing.T) {
	for _, dialect := range []string{dsn.DialectMySQL, dsn.DialectSQLite, dsn.DialectPostgreSQL} {
		cond, args, err := auditEventsFile(dialect, `/a_"b"`)
		require.NoError(t, err)
		assert.Equal(t, 3, strings.Count(cond, "?"))
		assert.True(t, strings.HasPrefix(cond, "(") && strings.HasSuffix(cond, ")"), cond)
		assert.Equal(t, []any{`%/a!_"b"%`, `a!_"b"%`}, args[:2])
		assert.Contains(t, args[2], `/a!_\"b\"`)

		_, args, err = auditEventsFile(dialect, "/")
		require.NoError(t, err)
		assert.Len(t, args, 2, "not every path")
	}
}

func TestAuditEventTargets(t *testing.T) {
	addAuditEvents(t, entity.AuditEvents{{ID: 1, EventTime: auditTestTime}, {ID: 2, EventTime: auditTestTime}},
		entity.AuditEventTarget{EventID: 1, TargetUID: "ps6sg6be2lvl0yh7"}, entity.AuditEventTarget{EventID: 2, TargetUID: "ps6sg6be2lvl0yh7"},
		entity.AuditEventTarget{EventID: 2, TargetUID: "ps6sg6be2lvl0yh8"})

	t.Run("Found", func(t *testing.T) {
		uids, err := AuditEventTargets([]string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh9"})
		require.NoError(t, err)
		assert.Equal(t, []string{"ps6sg6be2lvl0yh7"}, uids, "named by two entries")
	})
	t.Run("Empty", func(t *testing.T) {
		uids, err := AuditEventTargets(nil)
		require.NoError(t, err)
		assert.Empty(t, uids)
	})
	t.Run("Error", func(t *testing.T) {
		require.NoError(t, Db().Callback().Query().Before("gorm:query").Register("test:targets", func(db *gorm.DB) { _ = db.AddError(gorm.ErrInvalidDB) }))
		t.Cleanup(func() { _ = Db().Callback().Query().Remove("test:targets") })
		_, err := AuditEventTargets([]string{"ps6sg6be2lvl0yh7"})
		assert.ErrorIs(t, err, gorm.ErrInvalidDB)
	})
}

func TestAuditEventDeletions(t *testing.T) {
	const photo, file, other = "ps6sg6be2lvl0yh7", "fs6sg6bw45bnlqdw", "ps6sg6be2lvl0yh8"

	addAuditEvents(t, entity.AuditEvents{
		{ID: 1, EventTime: auditTestTime, Channel: "delete", Action: "delete"}, {ID: 2, EventTime: auditTestTime, Channel: "delete", Action: "delete"},
		{ID: 3, EventTime: auditTestTime, Channel: "delete", Action: "archive"}, {ID: 4, EventTime: auditTestTime, Channel: "album", Action: "delete"},
	}, entity.AuditEventTarget{EventID: 1, TargetUID: photo}, entity.AuditEventTarget{EventID: 1, TargetUID: file}, entity.AuditEventTarget{EventID: 2, TargetUID: photo},
		entity.AuditEventTarget{EventID: 3, TargetUID: photo}, entity.AuditEventTarget{EventID: 3, TargetUID: other}, entity.AuditEventTarget{EventID: 4, TargetUID: other})

	t.Run("LatestFirst", func(t *testing.T) {
		result, err := AuditEventDeletions([]string{photo, file, other, "ps6sg6be2lvl0yh9"})
		require.NoError(t, err)
		assert.Equal(t, map[string][]uint{photo: {2, 1}, file: {1}}, result)
	})
	t.Run("Empty", func(t *testing.T) {
		result, err := AuditEventDeletions(nil)
		require.NoError(t, err)
		assert.Empty(t, result)
	})
	t.Run("Error", func(t *testing.T) {
		require.NoError(t, Db().Callback().Row().Before("gorm:row").Register("test:deletions", func(db *gorm.DB) { _ = db.AddError(gorm.ErrInvalidDB) }))
		t.Cleanup(func() { _ = Db().Callback().Row().Remove("test:deletions") })
		_, err := AuditEventDeletions([]string{photo})
		assert.ErrorIs(t, err, gorm.ErrInvalidDB)
	})
}
