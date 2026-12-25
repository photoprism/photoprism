package search

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
)

func TestApplyPhotoFeatures(t *testing.T) {
	admin := entity.SessionFixtures.Pointer("alice")
	client := &entity.Session{AuthProvider: authn.ProviderClient.String()}
	guest := &entity.Session{}
	guest.SetUser(entity.UserFixtures.Pointer("guest"))

	t.Run("PrivateDisabled", func(t *testing.T) {
		frm := form.SearchPhotos{Public: true}
		ApplyPhotoFeatures(&frm, admin, false, false)
		assert.False(t, frm.Public)
	})
	t.Run("PrivateEnabled", func(t *testing.T) {
		frm := form.SearchPhotos{Public: true}
		ApplyPhotoFeatures(&frm, admin, true, false)
		assert.True(t, frm.Public)
	})
	t.Run("ReviewManager", func(t *testing.T) {
		frm := form.SearchPhotos{}
		ApplyPhotoFeatures(&frm, admin, true, true)
		assert.Equal(t, 0, frm.Quality)
		ApplyPhotoFeatures(&frm, client, true, true)
		assert.Equal(t, 0, frm.Quality)
		assert.Equal(t, 0, frm.MinQuality)
	})
	t.Run("ReviewOthers", func(t *testing.T) {
		frm := form.SearchPhotos{}
		ApplyPhotoFeatures(&frm, guest, true, true)
		assert.Equal(t, 3, frm.Quality)
		assert.Equal(t, 3, frm.MinQuality)
	})
	t.Run("ReviewScoped", func(t *testing.T) {
		for _, scope := range []string{"as6sg6bxpogaaba7", "as6sg6bxpogaaba7\xff"} {
			frm := form.SearchPhotos{Scope: scope}
			ApplyPhotoFeatures(&frm, guest, true, true)
			assert.Equal(t, 0, frm.Quality, "%q", scope)
			assert.Equal(t, 0, frm.MinQuality, "%q", scope)
		}
	})
	t.Run("ReviewEmptyScopeManager", func(t *testing.T) {
		for _, scope := range []string{"null", "null\xff", "0\x00"} {
			frm := form.SearchPhotos{Scope: scope}
			ApplyPhotoFeatures(&frm, admin, true, true)
			assert.Equal(t, 0, frm.MinQuality, "%q", scope)
		}
	})
	t.Run("ReviewEmptyScope", func(t *testing.T) {
		for _, scope := range []string{"0", "-1", "null", "none", " ", "null\xff", "0\x00", "none\xff", "-1\x00"} {
			frm := form.SearchPhotos{Scope: scope}
			ApplyPhotoFeatures(&frm, guest, true, true)
			assert.Equal(t, 3, frm.MinQuality, "%q", scope)
		}
	})
	t.Run("ReviewDisabled", func(t *testing.T) {
		frm := form.SearchPhotos{}
		ApplyPhotoFeatures(&frm, guest, true, false)
		assert.Equal(t, 0, frm.Quality)
		assert.Equal(t, 0, frm.MinQuality)
	})
	t.Run("Nil", func(t *testing.T) {
		ApplyPhotoFeatures(nil, guest, false, true)
	})
}

func TestApplyGeoFeatures(t *testing.T) {
	admin := entity.SessionFixtures.Pointer("alice")
	guest := &entity.Session{}
	guest.SetUser(entity.UserFixtures.Pointer("guest"))

	t.Run("PrivateDisabled", func(t *testing.T) {
		frm := form.SearchPhotosGeo{Public: true}
		ApplyGeoFeatures(&frm, admin, false, false)
		assert.False(t, frm.Public)
	})
	t.Run("PrivateEnabled", func(t *testing.T) {
		frm := form.SearchPhotosGeo{Public: true}
		ApplyGeoFeatures(&frm, admin, true, false)
		assert.True(t, frm.Public)
	})
	t.Run("ReviewManager", func(t *testing.T) {
		frm := form.SearchPhotosGeo{}
		ApplyGeoFeatures(&frm, admin, true, true)
		assert.Equal(t, 0, frm.Quality)
		assert.Equal(t, 0, frm.MinQuality)
	})
	t.Run("ReviewOthers", func(t *testing.T) {
		frm := form.SearchPhotosGeo{}
		ApplyGeoFeatures(&frm, guest, true, true)
		assert.Equal(t, 3, frm.Quality)
		assert.Equal(t, 3, frm.MinQuality)
	})
	t.Run("ReviewScoped", func(t *testing.T) {
		for _, scope := range []string{"as6sg6bxpogaaba7", "as6sg6bxpogaaba7\xff"} {
			frm := form.SearchPhotosGeo{Scope: scope}
			ApplyGeoFeatures(&frm, guest, true, true)
			assert.Equal(t, 0, frm.Quality, "%q", scope)
			assert.Equal(t, 0, frm.MinQuality, "%q", scope)
		}
	})
	t.Run("ReviewEmptyScopeManager", func(t *testing.T) {
		for _, scope := range []string{"null", "null\xff", "0\x00"} {
			frm := form.SearchPhotosGeo{Scope: scope}
			ApplyGeoFeatures(&frm, admin, true, true)
			assert.Equal(t, 0, frm.MinQuality, "%q", scope)
		}
	})
	t.Run("ReviewEmptyScope", func(t *testing.T) {
		for _, scope := range []string{"0", "-1", "null", "none", " ", "null\xff", "0\x00", "none\xff", "-1\x00"} {
			frm := form.SearchPhotosGeo{Scope: scope}
			ApplyGeoFeatures(&frm, guest, true, true)
			assert.Equal(t, 3, frm.MinQuality, "%q", scope)
		}
	})
	t.Run("ReviewDisabled", func(t *testing.T) {
		frm := form.SearchPhotosGeo{}
		ApplyGeoFeatures(&frm, guest, true, false)
		assert.Equal(t, 0, frm.Quality)
		assert.Equal(t, 0, frm.MinQuality)
	})
	t.Run("Nil", func(t *testing.T) {
		ApplyGeoFeatures(nil, guest, false, true)
	})
}

func TestReviewOnly(t *testing.T) {
	guest := &entity.Session{}
	guest.SetUser(entity.UserFixtures.Pointer("guest"))

	assert.True(t, reviewOnly(guest, true))
	assert.False(t, reviewOnly(guest, false))
	assert.False(t, reviewOnly(entity.SessionFixtures.Pointer("alice"), true))
}

// lowQualityPhoto lowers the quality of a picture the admin finds on the map below the reviewed quality, and
// restores it when the test ends.
func lowQualityPhoto(t *testing.T) entity.Photo {
	t.Helper()

	results, err := UserPhotosGeo(form.SearchPhotosGeo{Quality: reviewedQuality}, entity.SessionFixtures.Pointer("alice"))
	require.NoError(t, err)
	require.NotEmpty(t, results)

	var photo entity.Photo

	require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", results[0].PhotoUID).First(&photo).Error)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("photo_quality", 1).Error)

	t.Cleanup(func() {
		_ = entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).UpdateColumn("photo_quality", photo.PhotoQuality).Error
	})

	return photo
}

func TestPhotos_MinQuality(t *testing.T) {
	photo := lowQualityPhoto(t)

	// found reports whether a search for the picture with the query and minimum quality returns it.
	found := func(t *testing.T, query string, minQuality int) bool {
		results, _, err := UserPhotos(form.SearchPhotos{Query: "uid:" + photo.PhotoUID + " " + query, MinQuality: minQuality, Count: 10}, entity.SessionFixtures.Pointer("alice"))
		require.NoError(t, err)
		return len(results) > 0
	}

	t.Run("NoMinimum", func(t *testing.T) {
		assert.True(t, found(t, "quality:1", 0))
	})
	t.Run("QualityInQuery", func(t *testing.T) {
		assert.False(t, found(t, "quality:1", reviewedQuality))
		assert.False(t, found(t, "quality:0", reviewedQuality))
		assert.False(t, found(t, "", reviewedQuality))
	})
	t.Run("HigherQualityInQuery", func(t *testing.T) {
		frm := form.SearchPhotos{Query: "quality:4", MinQuality: reviewedQuality, Count: 1000}
		results, _, err := UserPhotos(frm, entity.SessionFixtures.Pointer("alice"))
		require.NoError(t, err)
		require.NotEmpty(t, results)
		for _, r := range results {
			assert.GreaterOrEqual(t, r.PhotoQuality, 4)
		}
	})
}

func TestPhotosGeo_MinQuality(t *testing.T) {
	photo := lowQualityPhoto(t)

	// found reports whether a map search for the picture with the query and minimum quality returns it.
	found := func(t *testing.T, query string, minQuality int) bool {
		results, err := UserPhotosGeo(form.SearchPhotosGeo{Query: "uid:" + photo.PhotoUID + " " + query, MinQuality: minQuality}, entity.SessionFixtures.Pointer("alice"))
		require.NoError(t, err)
		return len(results) > 0
	}

	t.Run("NoMinimum", func(t *testing.T) {
		assert.True(t, found(t, "quality:1", 0))
	})
	t.Run("QualityInQuery", func(t *testing.T) {
		assert.False(t, found(t, "quality:1", reviewedQuality))
		assert.False(t, found(t, "", reviewedQuality))
	})
}

func TestApplyAlbumFeatures(t *testing.T) {
	t.Run("PrivateDisabled", func(t *testing.T) {
		frm := form.SearchAlbums{Public: true}
		ApplyAlbumFeatures(&frm, false)
		assert.False(t, frm.Public)
	})
	t.Run("PrivateEnabled", func(t *testing.T) {
		frm := form.SearchAlbums{Public: true}
		ApplyAlbumFeatures(&frm, true)
		assert.True(t, frm.Public)
	})
	t.Run("Nil", func(t *testing.T) {
		ApplyAlbumFeatures(nil, false)
	})
}

func TestUserLabels(t *testing.T) {
	var label entity.Label

	if err := entity.Db().Where("photo_count > 0 AND label_nsfw = ? AND deleted_at IS NULL", false).Order("id").First(&label).Error; err != nil {
		t.Fatal(err)
	}

	if err := entity.Db().Model(&entity.Label{}).Where("id = ?", label.ID).UpdateColumn("label_nsfw", true).Error; err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = entity.Db().Model(&entity.Label{}).Where("id = ?", label.ID).UpdateColumn("label_nsfw", false).Error
	})

	frm := form.SearchLabels{UID: label.LabelUID, All: true, Count: 10}

	t.Run("Admin", func(t *testing.T) {
		results, err := UserLabels(frm, entity.SessionFixtures.Pointer("alice"))
		assert.NoError(t, err)
		assert.Len(t, results, 1)
	})
	t.Run("ClientWithoutUser", func(t *testing.T) {
		results, err := UserLabels(frm, &entity.Session{AuthProvider: authn.ProviderClient.String()})
		assert.NoError(t, err)
		assert.Empty(t, results)
	})
	t.Run("Guest", func(t *testing.T) {
		guest := &entity.Session{}
		guest.SetUser(entity.UserFixtures.Pointer("guest"))
		results, err := UserLabels(frm, guest)
		assert.NoError(t, err)
		assert.Empty(t, results)
	})
	t.Run("NoSession", func(t *testing.T) {
		results, err := UserLabels(frm, nil)
		assert.NoError(t, err)
		assert.Len(t, results, 1)
	})
	t.Run("VisibilityInQuery", func(t *testing.T) {
		guest := &entity.Session{}
		guest.SetUser(entity.UserFixtures.Pointer("guest"))
		query := frm
		query.Query = "public:false nsfw:true"
		results, err := UserLabels(query, guest)
		assert.NoError(t, err)
		assert.Empty(t, results)
		results, err = UserLabels(query, entity.SessionFixtures.Pointer("alice"))
		assert.NoError(t, err)
		assert.Len(t, results, 1)
	})
}

func TestSearchLabels(t *testing.T) {
	var label entity.Label

	require.NoError(t, entity.Db().Where("photo_count > 0 AND label_nsfw = ? AND deleted_at IS NULL", false).Order("id").First(&label).Error)
	require.NoError(t, entity.Db().Model(&entity.Label{}).Where("id = ?", label.ID).UpdateColumn("label_nsfw", true).Error)
	t.Cleanup(func() {
		_ = entity.Db().Model(&entity.Label{}).Where("id = ?", label.ID).UpdateColumn("label_nsfw", false).Error
	})

	frm := form.SearchLabels{Query: "public:false nsfw:true", UID: label.LabelUID, All: true, Count: 10}

	t.Run("All", func(t *testing.T) {
		results, err := searchLabels(frm, false)
		require.NoError(t, err)
		assert.Len(t, results, 1)
	})
	t.Run("PublicOnly", func(t *testing.T) {
		results, err := searchLabels(frm, true)
		require.NoError(t, err)
		assert.Empty(t, results)
	})
	t.Run("InvalidQuery", func(t *testing.T) {
		_, err := searchLabels(form.SearchLabels{Query: "unknown:x", Count: 10}, true)
		assert.Error(t, err)
	})
}

func TestLabelsPublicOnly(t *testing.T) {
	guest := &entity.Session{}
	guest.SetUser(entity.UserFixtures.Pointer("guest"))

	assert.False(t, LabelsPublicOnly(nil))
	assert.False(t, LabelsPublicOnly(entity.SessionFixtures.Pointer("alice")))
	assert.True(t, LabelsPublicOnly(guest))
	assert.True(t, LabelsPublicOnly(&entity.Session{AuthProvider: authn.ProviderClient.String()}))

	// clientOf returns a client session with the role, bound to the account if it is not nil.
	clientOf := func(role acl.Role, user *entity.User) *entity.Session {
		s := &entity.Session{AuthProvider: authn.ProviderAccessToken.String(), AuthMethod: authn.MethodJWT.String(), AuthIssuer: role.String() + ":test"}
		if user != nil {
			s.SetUser(user)
		}
		require.Equal(t, role, s.GetClientRole())
		return s
	}

	// A client role without private access limits a client of an admin to public labels.
	assert.True(t, LabelsPublicOnly(clientOf(acl.RoleInstance, entity.UserFixtures.Pointer("alice"))))
	assert.False(t, LabelsPublicOnly(clientOf(acl.RoleAdmin, entity.UserFixtures.Pointer("alice"))))
	assert.True(t, LabelsPublicOnly(clientOf(acl.RolePortal, nil)))
}

func TestAlbumTypeResource(t *testing.T) {
	for albumType, resource := range map[string]acl.Resource{
		entity.AlbumManual: acl.ResourceAlbums,
		entity.AlbumFolder: acl.ResourceFolders,
		entity.AlbumMoment: acl.ResourceMoments,
		entity.AlbumMonth:  acl.ResourceCalendar,
		entity.AlbumState:  acl.ResourcePlaces,
		"":                 acl.ResourceDefault,
		"album|folder":     acl.ResourceDefault,
	} {
		assert.Equal(t, resource, AlbumTypeResource(albumType), albumType)
	}
}
