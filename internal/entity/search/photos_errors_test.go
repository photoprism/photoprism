package search

import (
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestPhotosRequestErrors checks that the photo and map searches return errors that describe the request.
func TestPhotosRequestErrors(t *testing.T) {
	sess := entity.SessionFixtures.Pointer("alice")
	require.NotNil(t, sess)

	// search runs the photo and the map search with the same query and UID filter.
	search := func(query, uid string) (photosErr, geoErr error) {
		_, _, photosErr = UserPhotos(form.SearchPhotos{Query: query, UID: uid, Count: 10}, sess)
		_, geoErr = UserPhotosGeo(form.SearchPhotosGeo{Query: query, UID: uid, Count: 10}, sess)
		return photosErr, geoErr
	}

	t.Run("UnknownFilter", func(t *testing.T) {
		photosErr, geoErr := search("unknown:x", "")

		for _, err := range []error{photosErr, geoErr} {
			var filterErr *form.FilterError
			require.ErrorAs(t, err, &filterErr)
			msg, ok := RequestErrorMessage(err)
			assert.True(t, ok)
			assert.Equal(t, "unknown filter: unknown", msg)
		}
	})
	t.Run("UnknownFilterParam", func(t *testing.T) {
		_, _, photosErr := UserPhotos(form.SearchPhotos{Filter: "unknown:x", Count: 10}, sess)
		_, geoErr := UserPhotosGeo(form.SearchPhotosGeo{Filter: "unknown:x", Count: 10}, sess)

		for _, err := range []error{photosErr, geoErr} {
			msg, ok := RequestErrorMessage(err)
			assert.True(t, ok)
			assert.Equal(t, "unknown filter: unknown", msg)
		}
	})
	t.Run("AlbumScope", func(t *testing.T) {
		broken := &entity.Album{AlbumUID: rnd.GenerateUID(entity.AlbumUID), AlbumType: entity.AlbumMoment, AlbumTitle: "Broken Filter", AlbumFilter: "unknown:x"}
		require.NoError(t, broken.Create())
		t.Cleanup(func() { _ = broken.DeletePermanently() })

		// Capture the audit log to check that each refusal is audited.
		orig := event.AuditLog
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.TraceLevel)
		event.AuditLog = logger
		t.Cleanup(func() { event.AuditLog = orig })

		// A missing album and albums the session may not see give the same error.
		for _, scope := range []string{"as6sg6bxpogaaaaa", "as6sg6bxpogaaba8", broken.AlbumUID} {
			for _, restricted := range []*entity.Session{scopeSession("guest"), scopeVisitorWithShares()} {
				hook.Reset()
				_, _, err := UserPhotos(form.SearchPhotos{Scope: scope, Count: 10}, restricted)
				assert.Equal(t, ErrForbidden, err, scope)
				_, err = UserPhotosGeo(form.SearchPhotosGeo{Scope: scope, Count: 10}, restricted)
				assert.Equal(t, ErrForbidden, err, scope)
				assert.Len(t, hook.AllEntries(), 2, scope)
			}
		}

		// A session with library access learns which album is missing or has a broken filter.
		_, _, err := UserPhotos(form.SearchPhotos{Scope: "as6sg6bxpogaaaaa", Count: 10}, sess)
		assert.Equal(t, ErrInvalidId, err)
		_, _, err = UserPhotos(form.SearchPhotos{Scope: broken.AlbumUID, Count: 10}, sess)
		assert.Equal(t, ErrBadFilter, err)
		_, err = UserPhotosGeo(form.SearchPhotosGeo{Scope: broken.AlbumUID, Count: 10}, sess)
		assert.Equal(t, ErrBadFilter, err)
	})
	t.Run("InvalidId", func(t *testing.T) {
		for _, uid := range []string{"abc", "abc|ps6sg6be2lvl0y43", "as6sg6bxpogaaba8", "ps6sg6be2lvl0y43|fs6sg6bw45bnlqdw"} {
			photosErr, geoErr := search("", uid)
			assert.ErrorIs(t, photosErr, ErrInvalidId, uid)
			assert.ErrorIs(t, geoErr, ErrInvalidId, uid)
		}

		photosErr, geoErr := search("uid:abc", "")
		assert.ErrorIs(t, photosErr, ErrInvalidId)
		assert.ErrorIs(t, geoErr, ErrInvalidId)
	})
	t.Run("ValidIds", func(t *testing.T) {
		for _, uid := range []string{"ps6sg6be2lvl0y43", "fs6sg6bw45bnlqdw", "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"} {
			photos, _, err := UserPhotos(form.SearchPhotos{UID: uid, Count: 10}, sess)
			require.NoError(t, err, uid)
			require.NotEmpty(t, photos, uid)

			photoUID := photos[0].PhotoUID

			for _, p := range photos {
				assert.Contains(t, []string{p.PhotoUID, p.FileUID, p.FileHash}, uid)
				assert.Equal(t, photoUID, p.PhotoUID, uid)
			}

			geo, err := UserPhotosGeo(form.SearchPhotosGeo{UID: uid, Count: 10}, sess)
			require.NoError(t, err, uid)

			for _, p := range geo {
				assert.Equal(t, photoUID, p.PhotoUID, uid)
			}
		}
	})
}
