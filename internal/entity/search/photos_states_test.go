package search

import (
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// overrideGrant sets the grant of the role on the resource until the test ends.
func overrideGrant(t *testing.T, resource acl.Resource, role acl.Role, grant acl.Grant) {
	t.Helper()

	acl.RulesMutex.Lock()
	saved, found := acl.Rules[resource][role]
	acl.Rules[resource][role] = grant
	acl.RulesMutex.Unlock()

	t.Cleanup(func() {
		acl.RulesMutex.Lock()
		defer acl.RulesMutex.Unlock()

		if found {
			acl.Rules[resource][role] = saved
		} else {
			delete(acl.Rules[resource], role)
		}
	})
}

// statesLogHook captures log entries until the test ends and then restores the previous hooks.
func statesLogHook(t *testing.T) *logtest.Hook {
	t.Helper()

	logger, ok := log.(*logrus.Logger)
	require.True(t, ok)

	saved := make(logrus.LevelHooks, len(logger.Hooks))
	for level, hooks := range logger.Hooks {
		saved[level] = append([]logrus.Hook(nil), hooks...)
	}

	hook := logtest.NewLocal(logger)
	t.Cleanup(func() { logger.ReplaceHooks(saved) })

	return hook
}

// TestDeniedPhotoState checks which visibility states a session may not select.
func TestDeniedPhotoState(t *testing.T) {
	admin := entity.SessionFixtures.Pointer("alice")
	visitor := entity.SessionFixtures.Pointer("visitor")

	t.Run("NoSession", func(t *testing.T) {
		assert.False(t, deniedPhotoState(nil, acl.ResourcePhotos, true, true, true, true))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.False(t, deniedPhotoState(admin, acl.ResourcePhotos, true, true, true, true))
	})
	t.Run("EachPermission", func(t *testing.T) {
		user := entity.UserFixtures.Get("guest")
		guest := &entity.Session{}
		guest.SetUser(&user)
		shared := acl.Grant{acl.AccessShared: true, acl.ActionSearch: true, acl.ActionView: true}
		with := func(perm acl.Permission) acl.Grant {
			g := acl.Grant{perm: true}
			for k, v := range shared {
				g[k] = v
			}
			return g
		}

		overrideGrant(t, acl.ResourcePhotos, acl.RoleGuest, with(acl.AccessPrivate))
		assert.False(t, deniedPhotoState(guest, acl.ResourcePhotos, true, false, false, false))
		assert.True(t, deniedPhotoState(guest, acl.ResourcePhotos, false, true, false, false))
		assert.True(t, deniedPhotoState(guest, acl.ResourcePhotos, false, false, true, false))

		overrideGrant(t, acl.ResourcePhotos, acl.RoleGuest, with(acl.ActionDelete))
		assert.True(t, deniedPhotoState(guest, acl.ResourcePhotos, true, false, false, false))
		assert.False(t, deniedPhotoState(guest, acl.ResourcePhotos, false, true, false, false))
		assert.False(t, deniedPhotoState(guest, acl.ResourcePhotos, false, false, true, false))
		assert.True(t, deniedPhotoState(guest, acl.ResourcePhotos, false, false, false, true))

		overrideGrant(t, acl.ResourcePhotos, acl.RoleGuest, with(acl.AccessArchived))
		assert.True(t, deniedPhotoState(guest, acl.ResourcePhotos, true, false, false, false))
		assert.False(t, deniedPhotoState(guest, acl.ResourcePhotos, false, true, false, false))
		assert.False(t, deniedPhotoState(guest, acl.ResourcePhotos, false, false, true, false))
		assert.True(t, deniedPhotoState(guest, acl.ResourcePhotos, false, false, false, true))

		overrideGrant(t, acl.ResourceFiles, acl.RoleGuest, with(acl.AccessAll))
		assert.False(t, deniedPhotoState(guest, acl.ResourcePhotos, false, false, false, true))

		overrideGrant(t, acl.ResourcePlaces, acl.RoleGuest, with(acl.AccessPrivate))
		assert.False(t, deniedPhotoState(guest, acl.ResourcePlaces, true, false, false, false))
		assert.True(t, deniedPhotoState(guest, acl.ResourcePhotos, true, false, false, false))
	})
	t.Run("Visitor", func(t *testing.T) {
		assert.False(t, deniedPhotoState(visitor, acl.ResourcePhotos, false, false, false, false))
		assert.True(t, deniedPhotoState(visitor, acl.ResourcePhotos, true, false, false, false))
		assert.True(t, deniedPhotoState(visitor, acl.ResourcePhotos, false, true, false, false))
		assert.True(t, deniedPhotoState(visitor, acl.ResourcePhotos, false, false, true, false))
		assert.True(t, deniedPhotoState(visitor, acl.ResourcePhotos, false, false, false, true))
		assert.True(t, deniedPhotoState(visitor, acl.ResourcePlaces, true, false, false, false))
	})
}

// statesAuditDenied waits for a denied search audit event of the session.
func statesAuditDenied(t *testing.T, sub <-chan event.Message, refID string) {
	t.Helper()

	select {
	case msg := <-sub:
		assert.Contains(t, msg.Fields["message"], refID)
		assert.Contains(t, msg.Fields["message"], "denied")
	case <-time.After(time.Second):
		t.Fatal("expected a denied audit event")
	}
}

// statesWarned reports whether a warning naming the album UID was logged.
func statesWarned(hook *logtest.Hook, albumUID string) bool {
	for _, entry := range hook.AllEntries() {
		if entry.Level == logrus.WarnLevel && strings.Contains(entry.Message, albumUID) {
			return true
		}
	}

	return false
}

// TestAuditSearchDenied checks that a refused search is recorded with the session and resource.
func TestAuditSearchDenied(t *testing.T) {
	sub := event.Subscribe(string(acl.ChannelAudit) + ".log.error")
	t.Cleanup(func() { event.Unsubscribe(sub) })

	t.Run("Visitor", func(t *testing.T) {
		visitor := entity.SessionFixtures.Pointer("visitor")
		auditSearchDenied(visitor, acl.ResourcePlaces)
		statesAuditDenied(t, sub.Receiver, visitor.RefID)
	})
	t.Run("UnknownIP", func(t *testing.T) {
		sess := &entity.Session{RefID: rnd.RefID(entity.SessionPrefix), ClientIP: "not an ip"}
		auditSearchDenied(sess, acl.ResourcePhotos)

		select {
		case msg := <-sub.Receiver:
			assert.Contains(t, msg.Fields["message"], sess.RefID)
			assert.NotContains(t, msg.Fields["message"], "not an ip")
		case <-time.After(time.Second):
			t.Fatal("expected a denied audit event")
		}
	})
}

// TestPhotosArchivedAccess checks that a role with library access finds archived pictures if it may view them, also
// without permission to delete, in search and by UID. The map accepts the filter, but shows no archived pictures.
func TestPhotosArchivedAccess(t *testing.T) {
	base := "archived-" + rnd.Base36(8)
	live := allowedFilterPhoto(t, base, "live", "Live", time.Date(2019, 7, 1, 12, 0, 0, 0, time.UTC))
	gone := allowedFilterPhoto(t, base, "gone", "Gone", time.Date(2020, 7, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", gone.ID).UpdateColumn("deleted_at", entity.Now()).Error)
	review := allowedFilterPhoto(t, base, "review", "Review", time.Date(2021, 7, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", review.ID).UpdateColumn("photo_quality", 1).Error)

	user := entity.UserFixtures.Get("guest")
	guest := &entity.Session{RefID: rnd.RefID(entity.SessionPrefix)}
	guest.SetUser(&user)

	for name, c := range map[string]struct {
		perm acl.Permission
		sees bool
	}{
		"View":   {acl.AccessArchived, true},
		"Delete": {acl.ActionDelete, true},
		"None":   {acl.ActionReact, false},
	} {
		t.Run(name, func(t *testing.T) {
			grant := acl.Grant{acl.AccessLibrary: true, acl.AccessPrivate: true, acl.ActionSearch: true, acl.ActionView: true, c.perm: true}
			overrideGrant(t, acl.ResourcePhotos, acl.RoleGuest, grant)
			overrideGrant(t, acl.ResourcePlaces, acl.RoleGuest, grant)

			visible, err := PhotoVisibleToSession(live.PhotoUID, guest)
			require.NoError(t, err)
			assert.True(t, visible)

			visible, err = PhotoVisibleToSession(gone.PhotoUID, guest)
			require.NoError(t, err)
			assert.Equal(t, c.sees, visible)
			assert.Equal(t, c.sees, PhotoSessionSeesEverything(guest))

			var count int64
			require.NoError(t, excludeRestrictedPhotos(UnscopedDb().Table("photos").Where("photos.photo_uid = ?", gone.PhotoUID), guest).Count(&count).Error)
			assert.Equal(t, c.sees, count == 1)

			found, _, err := UserPhotos(form.SearchPhotos{Query: "path:" + base + " archived:true", Count: 10}, guest)
			geo, geoErr := UserPhotosGeo(form.SearchPhotosGeo{Query: "path:" + base + " archived:true", Count: 10}, guest)
			inReview, _, reviewErr := UserPhotos(form.SearchPhotos{Query: "path:" + base + " review:true", Count: 10}, guest)
			geoReview, geoReviewErr := UserPhotosGeo(form.SearchPhotosGeo{Query: "path:" + base + " review:true", Count: 10}, guest)

			if c.sees {
				require.NoError(t, err)
				require.NoError(t, geoErr)
				require.NoError(t, reviewErr)
				require.NoError(t, geoReviewErr)
				assert.Equal(t, []string{gone.PhotoUID}, allowedFilterUIDs(found))
				assert.Empty(t, geo)
				assert.Equal(t, []string{review.PhotoUID}, allowedFilterUIDs(inReview))
				assert.Equal(t, []string{review.PhotoUID}, wordsGeoUIDs(geoReview))
			} else {
				assert.Equal(t, ErrForbidden, err)
				assert.Equal(t, ErrForbidden, geoErr)
				assert.Equal(t, ErrForbidden, reviewErr)
				assert.Equal(t, ErrForbidden, geoReviewErr)
			}

			// Archived pictures are only found if they are requested.
			found, _, err = UserPhotos(form.SearchPhotos{Query: "path:" + base, Quality: 3, Count: 10}, guest)
			require.NoError(t, err)
			assert.Equal(t, []string{live.PhotoUID}, allowedFilterUIDs(found))
		})
	}
}

// TestPhotosVisibilityGate checks that sessions cannot select visibility states they may not see.
func TestPhotosVisibilityGate(t *testing.T) {
	base := "states-" + rnd.Base36(8)
	zebra := allowedFilterPhoto(t, base, "zebra", "Zebra", time.Date(2019, 7, 1, 12, 0, 0, 0, time.UTC))
	lion := allowedFilterPhoto(t, base, "lion", "Lion", time.Date(2020, 7, 1, 12, 0, 0, 0, time.UTC))
	members := []string{zebra.PhotoUID, lion.PhotoUID}

	plain := allowedFilterAlbum(t, "States Plain "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
	states := map[string]*entity.Album{}
	for _, state := range []string{"private", "archived", "review", "hidden"} {
		states[state] = allowedFilterAlbum(t, "States "+state+" "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" "+state+":true")
	}

	unshared := allowedFilterAlbum(t, "States Unshared "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" private:true")

	var tokens []string
	for _, album := range append([]*entity.Album{plain}, states["private"], states["archived"], states["review"], states["hidden"]) {
		link := entity.NewUserLink(album.AlbumUID, entity.UserFixtures.Pointer("alice").UserUID)
		require.NoError(t, link.Save())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&link).Error })
		tokens = append(tokens, link.LinkToken)
	}

	visitor := *entity.SessionFixtures.Pointer("visitor")
	visitor.SetData(&entity.SessionData{Tokens: tokens})
	require.True(t, visitor.HasShare(plain.AlbumUID))

	user := entity.UserFixtures.Get("guest")
	for _, token := range tokens {
		require.Positive(t, user.RedeemToken(token))
	}
	t.Cleanup(func() {
		_ = entity.UnscopedDb().Where("user_uid = ? AND share_uid IN (?)", user.UserUID,
			[]string{plain.AlbumUID, states["private"].AlbumUID, states["archived"].AlbumUID, states["review"].AlbumUID, states["hidden"].AlbumUID}).
			Delete(&entity.UserShare{}).Error
	})
	guest := &entity.Session{RefID: rnd.RefID(entity.SessionPrefix)}
	guest.SetUser(&user)
	require.True(t, guest.HasShare(plain.AlbumUID))

	sub := event.Subscribe(string(acl.ChannelAudit) + ".log.error")
	t.Cleanup(func() { event.Unsubscribe(sub) })

	hook := statesLogHook(t)

	for name, sess := range map[string]*entity.Session{"Visitor": &visitor, "Guest": guest} {
		t.Run(name, func(t *testing.T) {
			t.Run("RequestRefused", func(t *testing.T) {
				for q, f := range map[string]form.SearchPhotos{
					"private":  {Scope: plain.AlbumUID, Private: true, Count: 10},
					"archived": {Scope: plain.AlbumUID, Query: "archived:true", Count: 10},
					"review":   {Scope: plain.AlbumUID, Review: true, Count: 10},
					"hidden":   {Scope: plain.AlbumUID, Query: "hidden:true", Count: 10},
					"filter":   {Scope: plain.AlbumUID, Filter: "private:true", Count: 10},
				} {
					_, _, err := UserPhotos(f, sess)
					assert.Equal(t, ErrForbidden, err, q)
					statesAuditDenied(t, sub.Receiver, sess.RefID)
				}
				for q, f := range map[string]form.SearchPhotosGeo{
					"private":  {Scope: plain.AlbumUID, Private: true, Count: 10},
					"archived": {Scope: plain.AlbumUID, Query: "archived:true", Count: 10},
					"review":   {Scope: plain.AlbumUID, Review: true, Count: 10},
				} {
					_, err := UserPhotosGeo(f, sess)
					assert.Equal(t, ErrForbidden, err, q)
					statesAuditDenied(t, sub.Receiver, sess.RefID)
				}
			})
			t.Run("StoredFilterEmpty", func(t *testing.T) {
				for state, album := range states {
					hook.Reset()
					results, _, err := UserPhotos(form.SearchPhotos{Scope: album.AlbumUID, Count: 10}, sess)
					require.NoError(t, err, state)
					assert.Empty(t, results, state)
					assert.True(t, statesWarned(hook, album.AlbumUID), state)

					if state == "hidden" {
						continue
					}

					hook.Reset()
					geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: album.AlbumUID, Count: 10}, sess)
					require.NoError(t, err, state)
					assert.Empty(t, geo, state)
					assert.True(t, statesWarned(hook, album.AlbumUID), state)
				}
			})
			t.Run("UnsharedStoredFilterRefused", func(t *testing.T) {
				_, _, err := UserPhotos(form.SearchPhotos{Scope: unshared.AlbumUID, Count: 10}, sess)
				assert.Equal(t, ErrForbidden, err)
				statesAuditDenied(t, sub.Receiver, sess.RefID)

				_, err = UserPhotosGeo(form.SearchPhotosGeo{Scope: unshared.AlbumUID, Count: 10}, sess)
				assert.Equal(t, ErrForbidden, err)
				statesAuditDenied(t, sub.Receiver, sess.RefID)
			})
			t.Run("PlainAlbumUnchanged", func(t *testing.T) {
				results, _, err := UserPhotos(form.SearchPhotos{Scope: plain.AlbumUID, Count: 10}, sess)
				require.NoError(t, err)
				assert.ElementsMatch(t, members, allowedFilterUIDs(results))

				geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: plain.AlbumUID, Count: 10}, sess)
				require.NoError(t, err)
				assert.ElementsMatch(t, members, wordsGeoUIDs(geo))
			})
		})
	}

	t.Run("AdminUnaffected", func(t *testing.T) {
		admin := entity.SessionFixtures.Pointer("alice")
		_, _, err := UserPhotos(form.SearchPhotos{Private: true, Count: 10}, admin)
		assert.NoError(t, err)
		_, err = UserPhotosGeo(form.SearchPhotosGeo{Private: true, Count: 10}, admin)
		assert.NoError(t, err)

		hook.Reset()
		_, _, err = UserPhotos(form.SearchPhotos{Scope: states["private"].AlbumUID, Count: 10}, admin)
		assert.NoError(t, err)
		assert.False(t, statesWarned(hook, states["private"].AlbumUID))
	})
	t.Run("NoSessionUnaffected", func(t *testing.T) {
		hook.Reset()
		_, _, err := Photos(form.SearchPhotos{Private: true, Scope: states["private"].AlbumUID, Count: 10})
		assert.NoError(t, err)
		assert.False(t, statesWarned(hook, states["private"].AlbumUID))
	})
}

func TestSessionSeesHidden(t *testing.T) {
	t.Run("Admin", func(t *testing.T) {
		assert.True(t, SessionSeesHidden(entity.SessionFixtures.Pointer("alice")))
	})
	t.Run("Visitor", func(t *testing.T) {
		assert.False(t, SessionSeesHidden(entity.SessionFixtures.Pointer("visitor")))
	})
	t.Run("FilesAccessAll", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("visitor")
		overrideGrant(t, acl.ResourceFiles, acl.RoleVisitor, acl.Grant{acl.AccessAll: true})
		assert.True(t, SessionSeesHidden(sess))
	})
	t.Run("NoSession", func(t *testing.T) {
		assert.True(t, SessionSeesHidden(nil))
	})
}
