package search

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestSessionGrantsPhotos(t *testing.T) {
	t.Run("NilUnrestricted", func(t *testing.T) {
		assert.True(t, sessionGrantsPhotos(nil, acl.AccessPrivate))
		assert.True(t, sessionGrantsPhotos(nil, acl.ActionDelete))
	})
	t.Run("AdminGranted", func(t *testing.T) {
		s := scopeSession("alice")
		assert.True(t, sessionGrantsPhotos(s, acl.AccessPrivate))
		assert.True(t, sessionGrantsPhotos(s, acl.ActionDelete))
		assert.True(t, sessionGrantsPhotos(s, acl.AccessLibrary))
	})
	t.Run("GuestDeniedPrivate", func(t *testing.T) {
		s := scopeSession("guest")
		assert.False(t, sessionGrantsPhotos(s, acl.AccessPrivate))
		assert.False(t, sessionGrantsPhotos(s, acl.ActionDelete))
	})
	t.Run("ClientRoleLimitsPrivilegedUser", func(t *testing.T) {
		// A restricted client role limits access even when a privileged user is attached, so a
		// client cannot inherit a library user's whole-library reach (the client and user roles
		// are intersected).
		client := &entity.Client{ClientRole: acl.RoleInstance.String(), AuthProvider: authn.ProviderClient.String()}
		s := &entity.Session{}
		s.SetClient(client)
		s.SetUser(entity.UserFixtures.Pointer("alice")) // admin user
		assert.True(t, s.IsClient())
		assert.Equal(t, acl.RoleInstance, s.GetClientRole())
		// RoleInstance (GrantSearchShared) lacks AccessPrivate, so the intersection denies it even
		// though the admin user alone would grant it.
		assert.False(t, sessionGrantsPhotos(s, acl.AccessPrivate))
		assert.False(t, sessionGrantsAnyPhotos(s, acl.Permissions{acl.AccessAll, acl.AccessLibrary}))
	})
}

func TestSessionGrantsAnyPhotos(t *testing.T) {
	t.Run("NilTrue", func(t *testing.T) {
		assert.True(t, sessionGrantsAnyPhotos(nil, acl.Permissions{acl.AccessAll, acl.AccessLibrary}))
	})
	t.Run("AdminLibrary", func(t *testing.T) {
		assert.True(t, sessionGrantsAnyPhotos(scopeSession("alice"), acl.Permissions{acl.AccessAll, acl.AccessLibrary}))
	})
	t.Run("GuestNoLibrary", func(t *testing.T) {
		assert.False(t, sessionGrantsAnyPhotos(scopeSession("guest"), acl.Permissions{acl.AccessAll, acl.AccessLibrary}))
	})
}

// Fixture identifiers used by the scope tests. In the public repo only the admin,
// guest, and visitor roles are available, so these tests cover the admin (full access)
// and guest (shared-only) paths; viewer/user behavior is validated in the
// edition-specific repositories.
const (
	scopeNormalPhotoUID  = "ps6sg6be2lvl0yh7"                         // not private, not archived
	scopePrivatePhotoUID = "ps6sg6be2lvl0y13"                         // "Photo06", private
	scopeNormalFileHash  = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818" // file of a non-private photo
	scopePrivateFileHash = "pcad9a68fa6acc5c5ba965adf6ec465ca42fd917" // "Photo06.png", private photo

	// scopeFolderPhotoUID and scopeFolderFileHash belong to the "april-1990" folder (smart) album,
	// whose members derive from a path filter rather than photos_albums rows.
	scopeFolderPhotoUID = "ps6sg6be2lvl0yh0"                         // "Photo03", public, path 1990/04
	scopeFolderFileHash = "pcad9168fa6acc5c5c2965adf6ec465ca42fd818" // primary file of "Photo03"

	// scopeRegularPhotoUID is a non-private member of the regular album shared by scopeRegularShareToken;
	// it is resolved by the personal-scope predicate without the smart-album fallback.
	scopeRegularPhotoUID = "ps6sg6be2lvl0y21" // photos_albums member of "christmas-2030"

	// Share-link tokens resolve to shared albums; a visitor session derives its shares from them.
	//nolint:gosec // G101: deterministic fixture share-link tokens for tests only.
	scopeFolderShareToken = "8jxf3jfn2k" // link to "april-1990" folder album (contains 1990/04)
	//nolint:gosec // G101: deterministic fixture share-link tokens for tests only.
	scopeAlbumShareToken = "1jxf3jfn2k" // link to the manual album as6sg6bxpogaaba8
	//nolint:gosec // G101: deterministic fixture share-link tokens for tests only.
	scopeStateShareToken = "9jxf3jfn2k" // link to "california-usa" state album (excludes 1990/04)
	//nolint:gosec // G101: deterministic fixture share-link tokens for tests only.
	scopeRegularShareToken = "4jxf3jfn2k" // link to "christmas-2030" regular album (no filter)
)

// scopeSession builds an in-memory session for the named user fixture.
func scopeSession(name string) *entity.Session {
	s := &entity.Session{}
	s.SetUser(entity.UserFixtures.Pointer(name))
	return s
}

// scopeVisitorWithShares builds an unregistered visitor session that has redeemed the given share
// link tokens, so its SharedUIDs resolve from the matching links exactly as in production.
func scopeVisitorWithShares(tokens ...string) *entity.Session {
	s := &entity.Session{}
	s.SetData(&entity.SessionData{Tokens: tokens})
	return s
}

func TestPhotoSessionSeesEverything(t *testing.T) {
	t.Run("NilSession", func(t *testing.T) {
		assert.True(t, PhotoSessionSeesEverything(nil))
	})
	t.Run("Admin", func(t *testing.T) {
		assert.True(t, PhotoSessionSeesEverything(scopeSession("alice")))
	})
	t.Run("Guest", func(t *testing.T) {
		assert.False(t, PhotoSessionSeesEverything(scopeSession("guest")))
	})
}

func TestScopePhotosForSession(t *testing.T) {
	t.Run("NilUnchanged", func(t *testing.T) {
		base := UnscopedDb().Table("photos")
		assert.Same(t, base, ScopePhotosForSession(base, nil))
	})
	t.Run("AdminUnchanged", func(t *testing.T) {
		base := UnscopedDb().Table("photos")
		assert.Same(t, base, ScopePhotosForSession(base, scopeSession("alice")))
	})
	t.Run("GuestScoped", func(t *testing.T) {
		base := UnscopedDb().Table("photos")
		scoped := ScopePhotosForSession(base, scopeSession("guest"))
		assert.NotSame(t, base, scoped)
		var count int64
		assert.NoError(t, scoped.Count(&count).Error)
	})
}

func TestScopeVisiblePhotos(t *testing.T) {
	t.Run("AdminSeesPrivate", func(t *testing.T) {
		var count int64
		err := ScopeVisiblePhotos(UnscopedDb().Table("photos").Where("photos.photo_uid = ?", scopePrivatePhotoUID), scopeSession("alice")).Count(&count).Error
		assert.NoError(t, err)
		assert.EqualValues(t, 1, count)
	})
	t.Run("GuestDeniedPrivate", func(t *testing.T) {
		var count int64
		err := ScopeVisiblePhotos(UnscopedDb().Table("photos").Where("photos.photo_uid = ?", scopePrivatePhotoUID), scopeSession("guest")).Count(&count).Error
		assert.NoError(t, err)
		assert.EqualValues(t, 0, count)
	})
}

func TestPhotoVisibleToSession(t *testing.T) {
	t.Run("EmptyUID", func(t *testing.T) {
		ok, err := PhotoVisibleToSession("", scopeSession("guest"))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("NilSession", func(t *testing.T) {
		ok, err := PhotoVisibleToSession(scopePrivatePhotoUID, nil)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("AdminPrivate", func(t *testing.T) {
		ok, err := PhotoVisibleToSession(scopePrivatePhotoUID, scopeSession("alice"))
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("GuestDeniedPrivate", func(t *testing.T) {
		ok, err := PhotoVisibleToSession(scopePrivatePhotoUID, scopeSession("guest"))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("GuestDeniedUnshared", func(t *testing.T) {
		ok, err := PhotoVisibleToSession(scopeNormalPhotoUID, scopeSession("guest"))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("VisitorSharedFolderAlbum", func(t *testing.T) {
		// A picture shared only through a folder (smart) album has no photos_albums row, so it is
		// visible only via the shared-album fallback.
		ok, err := PhotoVisibleToSession(scopeFolderPhotoUID, scopeVisitorWithShares(scopeFolderShareToken))
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("VisitorWrongSmartAlbum", func(t *testing.T) {
		// Sharing a different smart album must not expose the folder picture.
		ok, err := PhotoVisibleToSession(scopeFolderPhotoUID, scopeVisitorWithShares(scopeStateShareToken))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("VisitorNoShares", func(t *testing.T) {
		ok, err := PhotoVisibleToSession(scopeFolderPhotoUID, scopeVisitorWithShares())
		assert.NoError(t, err)
		assert.False(t, ok)
	})
}

// A non-empty Scope skips the personal ScopePhotosForSession filter, so it must be authorized by
// the album ownership/share gate in searchPhotos: a restricted session may scope only to an album
// it owns or has shared, never to an arbitrary album.
func TestUserPhotos_ScopeAuthorization(t *testing.T) {
	const album = "as6sg6bxpogaaba8" // manual album owned by admin, not shared with guests

	t.Run("GuestNonSharedScopeForbidden", func(t *testing.T) {
		_, _, err := UserPhotos(form.SearchPhotos{Scope: album}, scopeSession("guest"))
		assert.Equal(t, ErrForbidden, err)
	})
	t.Run("GuestNonSharedScopeNoMatchForbidden", func(t *testing.T) {
		// A value that can match nothing does not skip the check.
		for _, f := range []form.SearchPhotos{{Scope: album, Query: "\xff "}, {Scope: album, Path: "\xff*"}, {Scope: album, Query: "before:\xff"}} {
			_, _, err := UserPhotos(f, scopeSession("guest"))
			assert.Equal(t, ErrForbidden, err, "%+v", f)
		}

		_, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: album, Query: "\xff "}, scopeSession("guest"))
		assert.Equal(t, ErrForbidden, err)
	})
	t.Run("VisitorSharedScopeNoMatch", func(t *testing.T) {
		visitor := scopeVisitorWithShares(scopeAlbumShareToken)
		require.True(t, visitor.HasShare(album))
		photos, _, err := UserPhotos(form.SearchPhotos{Scope: album, Query: "\xff "}, visitor)
		assert.NoError(t, err)
		assert.NotNil(t, photos)
		assert.Empty(t, photos)
	})
	t.Run("VisitorSharedScopeAllowed", func(t *testing.T) {
		// Unregistered visitor whose session carries a share for the scoped album.
		visitor := scopeVisitorWithShares(scopeAlbumShareToken)
		require.True(t, visitor.HasShare(album))
		_, _, err := UserPhotos(form.SearchPhotos{Scope: album}, visitor)
		assert.NoError(t, err)
	})
	t.Run("AdminScopeAllowed", func(t *testing.T) {
		_, _, err := UserPhotos(form.SearchPhotos{Scope: album}, scopeSession("alice"))
		assert.NoError(t, err)
	})
}

func TestFileVisibleToSession(t *testing.T) {
	t.Run("EmptyHash", func(t *testing.T) {
		ok, err := FileVisibleToSession("", scopeSession("guest"))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("NilSession", func(t *testing.T) {
		ok, err := FileVisibleToSession(scopeNormalFileHash, nil)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("AdminPrivateFile", func(t *testing.T) {
		ok, err := FileVisibleToSession(scopePrivateFileHash, scopeSession("alice"))
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("GuestDeniedPrivateFile", func(t *testing.T) {
		ok, err := FileVisibleToSession(scopePrivateFileHash, scopeSession("guest"))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("VisitorSharedFolderAlbumFile", func(t *testing.T) {
		// The file hash resolves to a picture shared only through a folder (smart) album.
		ok, err := FileVisibleToSession(scopeFolderFileHash, scopeVisitorWithShares(scopeFolderShareToken))
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("VisitorWrongSmartAlbumFile", func(t *testing.T) {
		ok, err := FileVisibleToSession(scopeFolderFileHash, scopeVisitorWithShares(scopeStateShareToken))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
}

func TestScopePhotosForSessionAllowUIDs(t *testing.T) {
	t.Run("VisitorFolderPhotoDroppedWithoutAllow", func(t *testing.T) {
		// Without the allow-list a folder (smart) album picture has no photos_albums row, so the
		// shared-scope predicate drops it even though the folder link is shared.
		base := UnscopedDb().Table("photos").Where("photos.photo_uid = ?", scopeFolderPhotoUID)
		var count int64
		assert.NoError(t, scopePhotosForSession(base, scopeVisitorWithShares(scopeFolderShareToken), nil).Count(&count).Error)
		assert.EqualValues(t, 0, count)
	})
	t.Run("VisitorFolderPhotoAllowed", func(t *testing.T) {
		base := UnscopedDb().Table("photos").Where("photos.photo_uid = ?", scopeFolderPhotoUID)
		var count int64
		allow := []string{scopeFolderPhotoUID}
		assert.NoError(t, scopePhotosForSession(base, scopeVisitorWithShares(scopeFolderShareToken), allow).Count(&count).Error)
		assert.EqualValues(t, 1, count)
	})
	t.Run("AdminUnchanged", func(t *testing.T) {
		base := UnscopedDb().Table("photos")
		assert.Same(t, base, scopePhotosForSession(base, scopeSession("alice"), []string{scopeFolderPhotoUID}))
	})
}

func TestExcludeRestrictedPhotos(t *testing.T) {
	t.Run("AdminKeepsPrivate", func(t *testing.T) {
		var count int64
		err := excludeRestrictedPhotos(UnscopedDb().Table("photos").Where("photos.photo_uid = ?", scopePrivatePhotoUID), scopeSession("alice")).Count(&count).Error
		assert.NoError(t, err)
		assert.EqualValues(t, 1, count)
	})
	t.Run("GuestExcludesPrivate", func(t *testing.T) {
		var count int64
		err := excludeRestrictedPhotos(UnscopedDb().Table("photos").Where("photos.photo_uid = ?", scopePrivatePhotoUID), scopeSession("guest")).Count(&count).Error
		assert.NoError(t, err)
		assert.EqualValues(t, 0, count)
	})
}

func TestScopeVisibleSelection(t *testing.T) {
	folderFileStmt := func() *gorm.DB {
		return UnscopedDb().Table("files").
			Joins("JOIN photos ON photos.id = files.photo_id").
			Where("files.file_hash = ? AND files.deleted_at IS NULL", scopeFolderFileHash)
	}
	t.Run("AdminUnchanged", func(t *testing.T) {
		base := UnscopedDb().Table("photos")
		assert.Same(t, base, ScopeVisibleSelection(base, scopeSession("alice"), []string{scopeFolderPhotoUID}))
	})
	t.Run("VisitorFolderSelectionDownloadable", func(t *testing.T) {
		// A file whose picture is shared only through a folder (smart) album must be downloadable when
		// its UID is part of the selection, matching FileVisibleToSession.
		var count int64
		err := ScopeVisibleSelection(folderFileStmt(), scopeVisitorWithShares(scopeFolderShareToken), []string{scopeFolderPhotoUID}).Count(&count).Error
		assert.NoError(t, err)
		assert.GreaterOrEqual(t, count, int64(1))
	})
	t.Run("VisitorWrongSmartAlbumNotDownloadable", func(t *testing.T) {
		var count int64
		err := ScopeVisibleSelection(folderFileStmt(), scopeVisitorWithShares(scopeStateShareToken), []string{scopeFolderPhotoUID}).Count(&count).Error
		assert.NoError(t, err)
		assert.EqualValues(t, 0, count)
	})
	t.Run("VisitorNoSharesNotDownloadable", func(t *testing.T) {
		var count int64
		err := ScopeVisibleSelection(folderFileStmt(), scopeVisitorWithShares(), []string{scopeFolderPhotoUID}).Count(&count).Error
		assert.NoError(t, err)
		assert.EqualValues(t, 0, count)
	})
}

func TestSharedSmartAlbumPhotoUIDs(t *testing.T) {
	t.Run("EmptySelection", func(t *testing.T) {
		assert.Nil(t, sharedSmartAlbumPhotoUIDs(nil, scopeVisitorWithShares(scopeFolderShareToken)))
	})
	t.Run("NilSession", func(t *testing.T) {
		assert.Nil(t, sharedSmartAlbumPhotoUIDs([]string{scopeFolderPhotoUID}, nil))
	})
	t.Run("NoShares", func(t *testing.T) {
		assert.Empty(t, sharedSmartAlbumPhotoUIDs([]string{scopeFolderPhotoUID}, scopeVisitorWithShares()))
	})
	t.Run("FolderShareMatches", func(t *testing.T) {
		uids := sharedSmartAlbumPhotoUIDs([]string{scopeFolderPhotoUID}, scopeVisitorWithShares(scopeFolderShareToken))
		assert.Contains(t, uids, scopeFolderPhotoUID)
	})
	t.Run("WrongSmartAlbum", func(t *testing.T) {
		assert.Empty(t, sharedSmartAlbumPhotoUIDs([]string{scopeFolderPhotoUID}, scopeVisitorWithShares(scopeStateShareToken)))
	})
	t.Run("RegularAlbumSkipped", func(t *testing.T) {
		// A shared regular album (empty filter) is skipped because ScopePhotosForSession already covers
		// its photos_albums membership.
		assert.Empty(t, sharedSmartAlbumPhotoUIDs([]string{scopeFolderPhotoUID}, scopeVisitorWithShares(scopeRegularShareToken)))
	})
	t.Run("FiltersUnselectedUIDs", func(t *testing.T) {
		// Only the selected UID that belongs to the shared folder is returned; a non-member UID is not.
		uids := sharedSmartAlbumPhotoUIDs([]string{scopeFolderPhotoUID, scopeNormalPhotoUID}, scopeVisitorWithShares(scopeFolderShareToken))
		assert.Contains(t, uids, scopeFolderPhotoUID)
		assert.NotContains(t, uids, scopeNormalPhotoUID)
	})
	t.Run("MultiFileMemberReturned", func(t *testing.T) {
		// Every selected member of the shared folder must be returned, including scopeFolderPhotoUID
		// ("Photo03"), which has several files (JPEG + extra image + video). The membership search must
		// count one row per photo, not per file, so a multi-file picture cannot crowd others out.
		member17 := entity.PhotoFixtures.Pointer("Photo17").PhotoUID
		member20 := entity.PhotoFixtures.Pointer("Photo20").PhotoUID
		selection := []string{scopeFolderPhotoUID, member17, member20}
		uids := sharedSmartAlbumPhotoUIDs(selection, scopeVisitorWithShares(scopeFolderShareToken))
		assert.Contains(t, uids, scopeFolderPhotoUID)
		assert.Contains(t, uids, member17)
		assert.Contains(t, uids, member20)
		assert.Len(t, uids, len(selection))
	})
	t.Run("PrimaryYieldsOneRowPerMultiFilePhoto", func(t *testing.T) {
		// Locks the reason sharedSmartAlbumPhotoUIDs sets Primary: the album-scoped membership search
		// returns one row per file, so scopeFolderPhotoUID ("Photo03", which has three files) yields
		// several rows. A Count sized to the number of selected photos would then let one multi-file
		// picture consume the limit and drop the others; Primary collapses each photo to a single row so
		// Count bounds photos rather than files.
		sess := scopeVisitorWithShares(scopeFolderShareToken)
		const folderAlbumUID = "as6sg6bipogaaba1" // "april-1990" folder album shared by scopeFolderShareToken
		perFile, _, err := UserPhotos(form.SearchPhotos{Scope: folderAlbumUID, UID: scopeFolderPhotoUID, Count: 100}, sess)
		assert.NoError(t, err)
		perPhoto, _, err := UserPhotos(form.SearchPhotos{Scope: folderAlbumUID, UID: scopeFolderPhotoUID, Count: 100, Primary: true}, sess)
		assert.NoError(t, err)
		assert.Greater(t, len(perFile), 1) // several files → several rows without Primary
		assert.Len(t, perPhoto, 1)         // exactly one row per photo with Primary
	})
}

func TestSharedSmartAlbumContains(t *testing.T) {
	t.Run("EmptyID", func(t *testing.T) {
		ok, err := sharedSmartAlbumContains("", scopeVisitorWithShares(scopeFolderShareToken))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("NilSession", func(t *testing.T) {
		ok, err := sharedSmartAlbumContains(scopeFolderPhotoUID, nil)
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("NoShares", func(t *testing.T) {
		ok, err := sharedSmartAlbumContains(scopeFolderPhotoUID, scopeVisitorWithShares())
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("PhotoUIDInSharedFolder", func(t *testing.T) {
		ok, err := sharedSmartAlbumContains(scopeFolderPhotoUID, scopeVisitorWithShares(scopeFolderShareToken))
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("StoredUidFilter", func(t *testing.T) {
		// A uid key in the stored filter of a shared album does not change which pictures are checked.
		const albumUID = "as6sg6bipogaaba1"
		var album entity.Album
		require.NoError(t, entity.UnscopedDb().Where("album_uid = ?", albumUID).First(&album).Error)
		t.Cleanup(func() {
			_ = entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", albumUID).UpdateColumn("album_filter", album.AlbumFilter).Error
			entity.FlushAlbumCache()
		})

		for _, uid := range []string{scopeFolderPhotoUID, "0"} {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", albumUID).UpdateColumn("album_filter", album.AlbumFilter+" uid:"+uid).Error)
			entity.FlushAlbumCache()

			ok, err := sharedSmartAlbumContains(scopeNormalPhotoUID, scopeVisitorWithShares(scopeFolderShareToken))
			assert.NoError(t, err, uid)
			assert.False(t, ok, uid)
			ok, err = sharedSmartAlbumContains(scopeFolderPhotoUID, scopeVisitorWithShares(scopeFolderShareToken))
			assert.NoError(t, err, uid)
			assert.True(t, ok, uid)
		}

		// The album view applies the stored uid key together with the caller's.
		require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", albumUID).UpdateColumn("album_filter", album.AlbumFilter+" uid:"+scopeFolderPhotoUID).Error)
		entity.FlushAlbumCache()
		visitor := scopeVisitorWithShares(scopeFolderShareToken)

		for uid, expected := range map[string]int{"": 1, scopeFolderPhotoUID: 1, scopeNormalPhotoUID: 0, "|": 0, scopeFolderPhotoUID + "|2cad9168fa6acc5c5c2965ddf6ec465ca42fd818": 0} {
			results, _, err := UserPhotos(form.SearchPhotos{Scope: albumUID, UID: uid, Primary: true, Count: 10}, visitor)
			require.NoError(t, err, uid)
			assert.Len(t, results, expected, uid)

			for _, r := range results {
				assert.Equal(t, scopeFolderPhotoUID, r.PhotoUID, uid)
			}

			geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: albumUID, UID: uid, Count: 10}, visitor)
			require.NoError(t, err, uid)
			assert.Len(t, geo, expected, uid)
		}

		// The caller's primary-file filter is kept, so each picture counts once.
		require.NoError(t, entity.UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", albumUID).UpdateColumn("album_filter", album.AlbumFilter+" primary:false").Error)
		entity.FlushAlbumCache()
		results, _, err := UserPhotos(form.SearchPhotos{Scope: albumUID, UID: scopeFolderPhotoUID, Primary: true, Count: 10}, visitor)
		require.NoError(t, err)
		assert.Len(t, results, 1)
		results, _, err = UserPhotos(form.SearchPhotos{Scope: albumUID, UID: scopeFolderPhotoUID, Count: 10}, visitor)
		require.NoError(t, err)
		assert.Greater(t, len(results), 1)
	})
	t.Run("NotPhotoUID", func(t *testing.T) {
		// Values that are not photo UIDs never match a member of a shared album.
		for _, uid := range []string{"0", "null", "*", "|", "550e8400-e29b-41d4-a716-446655440000", "fs6sg6bw45bnlqdw"} {
			ok, err := sharedSmartAlbumContains(uid, scopeVisitorWithShares(scopeFolderShareToken))
			assert.NoError(t, err, uid)
			assert.False(t, ok, uid)
		}

		// Photo UIDs among other values are still found.
		assert.Equal(t, []string{scopeFolderPhotoUID}, sharedSmartAlbumMembers([]string{"0", scopeFolderPhotoUID}, scopeVisitorWithShares(scopeFolderShareToken)))
	})
	t.Run("WrongSmartAlbum", func(t *testing.T) {
		ok, err := sharedSmartAlbumContains(scopeFolderPhotoUID, scopeVisitorWithShares(scopeStateShareToken))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("RegularAlbumSkipped", func(t *testing.T) {
		// A shared regular album (empty filter) is skipped here because ScopePhotosForSession already
		// covers its photos_albums membership, so the fallback reports no match.
		ok, err := sharedSmartAlbumContains(scopeFolderPhotoUID, scopeVisitorWithShares(scopeRegularShareToken))
		assert.NoError(t, err)
		assert.False(t, ok)
	})
}

// BenchmarkPhotoVisibleToSession measures the per-call cost of the single-item visibility check on
// the paths a restricted session hits when the lightbox prefetches photo metadata: the privileged
// short-circuit, the personal-scope hit (regular share), and the smart-album fallback (folder share)
// including the worst case where the fallback searches a shared album and finds no match.
func BenchmarkPhotoVisibleToSession(b *testing.B) {
	admin := scopeSession("alice")
	folderVisitor := scopeVisitorWithShares(scopeFolderShareToken)
	regularVisitor := scopeVisitorWithShares(scopeRegularShareToken)
	stateVisitor := scopeVisitorWithShares(scopeStateShareToken)

	b.Run("AdminShortCircuit", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _ = PhotoVisibleToSession(scopeFolderPhotoUID, admin)
		}
	})
	b.Run("RegularSharePersonalScopeHit", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _ = PhotoVisibleToSession(scopeRegularPhotoUID, regularVisitor)
		}
	})
	b.Run("FolderShareSmartAlbumFallback", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _ = PhotoVisibleToSession(scopeFolderPhotoUID, folderVisitor)
		}
	})
	b.Run("OutOfScopeFallbackMiss", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _ = PhotoVisibleToSession(scopeFolderPhotoUID, stateVisitor)
		}
	})
}

func TestFileVisibleToPublic(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		v, err := FileVisibleToPublic("")
		assert.NoError(t, err)
		assert.False(t, v)
	})
}

func TestPhotoVisibleToPublic(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		v, err := PhotoVisibleToPublic("")
		assert.NoError(t, err)
		assert.False(t, v)
	})
}

func TestFileDownloadable(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		v, err := FileDownloadable("", nil)
		assert.NoError(t, err)
		assert.False(t, v)
	})
	t.Run("CoarseTokenSeesPublic", func(t *testing.T) {
		v, err := FileDownloadable(scopeNormalFileHash, nil)
		assert.NoError(t, err)
		assert.True(t, v)
	})
	t.Run("CoarseDeniesPrivateSessionAllows", func(t *testing.T) {
		// Same private hash: a coarse (nil) token takes the public path and is denied, while an admin
		// session takes the session path and is allowed — proving the branch follows the session.
		v, err := FileDownloadable(scopePrivateFileHash, nil)
		assert.NoError(t, err)
		assert.False(t, v)
		v, err = FileDownloadable(scopePrivateFileHash, scopeSession("alice"))
		assert.NoError(t, err)
		assert.True(t, v)
	})
}

func TestPhotoDownloadable(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		v, err := PhotoDownloadable("", nil)
		assert.NoError(t, err)
		assert.False(t, v)
	})
	t.Run("CoarseTokenSeesPublic", func(t *testing.T) {
		v, err := PhotoDownloadable(scopeNormalPhotoUID, nil)
		assert.NoError(t, err)
		assert.True(t, v)
	})
	t.Run("CoarseDeniesPrivateSessionAllows", func(t *testing.T) {
		v, err := PhotoDownloadable(scopePrivatePhotoUID, nil)
		assert.NoError(t, err)
		assert.False(t, v)
		v, err = PhotoDownloadable(scopePrivatePhotoUID, scopeSession("alice"))
		assert.NoError(t, err)
		assert.True(t, v)
	})
}

func TestPhotoSessionSeesPrivate(t *testing.T) {
	t.Run("NilDenied", func(t *testing.T) {
		assert.False(t, PhotoSessionSeesPrivate(nil))
	})
	t.Run("VisitorDenied", func(t *testing.T) {
		assert.False(t, PhotoSessionSeesPrivate(entity.SessionFixtures.Pointer("visitor")))
	})
	t.Run("AdminAllowed", func(t *testing.T) {
		assert.True(t, PhotoSessionSeesPrivate(entity.SessionFixtures.Pointer("alice")))
	})
}

// scopeBasePathPhoto creates a photo with a primary file and a location in dir, and removes it when
// the test ends.
func scopeBasePathPhoto(t *testing.T, dir, name string) *entity.Photo {
	t.Helper()

	photo := &entity.Photo{PhotoPath: dir, PhotoName: name, PhotoType: entity.MediaImage, PhotoQuality: 3, PhotoLat: 52.5, PhotoLng: 13.4}
	require.NoError(t, photo.Create())

	file := &entity.File{
		PhotoID:     photo.ID,
		PhotoUID:    photo.PhotoUID,
		FileName:    dir + "/" + name + ".jpg",
		FileRoot:    entity.RootOriginals,
		FileHash:    rnd.GenerateUID(entity.FileUID),
		FileType:    "jpg",
		FilePrimary: true,
	}
	require.NoError(t, file.Create())

	t.Cleanup(func() {
		_ = entity.UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.Details{}).Error
		_ = entity.UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.File{}).Error
		_ = entity.UnscopedDb().Where("id = ?", photo.ID).Delete(&entity.Photo{}).Error
	})

	return photo
}

// scopeBasePathSession returns a session for a copy of the guest fixture with the given base path.
func scopeBasePathSession(basePath string) *entity.Session {
	user := entity.UserFixtures.Get("guest")
	user.BasePath = basePath
	s := &entity.Session{}
	s.SetUser(&user)
	return s
}

func TestScopePhotosForSession_BasePath(t *testing.T) {
	base := "zz-scope-" + rnd.Base36(6)
	inPath := scopeBasePathPhoto(t, base+"_a!%", "in-path")
	inSubfolder := scopeBasePathPhoto(t, base+"_a!%/sub", "in-subfolder")
	sibling := scopeBasePathPhoto(t, base+"Xa!Y/sub", "sibling")
	siblingZ := scopeBasePathPhoto(t, base+"_a!Z/sub", "sibling-z")
	siblingCase := scopeBasePathPhoto(t, base+"_A!%/sub", "sibling-case")
	uids := []string{inPath.PhotoUID, inSubfolder.PhotoUID, sibling.PhotoUID, siblingZ.PhotoUID, siblingCase.PhotoUID}

	var visible []string

	stmt := ScopePhotosForSession(UnscopedDb().Table("photos").Where("photos.photo_uid IN (?)", uids), scopeBasePathSession(base+"_a!%"))
	require.NoError(t, stmt.Pluck("photos.photo_uid", &visible).Error)
	assert.ElementsMatch(t, []string{inPath.PhotoUID, inSubfolder.PhotoUID}, visible)
}

func TestUserPhotosGeo_BasePath(t *testing.T) {
	base := "zz-scope-" + rnd.Base36(6)
	inPath := scopeBasePathPhoto(t, base+"_a!%", "in-path")
	inSubfolder := scopeBasePathPhoto(t, base+"_a!%/sub", "in-subfolder")
	sibling := scopeBasePathPhoto(t, base+"Xa!Y/sub", "sibling")
	siblingZ := scopeBasePathPhoto(t, base+"_a!Z/sub", "sibling-z")
	siblingCase := scopeBasePathPhoto(t, base+"_A!%/sub", "sibling-case")
	created := map[string]bool{inPath.PhotoUID: true, inSubfolder.PhotoUID: true, sibling.PhotoUID: true, siblingZ.PhotoUID: true, siblingCase.PhotoUID: true}

	results, err := UserPhotosGeo(form.SearchPhotosGeo{Count: 1000}, scopeBasePathSession(base+"_a!%"))
	require.NoError(t, err)

	var visible []string

	for _, r := range results {
		if created[r.PhotoUID] {
			visible = append(visible, r.PhotoUID)
		}
	}

	assert.ElementsMatch(t, []string{inPath.PhotoUID, inSubfolder.PhotoUID}, visible)
}

// scopeShareLink creates a share link for the album, removes it when the test ends, and returns its token.
func scopeShareLink(t *testing.T, albumUid string) string {
	t.Helper()

	link := entity.NewLink(albumUid, false, false)
	require.NoError(t, link.Save())
	t.Cleanup(func() { _ = link.Delete() })

	return link.LinkToken
}

// TestFilterAlbumNeedsScope checks which album searches keep the session's own scope.
func TestFilterAlbumNeedsScope(t *testing.T) {
	filter := allowedFilterAlbum(t, "Needs Scope "+rnd.Base36(6), entity.AlbumMoment, "path:2019 public:true")
	manual := entity.Album{AlbumUID: rnd.GenerateUID(entity.AlbumUID)}
	shared := scopeVisitorWithShares(scopeShareLink(t, filter.AlbumUID))

	assert.True(t, filterAlbumNeedsScope(*filter, scopeSession("guest")))
	assert.True(t, filterAlbumNeedsScope(*filter, scopeSession("alice")))
	assert.False(t, filterAlbumNeedsScope(manual, scopeSession("guest")))
	assert.False(t, filterAlbumNeedsScope(*filter, shared))
	assert.False(t, filterAlbumNeedsScope(*filter, nil))
}

// TestUserPhotos_FilterAlbumOwner checks that an owner without library-wide access searches its album with a
// stored filter within its own and shared pictures, and that other album searches return every match.
func TestUserPhotos_FilterAlbumOwner(t *testing.T) {
	dir := "zz-owner-" + rnd.Base36(6)
	guest := entity.UserFixtures.Pointer("guest")
	own := allowedFilterPhoto(t, dir, "own", "Own", time.Date(2019, 7, 1, 12, 0, 0, 0, time.UTC))
	other := allowedFilterPhoto(t, dir, "other", "Other", time.Date(2019, 7, 2, 12, 0, 0, 0, time.UTC))
	require.NoError(t, entity.Db().Model(own).UpdateColumn("created_by", guest.UserUID).Error)

	filter := allowedFilterAlbum(t, "Owner Filter "+rnd.Base36(6), entity.AlbumMoment, "path:"+dir+" public:true")
	manual := allowedFilterAlbum(t, "Owner Manual "+rnd.Base36(6), entity.AlbumManual, "", own, other)
	require.NoError(t, entity.Db().Model(&entity.Album{}).Where("album_uid IN (?)", []string{filter.AlbumUID, manual.AlbumUID}).
		UpdateColumn("created_by", guest.UserUID).Error)
	entity.FlushAlbumCache()

	visitor := scopeVisitorWithShares(scopeShareLink(t, filter.AlbumUID))
	both := []string{own.PhotoUID, other.PhotoUID}

	for _, c := range []struct {
		name  string
		sess  *entity.Session
		scope string
		want  []string
	}{
		{"OwnerFilterAlbum", scopeSession("guest"), filter.AlbumUID, []string{own.PhotoUID}},
		{"OwnerManualAlbum", scopeSession("guest"), manual.AlbumUID, both},
		{"OwnerUnscoped", scopeSession("guest"), "", []string{own.PhotoUID}},
		{"AdminFilterAlbum", scopeSession("alice"), filter.AlbumUID, both},
		{"VisitorSharedFilterAlbum", visitor, filter.AlbumUID, both},
	} {
		t.Run(c.name, func(t *testing.T) {
			photos, _, err := UserPhotos(form.SearchPhotos{Scope: c.scope, Path: dir, Count: 10}, c.sess)
			require.NoError(t, err)
			assert.ElementsMatch(t, c.want, allowedFilterUIDs(photos))
			geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: c.scope, Path: dir, Count: 10}, c.sess)
			require.NoError(t, err)
			assert.ElementsMatch(t, c.want, geoUIDs(geo))
		})
	}
}

// TestFilterAlbumShare checks that a shared album with a stored filter admits the pictures its filter
// matches, while a shared album without one admits its visible photos_albums entries.
func TestFilterAlbumShare(t *testing.T) {
	const folderAlbumUID = "as6sg6bipogaaba1" // "april-1990" folder album shared by scopeFolderShareToken

	// A non-private picture outside the album's folder, with a visible entry added to the album.
	addedPhotoUID := entity.PhotoFixtures.Pointer("19800101_000002_D640C559").PhotoUID
	addedFileHash := scopeNormalFileHash

	// addEntry creates an entry of photoUID in the folder album and removes it when the test ends.
	addEntry := func(t *testing.T, photoUID string, hidden bool) *entity.PhotoAlbum {
		t.Helper()
		entry := entity.NewPhotoAlbum(photoUID, folderAlbumUID)
		entry.Hidden = hidden
		require.NoError(t, entry.Create())
		t.Cleanup(func() {
			assert.NoError(t, UnscopedDb().Where("photo_uid = ? AND album_uid = ?", photoUID, folderAlbumUID).Delete(&entity.PhotoAlbum{}).Error)
		})
		return entry
	}

	folder := scopeVisitorWithShares(scopeFolderShareToken)

	t.Run("AddedEntryOutsideFilter", func(t *testing.T) {
		addEntry(t, addedPhotoUID, false)
		ok, err := PhotoVisibleToSession(addedPhotoUID, folder)
		assert.NoError(t, err)
		assert.False(t, ok)
		ok, err = FileVisibleToSession(addedFileHash, folder)
		assert.NoError(t, err)
		assert.False(t, ok)
		var count int64
		stmt := UnscopedDb().Table("files").Joins("JOIN photos ON photos.id = files.photo_id").Where("files.file_hash = ?", addedFileHash)
		assert.NoError(t, ScopeVisibleSelection(stmt, folder, []string{addedPhotoUID}).Count(&count).Error)
		assert.EqualValues(t, 0, count)
		results, _, err := UserPhotos(form.SearchPhotos{Scope: folderAlbumUID, UID: addedPhotoUID, Count: 10}, folder)
		assert.NoError(t, err)
		assert.Empty(t, results)
	})
	t.Run("AddedEntryMatchingFilter", func(t *testing.T) {
		addEntry(t, scopeFolderPhotoUID, false)
		ok, err := PhotoVisibleToSession(scopeFolderPhotoUID, folder)
		assert.NoError(t, err)
		assert.True(t, ok)
		ok, err = FileVisibleToSession(scopeFolderFileHash, folder)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("HideAndRestore", func(t *testing.T) {
		entry := addEntry(t, scopeFolderPhotoUID, true)
		ok, err := PhotoVisibleToSession(scopeFolderPhotoUID, folder)
		assert.NoError(t, err)
		assert.False(t, ok)
		require.NoError(t, UnscopedDb().Model(entry).Where("photo_uid = ? AND album_uid = ?", scopeFolderPhotoUID, folderAlbumUID).UpdateColumn("hidden", false).Error)
		ok, err = PhotoVisibleToSession(scopeFolderPhotoUID, folder)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("GuestSearch", func(t *testing.T) {
		// Photo08 has coordinates and lies outside the album's folder; Photo14 is in a shared regular album.
		geoAddedUID := entity.PhotoFixtures.Pointer("Photo08").PhotoUID
		addEntry(t, geoAddedUID, false)
		user := entity.UserFixtures.Get("guest")
		for _, albumUID := range []string{folderAlbumUID, "as6sg6bxpogaaba7"} {
			link := entity.NewUserLink(albumUID, entity.UserFixtures.Pointer("alice").UserUID)
			require.NoError(t, link.Save())
			t.Cleanup(func() { assert.NoError(t, UnscopedDb().Delete(&link).Error) })
			require.Positive(t, user.RedeemToken(link.LinkToken))
		}
		t.Cleanup(func() {
			assert.NoError(t, UnscopedDb().Where("share_uid IN (?) AND user_uid = ?", []string{folderAlbumUID, "as6sg6bxpogaaba7"}, user.UserUID).Delete(&entity.UserShare{}).Error)
		})
		guest := &entity.Session{}
		guest.SetUser(&user)
		geo, err := UserPhotosGeo(form.SearchPhotosGeo{UID: geoAddedUID + "|" + scopeRegularPhotoUID}, guest)
		require.NoError(t, err)
		var geoUIDs []string
		for _, r := range geo {
			geoUIDs = append(geoUIDs, r.PhotoUID)
		}
		assert.Contains(t, geoUIDs, scopeRegularPhotoUID)
		assert.NotContains(t, geoUIDs, geoAddedUID)
		photos, _, err := UserPhotos(form.SearchPhotos{UID: geoAddedUID + "|" + scopeRegularPhotoUID, Count: 10}, guest)
		require.NoError(t, err)
		var photoUIDs []string
		for _, r := range photos {
			photoUIDs = append(photoUIDs, r.PhotoUID)
		}
		assert.Contains(t, photoUIDs, scopeRegularPhotoUID)
		assert.NotContains(t, photoUIDs, geoAddedUID)
	})
	t.Run("RegularAlbumEntry", func(t *testing.T) {
		ok, err := PhotoVisibleToSession(scopeRegularPhotoUID, scopeVisitorWithShares(scopeRegularShareToken))
		assert.NoError(t, err)
		assert.True(t, ok)
		var count int64
		base := UnscopedDb().Table("photos").Where("photos.photo_uid = ?", scopeRegularPhotoUID)
		assert.NoError(t, ScopePhotosForSession(base, scopeVisitorWithShares(scopeRegularShareToken)).Count(&count).Error)
		assert.EqualValues(t, 1, count)
	})
}

func TestRegularAlbumUIDs(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Nil(t, regularAlbumUIDs(nil))
	})
	t.Run("KeepsAlbumsWithoutFilter", func(t *testing.T) {
		// "christmas-2030" has no filter; "april-1990" (folder) and "california-usa" (state) have one.
		uids := regularAlbumUIDs([]string{"as6sg6bxpogaaba7", "as6sg6bipogaaba1", "as6sg6bipogaab11", "as6sg6bxpogaaba8"})
		assert.ElementsMatch(t, []string{"as6sg6bxpogaaba7", "as6sg6bxpogaaba8"}, uids)
	})
	t.Run("UnknownAlbum", func(t *testing.T) {
		assert.Empty(t, regularAlbumUIDs([]string{"as6sg6bxpogzzzzz"}))
	})
	t.Run("NullFilter", func(t *testing.T) {
		album := entity.NewAlbum("Null Filter "+rnd.Base36(6), entity.AlbumManual)
		require.NoError(t, album.Create())
		t.Cleanup(func() { assert.NoError(t, UnscopedDb().Delete(album).Error) })
		require.NoError(t, UnscopedDb().Exec("UPDATE albums SET album_filter = NULL WHERE album_uid = ?", album.AlbumUID).Error)
		assert.Equal(t, []string{album.AlbumUID}, regularAlbumUIDs([]string{album.AlbumUID}))
	})
}
