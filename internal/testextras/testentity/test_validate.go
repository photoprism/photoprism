package testentity

// This file is a clone of the equivalent file in internal/entity.
// With the exception that all the functions are Public,
// and that it includes an import of internal/entity
//
// The following case sensitive search and replaces were used to fix the code after copy:
//  UnscopedDb						 entity.UnscopedDb
// This search was used, but not with global replace, as it finds some items that should not be changed.  Use with care!
// ([ \[\],\(&])(Subject|Service|Marker|Link|Folder|Place|Photo|Admin|FindUser|Lens|Keyword|Label|UnknownPlace|UnknownID|MakeNone|ModelUnknown|Face|Password|Passcode|Country|File|FileShare|FileSync|Details|Duplicate|Reaction|Camera|Cell|Album|Client|User|PhotoLabel|Category|Session)		$1entity.$2

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	gcmp "github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	pmaps "github.com/photoprism/photoprism/internal/service/maps"
)

// ToDo: Move this into another Branch for a separate PR!

// TestValidateFixtures checks that all the fixture records are in the database and correct.
// It will fail the test if differences (additions or subtractions) are detected AND PHOTOPRISM_TEST_CLEANUP = fail (case insensitive).
// Please note that not having fail enabled will result in cummulative fixture differences if running for multiple tests.
// This is intended to be a development helper function to allow detection of changes within new tests as they are developed,
// making it easier to create the required t.Cleanup's in your tests.  Add a call to it at the start of your test function
// and run the test with PHOTOPRISM_TEST_CLEANUP set to a value (eg. TRUE) in the environment for this function to be active.
// Please remove the call to this function before checking your code in.
func TestValidateFixtures(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		validateMode := os.Getenv("PHOTOPRISM_TEST_CLEANUP")
		// Setup storage of "fixtures" that are dynamically created
		var photoLabelFixtures []entity.PhotoLabel
		require.NoError(t, entity.UnscopedDb().Find(&photoLabelFixtures).Error)
		var categoryFixtures []entity.Category
		require.NoError(t, entity.UnscopedDb().Find(&categoryFixtures).Error)
		var preUserFixtures []entity.User
		require.NoError(t, entity.UnscopedDb().Where("id in (-2,-1,1)").Find(&preUserFixtures).Error)

		t.Cleanup(func() {
			t.Helper()

			failed := false

			// Validate the fixtures in the database
			var optSS gcmp.Option
			var optIU gcmp.Option
			var optIF gcmp.Option
			var r DiffReporter
			optRep := gcmp.Reporter(&r)

			r.root = false
			var albumDBFixtures []entity.Album
			albumFixtures := slices.Collect(maps.Values(entity.AlbumFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&albumDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Album) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Album{})
			optIF = cmpopts.IgnoreFields(entity.Album{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(albumFixtures, albumDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Album: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var clientDBFixtures []entity.Client
			clientFixtures := slices.Collect(maps.Values(entity.ClientFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&clientDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Client) int { return cmp.Compare(a.ClientUID, b.ClientUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Client{})
			optIF = cmpopts.IgnoreFields(entity.Client{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(clientFixtures, clientDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Client: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var sessionDBFixtures []entity.Session
			sessionFixtures := slices.Collect(maps.Values(entity.SessionFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&sessionDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Session) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Session{})
			optIF = cmpopts.IgnoreFields(entity.Session{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(sessionFixtures, sessionDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Session: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var userDBFixtures []entity.User
			userFixtures := slices.Collect(maps.Values(entity.UserFixtures))
			// Add the 3 default users
			userFixtures = append(userFixtures, preUserFixtures...)
			require.NoError(t, entity.UnscopedDb().Find(&userDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.User) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.User{})
			optIF = cmpopts.IgnoreFields(entity.User{}, "UpdatedAt", "CreatedAt", "UserDetails", "UserSettings", "PreviewToken", "RefID")
			if diff := gcmp.Diff(userFixtures, userDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("User: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var userShareDBFixtures []entity.UserShare
			userShareFixtures := slices.Collect(maps.Values(entity.UserShareFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&userShareDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.UserShare) int {
				return cmp.Or(cmp.Compare(a.UserUID, b.UserUID), cmp.Compare(a.ShareUID, b.ShareUID))
			})
			optIU = cmpopts.IgnoreUnexported(entity.UserShare{})
			optIF = cmpopts.IgnoreFields(entity.UserShare{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(userShareFixtures, userShareDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("UserShare: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var cameraDBFixtures []entity.Camera
			cameraFixtures := slices.Collect(maps.Values(entity.CameraFixtures))
			cameraFixtures = append(cameraFixtures, entity.Camera{ID: 1, CameraSlug: entity.UnknownID, CameraName: "Unknown", CameraMake: entity.MakeNone, CameraModel: entity.ModelUnknown})
			require.NoError(t, entity.UnscopedDb().Find(&cameraDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Camera) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Camera{})
			optIF = cmpopts.IgnoreFields(entity.Camera{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(cameraFixtures, cameraDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Camera: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var categoryDBFixtures []entity.Category
			categoryFixtures := slices.Collect(maps.Values(entity.CategoryFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&categoryDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Category) int {
				return cmp.Or(cmp.Compare(a.LabelID, b.LabelID), cmp.Compare(a.CategoryID, b.CategoryID))
			})
			optIU = cmpopts.IgnoreUnexported(entity.Category{})
			optIF = cmpopts.IgnoreFields(entity.Category{}, "Label", "Category")
			if diff := gcmp.Diff(categoryFixtures, categoryDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Category: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var cellDBFixtures []entity.Cell
			cellFixtures := slices.Collect(maps.Values(entity.CellFixtures))
			cellFixtures = append(cellFixtures, entity.Cell{ID: entity.UnknownID, Place: &entity.UnknownPlace, PlaceID: entity.UnknownID, CellName: "", CellStreet: "", CellPostcode: "", CellCategory: ""})
			require.NoError(t, entity.UnscopedDb().Find(&cellDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Cell) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Cell{})
			optIF = cmpopts.IgnoreFields(entity.Cell{}, "UpdatedAt", "CreatedAt", "Place")
			if diff := gcmp.Diff(cellFixtures, cellDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Cell: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var countryDBFixtures []entity.Country
			countryFixtures := slices.Collect(maps.Values(entity.CountryFixtures))
			countryFixtures = append(countryFixtures, entity.Country{ID: entity.UnknownID, CountryName: pmaps.CountryNames[entity.UnknownID], CountrySlug: entity.UnknownID})
			require.NoError(t, entity.UnscopedDb().Find(&countryDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Country) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Country{})
			if diff := gcmp.Diff(countryFixtures, countryDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Country: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var detailsDBFixtures []entity.Details
			detailsFixtures := slices.Collect(maps.Values(entity.DetailsFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&detailsDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Details) int { return cmp.Compare(a.PhotoID, b.PhotoID) })
			optIU = cmpopts.IgnoreUnexported(entity.Details{})
			optIF = cmpopts.IgnoreFields(entity.Details{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(detailsFixtures, detailsDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Details: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var duplicateDBFixtures []entity.Duplicate
			duplicateFixtures := []entity.Duplicate{} // slices.Collect(maps.Values(entity.DuplicateFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&duplicateDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Duplicate) int {
				return cmp.Or(cmp.Compare(a.FileName, b.FileName), cmp.Compare(a.FileRoot, b.FileRoot))
			})
			optIU = cmpopts.IgnoreUnexported(entity.Duplicate{})
			if diff := gcmp.Diff(duplicateFixtures, duplicateDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Duplicate: Fixture vs Database failed with %s", r.String())
			}

			var faceDBFixtures []entity.Face
			faceFixtures := slices.Collect(maps.Values(entity.FaceFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&faceDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Face) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Face{})
			optIF = cmpopts.IgnoreFields(entity.Face{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(faceFixtures, faceDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Face: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var fileDBFixtures []entity.File
			fileFixtures := slices.Collect(maps.Values(entity.FileFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&fileDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.File) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.File{})
			optIF = cmpopts.IgnoreFields(entity.File{}, "UpdatedAt", "CreatedAt", "PhotoTakenAt", "TimeIndex", "MediaID", "FileColors", "Photo", "Share", "Sync")
			if diff := gcmp.Diff(fileFixtures, fileDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("File: Fixture vs Database failed with %s", r.String())
			}
			r.root = false
			var filesNullMediaID []entity.File
			require.NoError(t, entity.UnscopedDb().Where("media_id is null").Find(&filesNullMediaID).Error)
			if !assert.Equal(t, 1, len(filesNullMediaID), "MediaID has been nulled on a record") {
				t.Logf("Missing MediaID discoveredin File, ignore ID:1000006: %+v", filesNullMediaID)
				failed = true
			}

			r.root = false
			var fileShareDBFixtures []entity.FileShare
			fileShareFixtures := slices.Collect(maps.Values(entity.FileShareFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&fileShareDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.FileShare) int {
				return cmp.Or(cmp.Compare(a.FileID, b.FileID), cmp.Compare(a.ServiceID, b.ServiceID), cmp.Compare(a.RemoteName, b.RemoteName))
			})
			optIU = cmpopts.IgnoreUnexported(entity.FileShare{})
			optIF = cmpopts.IgnoreFields(entity.FileShare{}, "UpdatedAt", "CreatedAt", "File", "Account")
			if diff := gcmp.Diff(fileShareFixtures, fileShareDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("FileShare: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var fileSyncDBFixtures []entity.FileSync
			fileSyncFixtures := slices.Collect(maps.Values(entity.FileSyncFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&fileSyncDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.FileSync) int {
				return cmp.Or(cmp.Compare(a.RemoteName, b.RemoteName), cmp.Compare(a.ServiceID, b.ServiceID))
			})
			optIU = cmpopts.IgnoreUnexported(entity.FileSync{})
			optIF = cmpopts.IgnoreFields(entity.FileSync{}, "UpdatedAt", "CreatedAt", "File", "Account")
			if diff := gcmp.Diff(fileSyncFixtures, fileSyncDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("FileSync: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var folderDBFixtures []entity.Folder
			folderFixtures := slices.Collect(maps.Values(entity.FolderFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&folderDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Folder) int { return cmp.Compare(a.FolderUID, b.FolderUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Folder{})
			optIF = cmpopts.IgnoreFields(entity.Folder{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(folderFixtures, folderDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Folder: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var keywordDBFixtures []entity.Keyword
			keywordFixtures := slices.Collect(maps.Values(entity.KeywordFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&keywordDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Keyword) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Keyword{})
			if diff := gcmp.Diff(keywordFixtures, keywordDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Keyword: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var labelDBFixtures []entity.Label
			labelFixtures := slices.Collect(maps.Values(entity.LabelFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&labelDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Label) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Label{})
			optIF = cmpopts.IgnoreFields(entity.Label{}, "UpdatedAt", "CreatedAt", "LabelCategories")
			if diff := gcmp.Diff(labelFixtures, labelDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Label: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var lensDBFixtures []entity.Lens
			lensFixtures := slices.Collect(maps.Values(entity.LensFixtures))
			lensFixtures = append(lensFixtures, entity.Lens{ID: 1, LensSlug: entity.UnknownID, LensName: "Unknown", LensMake: "", LensModel: "Unknown"})
			require.NoError(t, entity.UnscopedDb().Find(&lensDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Lens) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Lens{})
			optIF = cmpopts.IgnoreFields(entity.Lens{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(lensFixtures, lensDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Lens: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var linkDBFixtures []entity.Link
			linkFixtures := slices.Collect(maps.Values(entity.LinkFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&linkDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Link) int { return cmp.Compare(a.LinkUID, b.LinkUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Link{})
			optIF = cmpopts.IgnoreFields(entity.Link{}, "ModifiedAt", "RefID")
			if diff := gcmp.Diff(linkFixtures, linkDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Link: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var markerDBFixtures []entity.Marker
			markerFixtures := slices.Collect(maps.Values(entity.MarkerFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&markerDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Marker) int { return cmp.Compare(a.MarkerUID, b.MarkerUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Marker{})
			optIF = cmpopts.IgnoreFields(entity.Marker{}, "UpdatedAt", "CreatedAt")
			optJSON := gcmp.Comparer(func(x, y json.RawMessage) bool {
				xs := x.String()
				ys := x.String()
				return xs == ys
			})
			if diff := gcmp.Diff(markerFixtures, markerDBFixtures, optRep, optSS, optIU, optIF, optJSON); diff != "" {
				failed = true
				t.Logf("Marker: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var passcodeDBFixtures []entity.Passcode
			passcodeFixtures := slices.Collect(maps.Values(entity.PasscodeFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&passcodeDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Passcode) int {
				return cmp.Or(cmp.Compare(a.UID, b.UID), cmp.Compare(a.KeyType, b.KeyType))
			})
			optIU = cmpopts.IgnoreUnexported(entity.Passcode{})
			optIF = cmpopts.IgnoreFields(entity.Passcode{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(passcodeFixtures, passcodeDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Passcode: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var passwordDBFixtures []entity.Password
			passwordFixtures := slices.Collect(maps.Values(entity.PasswordFixtures))
			admin := entity.FindUser(entity.Admin)
			require.NotNil(t, admin)
			passwordFixtures = append(passwordFixtures, entity.PasswordFixture{UID: admin.UserUID, Password: "photoprism"})
			require.NoError(t, entity.UnscopedDb().Find(&passwordDBFixtures).Error)
			passwordDBMap := make(map[string]entity.Password)
			for _, p := range passwordDBFixtures {
				passwordDBMap[p.UID] = p
			}
			for _, p := range passwordFixtures {
				if m, ok := passwordDBMap[p.UID]; ok {
					if !m.Valid(p.Password) {
						failed = true
						t.Logf("Password: Fixture %s password not matched", p.UID)
					}
					delete(passwordDBMap, p.UID)
				} else {
					t.Logf("Password: Fixture %s not found", p.UID)
				}
			}
			if len(passwordDBMap) > 0 {
				t.Logf("Password: Extra Password records found %+v", passwordDBMap)
			}

			r.root = false
			var photoAlbumDBFixtures []entity.PhotoAlbum
			photoAlbumFixtures := slices.Collect(maps.Values(entity.PhotoAlbumFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&photoAlbumDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.PhotoAlbum) int {
				return cmp.Or(cmp.Compare(a.PhotoUID, b.PhotoUID), cmp.Compare(a.AlbumUID, b.AlbumUID))
			})
			optIU = cmpopts.IgnoreUnexported(entity.PhotoAlbum{})
			optIF = cmpopts.IgnoreFields(entity.PhotoAlbum{}, "UpdatedAt", "CreatedAt", "Photo", "Album")
			if diff := gcmp.Diff(photoAlbumFixtures, photoAlbumDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("PhotoAlbum: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var photoDBFixtures []entity.Photo
			photoFixtures := slices.Collect(maps.Values(entity.PhotoFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&photoDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Photo) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Photo{})
			optIF = cmpopts.IgnoreFields(entity.Photo{}, "UpdatedAt", "CreatedAt", "Details", "Camera", "Cell", "Lens", "Place", "Keywords", "Albums", "Files", "Labels", "PhotoDescription", "DescriptionSrc", "TakenAt", "TakenAtLocal")
			if diff := gcmp.Diff(photoFixtures, photoDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Photo: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var photoKeywordDBFixtures []entity.PhotoKeyword
			photoKeywordFixtures := slices.Collect(maps.Values(entity.PhotoKeywordFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&photoKeywordDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.PhotoKeyword) int {
				return cmp.Or(cmp.Compare(a.PhotoID, b.PhotoID), cmp.Compare(a.KeywordID, b.KeywordID))
			})
			optIU = cmpopts.IgnoreUnexported(entity.PhotoKeyword{})
			if diff := gcmp.Diff(photoKeywordFixtures, photoKeywordDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("PhotoKeyword: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var placeDBFixtures []entity.Place
			placeFixtures := slices.Collect(maps.Values(entity.PlaceFixtures))
			placeFixtures = append(placeFixtures, entity.Place{ID: entity.UnknownID, PlaceLabel: "Unknown", PlaceDistrict: "Unknown", PlaceCity: "Unknown", PlaceState: "Unknown", PlaceCountry: entity.UnknownID, PlaceKeywords: "", PlaceFavorite: false, PhotoCount: -1})
			require.NoError(t, entity.UnscopedDb().Find(&placeDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Place) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Place{})
			optIF = cmpopts.IgnoreFields(entity.Place{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(placeFixtures, placeDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Place: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var reactionDBFixtures []entity.Reaction
			reactionFixtures := slices.Collect(maps.Values(entity.ReactionFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&reactionDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Reaction) int {
				return cmp.Or(cmp.Compare(a.UID, b.UID), cmp.Compare(a.UserUID, b.UserUID), cmp.Compare(a.Reaction, b.Reaction))
			})
			optIU = cmpopts.IgnoreUnexported(entity.Reaction{})
			if diff := gcmp.Diff(reactionFixtures, reactionDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Reaction: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var serviceDBFixtures []entity.Service
			serviceFixtures := slices.Collect(maps.Values(entity.ServiceFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&serviceDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Service) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Service{})
			optIF = cmpopts.IgnoreFields(entity.Service{}, "UpdatedAt", "CreatedAt", "SyncDate")
			if diff := gcmp.Diff(serviceFixtures, serviceDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Service: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var subjectDBFixtures []entity.Subject
			subjectFixtures := slices.Collect(maps.Values(entity.SubjectFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&subjectDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b entity.Subject) int { return cmp.Compare(a.SubjUID, b.SubjUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Subject{})
			optIF = cmpopts.IgnoreFields(entity.Subject{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(subjectFixtures, subjectDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				diffs := r.String()
				if len(diffs) == 0 {
					t.Logf("Subject: Fixture vs Database failed with %s", diff)
				} else {
					t.Logf("Subject: Fixture vs Database failed with %s", diffs)
				}
			}

			if failed && strings.ToLower(validateMode) == "fail" {
				t.Fatal()
			}
		})
	}
}

type DiffReporter struct {
	path       gcmp.Path
	diffs      []string
	currs      gcmp.PathStep
	firstThree []string
	notEqual   []string
	root       bool
	baseLen    int
}

func (r *DiffReporter) PushStep(ps gcmp.PathStep) {
	r.path = append(r.path, ps)
	r.currs = ps
}

func safeFormat(v reflect.Value) string {
	if !v.IsValid() {
		return ""
	}
	switch v.Kind() {
	case reflect.Uint:
		return fmt.Sprint(v.Uint())
	default:
		return fmt.Sprintf("%+v", v)
	}
}

func (r *DiffReporter) Report(rs gcmp.Result) {
	if !r.root {
		r.root = true
		r.firstThree = nil
		r.notEqual = nil
		r.baseLen = len(r.path) - 1
	}
	switch len(r.path) - r.baseLen {
	case 0:
		// Append if there was a previous not matched record
		if len(r.notEqual) > 0 {
			r.diffs = append(r.diffs, r.firstThree...)
			r.diffs = append(r.diffs, r.notEqual...)
		}
		r.firstThree = nil
		r.notEqual = nil
		if !rs.Equal() {
			// We are on a record that doesn't exist on the other side, so append this record
			vx, vy := r.path.Last().Values()
			r.diffs = append(r.diffs, fmt.Sprintf("%#v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
		}
	case 1:
		if sf, ok := r.currs.(gcmp.StructField); ok {
			idx := sf.Index()
			vx, vy := r.path.Last().Values()
			switch idx {
			case 0:
				if len(r.notEqual) > 0 {
					r.diffs = append(r.diffs, r.firstThree...)
					r.diffs = append(r.diffs, r.notEqual...)
				}
				r.firstThree = nil
				r.notEqual = nil

				if rs.Equal() {
					r.firstThree = append(r.firstThree, fmt.Sprintf("%#v\t : %v", r.path, safeFormat(vx)))
				} else {
					r.notEqual = append(r.notEqual, fmt.Sprintf("%#v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
				}
			case 1:
				fallthrough
			case 2:
				if rs.Equal() {
					r.firstThree = append(r.firstThree, fmt.Sprintf("\t%+v\t : %v", r.path, safeFormat(vx)))
				} else {
					r.notEqual = append(r.notEqual, fmt.Sprintf("%+v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
				}
			default:
				if !rs.Equal() {
					r.notEqual = append(r.notEqual, fmt.Sprintf("%+v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
				}
			}
		}

	default:
		if !rs.Equal() {
			vx, vy := r.path.Last().Values()
			r.notEqual = append(r.notEqual, fmt.Sprintf("%#v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
		}
	}
}

func (r *DiffReporter) PopStep() {
	r.path = r.path[:len(r.path)-1]
}

func (r *DiffReporter) String() string {
	if len(r.notEqual) > 0 {
		r.diffs = append(r.diffs, r.firstThree...)
		r.diffs = append(r.diffs, r.notEqual...)
	}
	result := strings.Join(r.diffs, "\n")
	r.diffs = nil
	r.firstThree = nil
	r.notEqual = nil
	r.root = false
	return result
}
