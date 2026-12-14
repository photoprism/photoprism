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
			var optIU gcmp.Option
			var optIF gcmp.Option
			var r DiffReporter
			optRep := gcmp.Reporter(&r)

			// Repeat the following for each Structure associated with Fixtures
			// Set reporter to false
			// Load the database data for the Structure
			// Add the database data into a map, keyed by the Structure's primary key(s)
			// Load the fixture data into a map, keyed by the Structure's primary key(s)
			// Set compare options to ignore unexported fields, and fields that are not controlled by the Fixture definition
			// Execute the differencing
			// Report the result IF there was a difference detected, and set flag about failure.

			r.root = false
			var albumDBFixtures []entity.Album
			require.NoError(t, entity.UnscopedDb().Find(&albumDBFixtures).Error)
			albumDBMap := KeyBy(albumDBFixtures, func(pk entity.Album) string { return fmt.Sprintf("%d", pk.ID) })
			albumFixturesMap := KeyBy(slices.Collect(maps.Values(entity.AlbumFixtures)), func(pk entity.Album) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Album{})
			optIF = cmpopts.IgnoreFields(entity.Album{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(albumFixturesMap, albumDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Album: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var clientDBFixtures []entity.Client
			require.NoError(t, entity.UnscopedDb().Find(&clientDBFixtures).Error)
			clientDBMap := KeyBy(clientDBFixtures, func(pk entity.Client) string { return fmt.Sprintf("%s", pk.ClientUID) })
			clientFixturesMap := KeyBy(slices.Collect(maps.Values(entity.ClientFixtures)), func(pk entity.Client) string { return fmt.Sprintf("%s", pk.ClientUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Client{})
			optIF = cmpopts.IgnoreFields(entity.Client{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(clientFixturesMap, clientDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Client: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var sessionDBFixtures []entity.Session
			require.NoError(t, entity.UnscopedDb().Find(&sessionDBFixtures).Error)
			sessionDBMap := KeyBy(sessionDBFixtures, func(pk entity.Session) string { return fmt.Sprintf("%s", pk.ID) })
			sessionFixturesMap := KeyBy(slices.Collect(maps.Values(entity.SessionFixtures)), func(pk entity.Session) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Session{})
			optIF = cmpopts.IgnoreFields(entity.Session{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(sessionFixturesMap, sessionDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Session: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var userDBFixtures []entity.User
			require.NoError(t, entity.UnscopedDb().Find(&userDBFixtures).Error)
			userDBMap := KeyBy(userDBFixtures, func(pk entity.User) string { return fmt.Sprintf("%d", pk.ID) })
			userFixtures := slices.Collect(maps.Values(entity.UserFixtures))
			// Add the 3 default users
			userFixtures = append(userFixtures, preUserFixtures...)
			userFixturesMap := KeyBy(userFixtures, func(pk entity.User) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.User{})
			optIF = cmpopts.IgnoreFields(entity.User{}, "UpdatedAt", "CreatedAt", "UserDetails", "UserSettings", "PreviewToken", "RefID")
			gcmp.Diff(userFixturesMap, userDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("User: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var userShareDBFixtures []entity.UserShare
			require.NoError(t, entity.UnscopedDb().Find(&userShareDBFixtures).Error)
			userShareDBMap := KeyBy(userShareDBFixtures, func(pk entity.UserShare) string { return fmt.Sprintf("%s, %s", pk.UserUID, pk.ShareUID) })
			userShareFixturesMap := KeyBy(slices.Collect(maps.Values(entity.UserShareFixtures)), func(pk entity.UserShare) string { return fmt.Sprintf("%s, %s", pk.UserUID, pk.ShareUID) })
			optIU = cmpopts.IgnoreUnexported(entity.UserShare{})
			optIF = cmpopts.IgnoreFields(entity.UserShare{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(userShareFixturesMap, userShareDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("UserShare: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var cameraDBFixtures []entity.Camera
			require.NoError(t, entity.UnscopedDb().Find(&cameraDBFixtures).Error)
			cameraDBMap := KeyBy(cameraDBFixtures, func(pk entity.Camera) string { return fmt.Sprintf("%d", pk.ID) })
			// Add the unknown fixture in
			cameraFixtures := slices.Collect(maps.Values(entity.CameraFixtures))
			cameraFixtures = append(cameraFixtures, entity.Camera{ID: 1, CameraSlug: entity.UnknownID, CameraName: "Unknown", CameraMake: entity.MakeNone, CameraModel: entity.ModelUnknown})
			cameraFixturesMap := KeyBy(cameraFixtures, func(pk entity.Camera) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Camera{})
			optIF = cmpopts.IgnoreFields(entity.Camera{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(cameraFixturesMap, cameraDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Camera: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var categoryDBFixtures []entity.Category
			require.NoError(t, entity.UnscopedDb().Find(&categoryDBFixtures).Error)
			categoryDBMap := KeyBy(categoryDBFixtures, func(pk entity.Category) string { return fmt.Sprintf("%d, %d", pk.LabelID, pk.CategoryID) })
			categoryFixturesMap := KeyBy(slices.Collect(maps.Values(entity.CategoryFixtures)), func(pk entity.Category) string { return fmt.Sprintf("%d, %d", pk.LabelID, pk.CategoryID) })
			optIU = cmpopts.IgnoreUnexported(entity.Category{})
			optIF = cmpopts.IgnoreFields(entity.Category{}, "Label", "Category")
			gcmp.Diff(categoryFixturesMap, categoryDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Category: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var cellDBFixtures []entity.Cell
			require.NoError(t, entity.UnscopedDb().Find(&cellDBFixtures).Error)
			cellDBMap := KeyBy(cellDBFixtures, func(pk entity.Cell) string { return fmt.Sprintf("%s", pk.ID) })
			// Add the unknown fixture in
			cellFixtures := slices.Collect(maps.Values(entity.CellFixtures))
			cellFixtures = append(cellFixtures, entity.Cell{ID: entity.UnknownID, Place: &entity.UnknownPlace, PlaceID: entity.UnknownID, CellName: "", CellStreet: "", CellPostcode: "", CellCategory: ""})
			cellFixturesMap := KeyBy(cellFixtures, func(pk entity.Cell) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Cell{})
			optIF = cmpopts.IgnoreFields(entity.Cell{}, "UpdatedAt", "CreatedAt", "Place")
			gcmp.Diff(cellFixturesMap, cellDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Cell: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var countryDBFixtures []entity.Country
			require.NoError(t, entity.UnscopedDb().Find(&countryDBFixtures).Error)
			countryDBMap := KeyBy(countryDBFixtures, func(pk entity.Country) string { return fmt.Sprintf("%s", pk.ID) })
			// Add the unknown fixture in
			countryFixtures := slices.Collect(maps.Values(entity.CountryFixtures))
			countryFixtures = append(countryFixtures, entity.Country{ID: entity.UnknownID, CountryName: pmaps.CountryNames[entity.UnknownID], CountrySlug: entity.UnknownID})
			countryFixturesMap := KeyBy(countryFixtures, func(pk entity.Country) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Country{})
			gcmp.Diff(countryFixturesMap, countryDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Country: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var detailsDBFixtures []entity.Details
			require.NoError(t, entity.UnscopedDb().Find(&detailsDBFixtures).Error)
			detailsDBMap := KeyBy(detailsDBFixtures, func(pk entity.Details) string { return fmt.Sprintf("%d", pk.PhotoID) })
			detailsFixturesMap := KeyBy(slices.Collect(maps.Values(entity.DetailsFixtures)), func(pk entity.Details) string { return fmt.Sprintf("%d", pk.PhotoID) })
			optIU = cmpopts.IgnoreUnexported(entity.Details{})
			optIF = cmpopts.IgnoreFields(entity.Details{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(detailsFixturesMap, detailsDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Details: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var duplicateDBFixtures []entity.Duplicate
			require.NoError(t, entity.UnscopedDb().Find(&duplicateDBFixtures).Error)
			duplicateDBMap := KeyBy(duplicateDBFixtures, func(pk entity.Duplicate) string { return fmt.Sprintf("%s, %s", pk.FileName, pk.FileRoot) })
			// There are no duplicate fixtures as at 2026-12-12
			duplicateFixturesMap := make(map[string]entity.Duplicate, 0)
			// duplicateFixturesMap := KeyBy([]entity.Duplicate{}, func(pk entity.Duplicate) string { return fmt.Sprintf("%s, %s", pk.FileName, pk.FileRoot) })
			optIU = cmpopts.IgnoreUnexported(entity.Duplicate{})
			gcmp.Diff(duplicateFixturesMap, duplicateDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Duplicate: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var faceDBFixtures []entity.Face
			require.NoError(t, entity.UnscopedDb().Find(&faceDBFixtures).Error)
			faceDBMap := KeyBy(faceDBFixtures, func(pk entity.Face) string { return fmt.Sprintf("%s", pk.ID) })
			faceFixturesMap := KeyBy(slices.Collect(maps.Values(entity.FaceFixtures)), func(pk entity.Face) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Face{})
			optIF = cmpopts.IgnoreFields(entity.Face{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(faceFixturesMap, faceDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Face: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var fileDBFixtures []entity.File
			require.NoError(t, entity.UnscopedDb().Find(&fileDBFixtures).Error)
			fileDBMap := KeyBy(fileDBFixtures, func(pk entity.File) string { return fmt.Sprintf("%d", pk.ID) })
			fileFixturesMap := KeyBy(slices.Collect(maps.Values(entity.FileFixtures)), func(pk entity.File) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.File{})
			optIF = cmpopts.IgnoreFields(entity.File{}, "UpdatedAt", "CreatedAt", "PhotoTakenAt", "TimeIndex", "MediaID", "FileColors", "Photo", "Share", "Sync")
			gcmp.Diff(fileFixturesMap, fileDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("File: Fixture vs Database failed with %s", diff)
			}
			r.root = false
			var filesNullMediaID []entity.File
			if allowRemoveNew {
				require.NoError(t, entity.UnscopedDb().Where("media_id IS NULL AND ID <> ?", 1000006).Find(&filesNullMediaID).Error)
			} else {
				fixtureIds := []uint{}
				for _, f := range entity.FileFixtures {
					if f.ID != 1000006 {
						fixtureIds = append(fixtureIds, f.ID)
					}
				}
				require.NoError(t, entity.UnscopedDb().Where("media_id IS NULL AND ID IN (?)", fixtureIds).Find(&filesNullMediaID).Error)
			}
			if !assert.Equal(t, 0, len(filesNullMediaID), "MediaID has been nulled on a record") {
				t.Logf("Missing MediaID discoveredin File(s): %+v", filesNullMediaID)
				failed = true
			}

			r.root = false
			var fileShareDBFixtures []entity.FileShare
			require.NoError(t, entity.UnscopedDb().Find(&fileShareDBFixtures).Error)
			fileShareDBMap := KeyBy(fileShareDBFixtures, func(pk entity.FileShare) string {
				return fmt.Sprintf("%d, %d, %s", pk.FileID, pk.ServiceID, pk.RemoteName)
			})
			fileShareFixturesMap := KeyBy(slices.Collect(maps.Values(entity.FileShareFixtures)), func(pk entity.FileShare) string {
				return fmt.Sprintf("%d, %d, %s", pk.FileID, pk.ServiceID, pk.RemoteName)
			})
			optIU = cmpopts.IgnoreUnexported(entity.FileShare{})
			optIF = cmpopts.IgnoreFields(entity.FileShare{}, "UpdatedAt", "CreatedAt", "File", "Account")
			gcmp.Diff(fileShareFixturesMap, fileShareDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("FileShare: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var fileSyncDBFixtures []entity.FileSync
			require.NoError(t, entity.UnscopedDb().Find(&fileSyncDBFixtures).Error)
			fileSyncDBMap := KeyBy(fileSyncDBFixtures, func(pk entity.FileSync) string { return fmt.Sprintf("%s, %d", pk.RemoteName, pk.ServiceID) })
			fileSyncFixturesMap := KeyBy(slices.Collect(maps.Values(entity.FileSyncFixtures)), func(pk entity.FileSync) string { return fmt.Sprintf("%s, %d", pk.RemoteName, pk.ServiceID) })
			optIU = cmpopts.IgnoreUnexported(entity.FileSync{})
			optIF = cmpopts.IgnoreFields(entity.FileSync{}, "UpdatedAt", "CreatedAt", "File", "Account")
			gcmp.Diff(fileSyncFixturesMap, fileSyncDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("FileSync: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var folderDBFixtures []entity.Folder
			require.NoError(t, entity.UnscopedDb().Find(&folderDBFixtures).Error)
			folderDBMap := KeyBy(folderDBFixtures, func(pk entity.Folder) string { return fmt.Sprintf("%s", pk.FolderUID) })
			folderFixturesMap := KeyBy(slices.Collect(maps.Values(entity.FolderFixtures)), func(pk entity.Folder) string { return fmt.Sprintf("%s", pk.FolderUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Folder{})
			optIF = cmpopts.IgnoreFields(entity.Folder{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(folderFixturesMap, folderDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Folder: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var keywordDBFixtures []entity.Keyword
			require.NoError(t, entity.UnscopedDb().Find(&keywordDBFixtures).Error)
			keywordDBMap := KeyBy(keywordDBFixtures, func(pk entity.Keyword) string { return fmt.Sprintf("%d", pk.ID) })
			keywordFixturesMap := KeyBy(slices.Collect(maps.Values(entity.KeywordFixtures)), func(pk entity.Keyword) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Keyword{})
			gcmp.Diff(keywordFixturesMap, keywordDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Keyword: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var labelDBFixtures []entity.Label
			require.NoError(t, entity.UnscopedDb().Find(&labelDBFixtures).Error)
			labelDBMap := KeyBy(labelDBFixtures, func(pk entity.Label) string { return fmt.Sprintf("%d", pk.ID) })
			labelFixturesMap := KeyBy(slices.Collect(maps.Values(entity.LabelFixtures)), func(pk entity.Label) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Label{})
			optIF = cmpopts.IgnoreFields(entity.Label{}, "UpdatedAt", "CreatedAt", "LabelCategories")
			gcmp.Diff(labelFixturesMap, labelDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Label: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var lensDBFixtures []entity.Lens
			require.NoError(t, entity.UnscopedDb().Find(&lensDBFixtures).Error)
			lensDBMap := KeyBy(lensDBFixtures, func(pk entity.Lens) string { return fmt.Sprintf("%d", pk.ID) })
			// Add unknown fixture
			lensFixtures := slices.Collect(maps.Values(entity.LensFixtures))
			lensFixtures = append(lensFixtures, entity.Lens{ID: 1, LensSlug: entity.UnknownID, LensName: "Unknown", LensMake: "", LensModel: "Unknown"})
			lensFixturesMap := KeyBy(lensFixtures, func(pk entity.Lens) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Lens{})
			optIF = cmpopts.IgnoreFields(entity.Lens{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(lensFixturesMap, lensDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Lens: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var linkDBFixtures []entity.Link
			require.NoError(t, entity.UnscopedDb().Find(&linkDBFixtures).Error)
			linkDBMap := KeyBy(linkDBFixtures, func(pk entity.Link) string { return fmt.Sprintf("%s", pk.LinkUID) })
			linkFixturesMap := KeyBy(slices.Collect(maps.Values(entity.LinkFixtures)), func(pk entity.Link) string { return fmt.Sprintf("%s", pk.LinkUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Link{})
			optIF = cmpopts.IgnoreFields(entity.Link{}, "ModifiedAt", "RefID")
			gcmp.Diff(linkFixturesMap, linkDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Link: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var markerDBFixtures []entity.Marker
			require.NoError(t, entity.UnscopedDb().Find(&markerDBFixtures).Error)
			markerDBMap := KeyBy(markerDBFixtures, func(pk entity.Marker) string { return fmt.Sprintf("%s", pk.MarkerUID) })
			markerFixturesMap := KeyBy(slices.Collect(maps.Values(entity.MarkerFixtures)), func(pk entity.Marker) string { return fmt.Sprintf("%s", pk.MarkerUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Marker{})
			optIF = cmpopts.IgnoreFields(entity.Marker{}, "UpdatedAt", "CreatedAt")
			// Add custom comparator for json.RawMessage so that it compares correctly
			optJSON := gcmp.Comparer(func(x, y json.RawMessage) bool {
				xs := x.String()
				ys := x.String()
				return xs == ys
			})
			gcmp.Diff(markerFixturesMap, markerDBMap, optRep, optIU, optIF, optJSON)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Marker: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var passcodeDBFixtures []entity.Passcode
			require.NoError(t, entity.UnscopedDb().Find(&passcodeDBFixtures).Error)
			passcodeDBMap := KeyBy(passcodeDBFixtures, func(pk entity.Passcode) string { return fmt.Sprintf("%s, %s", pk.UID, pk.KeyType) })
			passcodeFixturesMap := KeyBy(slices.Collect(maps.Values(entity.PasscodeFixtures)), func(pk entity.Passcode) string { return fmt.Sprintf("%s, %s", pk.UID, pk.KeyType) })
			optIU = cmpopts.IgnoreUnexported(entity.Passcode{})
			optIF = cmpopts.IgnoreFields(entity.Passcode{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(passcodeFixturesMap, passcodeDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Passcode: Fixture vs Database failed with %s", diff)
			}

			// Passwords in the database are hashed, so need to use the Password.Valid function to check if they are correct.
			var passwordDBFixtures []entity.Password
			passwordFixtures := slices.Collect(maps.Values(entity.PasswordFixtures))
			admin := entity.FindUser(entity.Admin)
			require.NotNil(t, admin)
			passwordFixtures = append(passwordFixtures, entity.PasswordFixture{UID: admin.UserUID, Password: "photoprism"})
			require.NoError(t, entity.UnscopedDb().Find(&passwordDBFixtures).Error)
			passwordDBMap := KeyBy(passwordDBFixtures, func(pk entity.Password) string { return fmt.Sprintf("%s", pk.UID) })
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
			if len(passwordDBMap) > 0 && allowRemoveNew {
				t.Logf("Password: Extra Password records found %+v", passwordDBMap)
				for _, p := range passcodeDBMap {
					t.Logf("%+v", p)
				}
			}

			r.root = false
			var photoAlbumDBFixtures []entity.PhotoAlbum
			require.NoError(t, entity.UnscopedDb().Find(&photoAlbumDBFixtures).Error)
			photoAlbumDBMap := KeyBy(photoAlbumDBFixtures, func(pk entity.PhotoAlbum) string { return fmt.Sprintf("%s, %s", pk.PhotoUID, pk.AlbumUID) })
			photoAlbumFixturesMap := KeyBy(slices.Collect(maps.Values(entity.PhotoAlbumFixtures)), func(pk entity.PhotoAlbum) string { return fmt.Sprintf("%s, %s", pk.PhotoUID, pk.AlbumUID) })
			optIU = cmpopts.IgnoreUnexported(entity.PhotoAlbum{})
			optIF = cmpopts.IgnoreFields(entity.PhotoAlbum{}, "UpdatedAt", "CreatedAt", "Photo", "Album")
			gcmp.Diff(photoAlbumFixturesMap, photoAlbumDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("PhotoAlbum: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var photoDBFixtures []entity.Photo
			require.NoError(t, entity.UnscopedDb().Find(&photoDBFixtures).Error)
			photoDBMap := KeyBy(photoDBFixtures, func(pk entity.Photo) string { return fmt.Sprintf("%d", pk.ID) })
			photoFixturesMap := KeyBy(slices.Collect(maps.Values(entity.PhotoFixtures)), func(pk entity.Photo) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Photo{})
			optIF = cmpopts.IgnoreFields(entity.Photo{}, "UpdatedAt", "CreatedAt", "Details", "Camera", "Cell", "Lens", "Place", "Keywords", "Albums", "Files", "Labels", "PhotoDescription", "DescriptionSrc", "TakenAt", "TakenAtLocal")
			gcmp.Diff(photoFixturesMap, photoDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Photo: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var photoKeywordDBFixtures []entity.PhotoKeyword
			photoKeywordFixtures := slices.Collect(maps.Values(entity.PhotoKeywordFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&photoKeywordDBFixtures).Error)
			photoKeywordDBMap := KeyBy(photoKeywordDBFixtures, func(pk entity.PhotoKeyword) string { return fmt.Sprintf("%d, %d", pk.PhotoID, pk.KeywordID) })
			photoKeywordFixtureMap := KeyBy(photoKeywordFixtures, func(pk entity.PhotoKeyword) string { return fmt.Sprintf("%d, %d", pk.PhotoID, pk.KeywordID) })
			optIU = cmpopts.IgnoreUnexported(entity.PhotoKeyword{})
			gcmp.Diff(photoKeywordFixtureMap, photoKeywordDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("PhotoKeyword: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var placeDBFixtures []entity.Place
			require.NoError(t, entity.UnscopedDb().Find(&placeDBFixtures).Error)
			placeDBMap := KeyBy(placeDBFixtures, func(pk entity.Place) string { return fmt.Sprintf("%s", pk.ID) })
			// Add unknown fixture
			placeFixtures := slices.Collect(maps.Values(entity.PlaceFixtures))
			placeFixtures = append(placeFixtures, entity.Place{ID: entity.UnknownID, PlaceLabel: "Unknown", PlaceDistrict: "Unknown", PlaceCity: "Unknown", PlaceState: "Unknown", PlaceCountry: entity.UnknownID, PlaceKeywords: "", PlaceFavorite: false, PhotoCount: -1})
			placeFixturesMap := KeyBy(placeFixtures, func(pk entity.Place) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Place{})
			optIF = cmpopts.IgnoreFields(entity.Place{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(placeFixturesMap, placeDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Place: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var reactionDBFixtures []entity.Reaction
			require.NoError(t, entity.UnscopedDb().Find(&reactionDBFixtures).Error)
			reactionDBMap := KeyBy(reactionDBFixtures, func(pk entity.Reaction) string { return fmt.Sprintf("%s, %s, %s", pk.UID, pk.UserUID, pk.Reaction) })
			reactionFixturesMap := KeyBy(slices.Collect(maps.Values(entity.ReactionFixtures)), func(pk entity.Reaction) string { return fmt.Sprintf("%s, %s, %s", pk.UID, pk.UserUID, pk.Reaction) })
			optIU = cmpopts.IgnoreUnexported(entity.Reaction{})
			gcmp.Diff(reactionFixturesMap, reactionDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Reaction: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var serviceDBFixtures []entity.Service
			require.NoError(t, entity.UnscopedDb().Find(&serviceDBFixtures).Error)
			serviceDBMap := KeyBy(serviceDBFixtures, func(pk entity.Service) string { return fmt.Sprintf("%d", pk.ID) })
			serviceFixturesMap := KeyBy(slices.Collect(maps.Values(entity.ServiceFixtures)), func(pk entity.Service) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(entity.Service{})
			optIF = cmpopts.IgnoreFields(entity.Service{}, "UpdatedAt", "CreatedAt", "SyncDate")
			gcmp.Diff(serviceFixturesMap, serviceDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Service: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var subjectDBFixtures []entity.Subject
			require.NoError(t, entity.UnscopedDb().Find(&subjectDBFixtures).Error)
			subjectDBMap := KeyBy(subjectDBFixtures, func(pk entity.Subject) string { return fmt.Sprintf("%s", pk.SubjUID) })
			subjectFixturesMap := KeyBy(slices.Collect(maps.Values(entity.SubjectFixtures)), func(pk entity.Subject) string { return fmt.Sprintf("%s", pk.SubjUID) })
			optIU = cmpopts.IgnoreUnexported(entity.Subject{})
			optIF = cmpopts.IgnoreFields(entity.Subject{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(subjectFixturesMap, subjectDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Subject: Fixture vs Database failed with %s", diff)
			}

			if failed && strings.ToLower(validateMode) == "fail" {
				t.Fatal()
			}
		})
	}
}

// KeyBy converts any slice into a map using a key-selector function.
func KeyBy[T any, K comparable](items []T, keyFn func(T) K) map[K]T {
	result := make(map[K]T, len(items))
	for _, item := range items {
		result[keyFn(item)] = item
	}
	return result
}

// DiffReporter is the struct to hold the information generated by the diff process
type DiffReporter struct {
	path       gcmp.Path
	diffs      []string
	currs      gcmp.PathStep
	firstField []string
	notEqual   []string
	root       bool
	baseLen    int
}

// PushStep pushes the current PathStep into the DiffReporter struct
func (r *DiffReporter) PushStep(ps gcmp.PathStep) {
	r.path = append(r.path, ps)
	r.currs = ps
}

// safeFormat formats the reflect.Value with specific handling for uints.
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

// Report processes the current record from the Diff and updates the DiffReporter if needed.
// The 1st field in the struct is kept so that the Map's key is reported out to allow
// the reader to know what record was impacted.
func (r *DiffReporter) Report(rs gcmp.Result) {
	if !r.root {
		r.root = true
		r.firstField = nil
		r.notEqual = nil
		r.baseLen = len(r.path) - 1
	}
	switch len(r.path) - r.baseLen {
	case 0:
		// Append if there was a previous not matched record
		if len(r.notEqual) > 0 {
			r.diffs = append(r.diffs, r.firstField...)
			r.diffs = append(r.diffs, r.notEqual...)
		}
		r.firstField = nil
		r.notEqual = nil
		if !rs.Equal() {
			// We are on a record that doesn't exist on the other side, so append this record
			vx, vy := r.path.Last().Values()
			// Ignore if it is invalid and we can't remove new records.
			if allowRemoveNew || vx.IsValid() {
				r.diffs = append(r.diffs, fmt.Sprintf("%#v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
			}
		}
	case 1:
		if sf, ok := r.currs.(gcmp.StructField); ok {
			idx := sf.Index()
			vx, vy := r.path.Last().Values()
			switch idx {
			case 0:
				if len(r.notEqual) > 0 {
					r.diffs = append(r.diffs, r.firstField...)
					r.diffs = append(r.diffs, r.notEqual...)
				}
				r.firstField = nil
				r.notEqual = nil

				if rs.Equal() {
					r.firstField = append(r.firstField, fmt.Sprintf("%#v\t : %v", r.path, safeFormat(vx)))
				} else {
					if allowRemoveNew || vx.IsValid() {
						r.notEqual = append(r.notEqual, fmt.Sprintf("%#v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
					}
				}
			default:
				if !rs.Equal() {
					if allowRemoveNew || vx.IsValid() {
						r.notEqual = append(r.notEqual, fmt.Sprintf("%+v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
					}
				}
			}
		} else {
			// We are on a record that doesn't exist on the other side, so append this record
			vx, vy := r.path.Last().Values()
			// Ignore if it is invalid and we can't remove new records.
			if allowRemoveNew || vx.IsValid() {
				r.diffs = append(r.diffs, fmt.Sprintf("%#v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
			}
		}
	default:
		if !rs.Equal() {
			vx, vy := r.path.Last().Values()
			if allowRemoveNew || vx.IsValid() {
				r.notEqual = append(r.notEqual, fmt.Sprintf("%#v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
			}
		}
	}
}

// PopStep is called after PushStep/Report to move back up the path
func (r *DiffReporter) PopStep() {
	r.path = r.path[:len(r.path)-1]
}

// String converts the information in the DiffReporter into a string for display to the user.
func (r *DiffReporter) String() string {
	if len(r.notEqual) > 0 {
		r.diffs = append(r.diffs, r.firstField...)
		r.diffs = append(r.diffs, r.notEqual...)
	}
	result := strings.Join(r.diffs, "\n")
	r.diffs = nil
	r.firstField = nil
	r.notEqual = nil
	r.root = false
	return result
}
