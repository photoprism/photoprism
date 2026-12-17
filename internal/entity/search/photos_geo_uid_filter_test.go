package search

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestUserPhotosGeo_UidFilter checks that a uid filter the map search cannot use matches nothing.
func TestUserPhotosGeo_UidFilter(t *testing.T) {
	sess := entity.SessionFixtures.Pointer("alice")
	require.NotNil(t, sess)

	all, err := UserPhotosGeo(form.SearchPhotosGeo{Count: 1000}, sess)
	require.NoError(t, err)
	require.NotEmpty(t, all)

	for _, c := range uidFilterCases() {
		t.Run(c.name, func(t *testing.T) {
			idType, _ := rnd.ContainsType(SplitOr(c.uid))
			require.Equal(t, c.idType, idType)

			results, err := UserPhotosGeo(form.SearchPhotosGeo{UID: c.uid, Count: 1000}, sess)
			require.NoError(t, err)

			if !c.usable {
				assert.Empty(t, results)
				return
			}

			if c.uid == "" {
				assert.Len(t, results, len(all))
				return
			}

			// The filter selects the pictures of the photo and file UIDs or the file hash.
			photos, _, err := UserPhotos(form.SearchPhotos{UID: c.uid, Count: 100}, sess)
			require.NoError(t, err)

			uids := make([]string, 0, len(photos))

			for _, p := range photos {
				uids = append(uids, p.PhotoUID)
			}

			for _, r := range results {
				assert.Contains(t, uids, r.PhotoUID)
			}
		})
	}

	// A photo UID, file UID or file hash of a picture with a location finds it.
	for uid, photoUid := range map[string]string{"ps6sg6be2lvl0y43": "ps6sg6be2lvl0y43", "fs6sg6bqhhinlpli": "ps6sg6be2lvl0y43"} {
		results, err := UserPhotosGeo(form.SearchPhotosGeo{UID: uid, Count: 10}, sess)
		require.NoError(t, err, uid)
		require.Len(t, results, 1, uid)
		assert.Equal(t, photoUid, results[0].PhotoUID, uid)
	}

	i := slices.IndexFunc(all, func(r GeoResult) bool { return rnd.IsSHA1(r.FileHash) })
	require.GreaterOrEqual(t, i, 0, "no picture with a location has a SHA1 file hash")
	results, err := UserPhotosGeo(form.SearchPhotosGeo{UID: all[i].FileHash, Count: 10}, sess)
	require.NoError(t, err)
	require.NotEmpty(t, results)

	for _, r := range results {
		assert.Equal(t, all[i].PhotoUID, r.PhotoUID)
	}
}
