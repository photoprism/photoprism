package entity

// This file is the secondary version of the validation routines for entity.
// The primary file is in internal/testextras/testentity/test_validate.go which has the same cleanups, but all as Public functions.
// If you need to make changes, then ensure that they are made to this file, and the one in internal/testextras/testentity/test_validate.go
//
// Cloning back from internal/testextras/testentity/test_validate.go requires this comment and above to be kept,
// The function definition:
/*
func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		testValidateFixtures(t)
	}
}
*/
//  and:
// (Single quotes below are not included in the replacement, but indicate the search and replacement strings)
// refactor  'package testentity' to 'package entity'
// replace 'entity.' with '' (nothing)
// remove the "github.com/photoprism/photoprism/internal/entity" import
// replace 'CleanupTest' with 'cleanupTest'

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

	pmaps "github.com/photoprism/photoprism/internal/service/maps"
)

func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		testValidateFixtures(t)
	}
}

// ToDo: Move this into another Branch for a separate PR!

// testValidateFixtures checks that all the fixture records are in the database and correct.
// It will fail the test if differences (additions or subtractions) are detected AND PHOTOPRISM_TEST_CLEANUP = fail (case insensitive).
// Please note that not having fail enabled will result in cummulative fixture differences if running for multiple tests.
// This is intended to be a development helper function to allow detection of changes within new tests as they are developed,
// making it easier to create the required t.Cleanup's in your tests.  Add a call to it at the start of your test function
// and run the test with PHOTOPRISM_TEST_CLEANUP set to a value (eg. TRUE) in the environment for this function to be active.
// Please remove the call to this function before checking your code in.
func testValidateFixtures(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		validateMode := os.Getenv("PHOTOPRISM_TEST_CLEANUP")
		// Setup storage of "fixtures" that are dynamically created
		var photoLabelFixtures []PhotoLabel
		require.NoError(t, UnscopedDb().Find(&photoLabelFixtures).Error)
		var categoryFixtures []Category
		require.NoError(t, UnscopedDb().Find(&categoryFixtures).Error)
		var preUserFixtures []User
		require.NoError(t, UnscopedDb().Where("id in (-2,-1,1)").Find(&preUserFixtures).Error)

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
			var albumDBFixtures []Album
			require.NoError(t, UnscopedDb().Find(&albumDBFixtures).Error)
			albumDBMap := KeyBy(albumDBFixtures, func(pk Album) string { return fmt.Sprintf("%d", pk.ID) })
			albumFixturesMap := KeyBy(slices.Collect(maps.Values(AlbumFixtures)), func(pk Album) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Album{})
			optIF = cmpopts.IgnoreFields(Album{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(albumFixturesMap, albumDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Album: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var clientDBFixtures []Client
			require.NoError(t, UnscopedDb().Find(&clientDBFixtures).Error)
			clientDBMap := KeyBy(clientDBFixtures, func(pk Client) string { return fmt.Sprintf("%s", pk.ClientUID) })
			clientFixturesMap := KeyBy(slices.Collect(maps.Values(ClientFixtures)), func(pk Client) string { return fmt.Sprintf("%s", pk.ClientUID) })
			optIU = cmpopts.IgnoreUnexported(Client{})
			optIF = cmpopts.IgnoreFields(Client{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(clientFixturesMap, clientDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Client: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var sessionDBFixtures []Session
			require.NoError(t, UnscopedDb().Find(&sessionDBFixtures).Error)
			sessionDBMap := KeyBy(sessionDBFixtures, func(pk Session) string { return fmt.Sprintf("%s", pk.ID) })
			sessionFixturesMap := KeyBy(slices.Collect(maps.Values(SessionFixtures)), func(pk Session) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Session{})
			optIF = cmpopts.IgnoreFields(Session{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(sessionFixturesMap, sessionDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Session: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var userDBFixtures []User
			require.NoError(t, UnscopedDb().Find(&userDBFixtures).Error)
			userDBMap := KeyBy(userDBFixtures, func(pk User) string { return fmt.Sprintf("%d", pk.ID) })
			userFixtures := slices.Collect(maps.Values(UserFixtures))
			// Add the 3 default users
			userFixtures = append(userFixtures, preUserFixtures...)
			userFixturesMap := KeyBy(userFixtures, func(pk User) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(User{})
			optIF = cmpopts.IgnoreFields(User{}, "UpdatedAt", "CreatedAt", "UserDetails", "UserSettings", "PreviewToken", "RefID")
			gcmp.Diff(userFixturesMap, userDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("User: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var userShareDBFixtures []UserShare
			require.NoError(t, UnscopedDb().Find(&userShareDBFixtures).Error)
			userShareDBMap := KeyBy(userShareDBFixtures, func(pk UserShare) string { return fmt.Sprintf("%s, %s", pk.UserUID, pk.ShareUID) })
			userShareFixturesMap := KeyBy(slices.Collect(maps.Values(UserShareFixtures)), func(pk UserShare) string { return fmt.Sprintf("%s, %s", pk.UserUID, pk.ShareUID) })
			optIU = cmpopts.IgnoreUnexported(UserShare{})
			optIF = cmpopts.IgnoreFields(UserShare{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(userShareFixturesMap, userShareDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("UserShare: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var cameraDBFixtures []Camera
			require.NoError(t, UnscopedDb().Find(&cameraDBFixtures).Error)
			cameraDBMap := KeyBy(cameraDBFixtures, func(pk Camera) string { return fmt.Sprintf("%d", pk.ID) })
			// Add the unknown fixture in
			cameraFixtures := slices.Collect(maps.Values(CameraFixtures))
			cameraFixtures = append(cameraFixtures, Camera{ID: 1, CameraSlug: UnknownID, CameraName: "Unknown", CameraMake: MakeNone, CameraModel: ModelUnknown})
			cameraFixturesMap := KeyBy(cameraFixtures, func(pk Camera) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Camera{})
			optIF = cmpopts.IgnoreFields(Camera{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(cameraFixturesMap, cameraDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Camera: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var categoryDBFixtures []Category
			require.NoError(t, UnscopedDb().Find(&categoryDBFixtures).Error)
			categoryDBMap := KeyBy(categoryDBFixtures, func(pk Category) string { return fmt.Sprintf("%d, %d", pk.LabelID, pk.CategoryID) })
			categoryFixturesMap := KeyBy(slices.Collect(maps.Values(CategoryFixtures)), func(pk Category) string { return fmt.Sprintf("%d, %d", pk.LabelID, pk.CategoryID) })
			optIU = cmpopts.IgnoreUnexported(Category{})
			optIF = cmpopts.IgnoreFields(Category{}, "Label", "Category")
			gcmp.Diff(categoryFixturesMap, categoryDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Category: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var cellDBFixtures []Cell
			require.NoError(t, UnscopedDb().Find(&cellDBFixtures).Error)
			cellDBMap := KeyBy(cellDBFixtures, func(pk Cell) string { return fmt.Sprintf("%s", pk.ID) })
			// Add the unknown fixture in
			cellFixtures := slices.Collect(maps.Values(CellFixtures))
			cellFixtures = append(cellFixtures, Cell{ID: UnknownID, Place: &UnknownPlace, PlaceID: UnknownID, CellName: "", CellStreet: "", CellPostcode: "", CellCategory: ""})
			cellFixturesMap := KeyBy(cellFixtures, func(pk Cell) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Cell{})
			optIF = cmpopts.IgnoreFields(Cell{}, "UpdatedAt", "CreatedAt", "Place")
			gcmp.Diff(cellFixturesMap, cellDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Cell: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var countryDBFixtures []Country
			require.NoError(t, UnscopedDb().Find(&countryDBFixtures).Error)
			countryDBMap := KeyBy(countryDBFixtures, func(pk Country) string { return fmt.Sprintf("%s", pk.ID) })
			// Add the unknown fixture in
			countryFixtures := slices.Collect(maps.Values(CountryFixtures))
			countryFixtures = append(countryFixtures, Country{ID: UnknownID, CountryName: pmaps.CountryNames[UnknownID], CountrySlug: UnknownID})
			countryFixturesMap := KeyBy(countryFixtures, func(pk Country) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Country{})
			gcmp.Diff(countryFixturesMap, countryDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Country: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var detailsDBFixtures []Details
			require.NoError(t, UnscopedDb().Find(&detailsDBFixtures).Error)
			detailsDBMap := KeyBy(detailsDBFixtures, func(pk Details) string { return fmt.Sprintf("%d", pk.PhotoID) })
			detailsFixturesMap := KeyBy(slices.Collect(maps.Values(DetailsFixtures)), func(pk Details) string { return fmt.Sprintf("%d", pk.PhotoID) })
			optIU = cmpopts.IgnoreUnexported(Details{})
			optIF = cmpopts.IgnoreFields(Details{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(detailsFixturesMap, detailsDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Details: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var duplicateDBFixtures []Duplicate
			require.NoError(t, UnscopedDb().Find(&duplicateDBFixtures).Error)
			duplicateDBMap := KeyBy(duplicateDBFixtures, func(pk Duplicate) string { return fmt.Sprintf("%s, %s", pk.FileName, pk.FileRoot) })
			// There are no duplicate fixtures as at 2026-12-12
			duplicateFixturesMap := make(map[string]Duplicate, 0)
			// duplicateFixturesMap := KeyBy([]Duplicate{}, func(pk Duplicate) string { return fmt.Sprintf("%s, %s", pk.FileName, pk.FileRoot) })
			optIU = cmpopts.IgnoreUnexported(Duplicate{})
			gcmp.Diff(duplicateFixturesMap, duplicateDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Duplicate: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var faceDBFixtures []Face
			require.NoError(t, UnscopedDb().Find(&faceDBFixtures).Error)
			faceDBMap := KeyBy(faceDBFixtures, func(pk Face) string { return fmt.Sprintf("%s", pk.ID) })
			faceFixturesMap := KeyBy(slices.Collect(maps.Values(FaceFixtures)), func(pk Face) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Face{})
			optIF = cmpopts.IgnoreFields(Face{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(faceFixturesMap, faceDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Face: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var fileDBFixtures []File
			require.NoError(t, UnscopedDb().Find(&fileDBFixtures).Error)
			fileDBMap := KeyBy(fileDBFixtures, func(pk File) string { return fmt.Sprintf("%d", pk.ID) })
			fileFixturesMap := KeyBy(slices.Collect(maps.Values(FileFixtures)), func(pk File) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(File{})
			optIF = cmpopts.IgnoreFields(File{}, "UpdatedAt", "CreatedAt", "PhotoTakenAt", "TimeIndex", "MediaID", "FileColors", "Photo", "Share", "Sync")
			gcmp.Diff(fileFixturesMap, fileDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("File: Fixture vs Database failed with %s", diff)
			}
			r.root = false
			var filesNullMediaID []File
			if allowRemoveNew {
				require.NoError(t, UnscopedDb().Where("media_id IS NULL AND ID <> ?", 1000006).Find(&filesNullMediaID).Error)
			} else {
				fixtureIds := []uint{}
				for _, f := range FileFixtures {
					if f.ID != 1000006 {
						fixtureIds = append(fixtureIds, f.ID)
					}
				}
				require.NoError(t, UnscopedDb().Where("media_id IS NULL AND ID IN (?)", fixtureIds).Find(&filesNullMediaID).Error)
			}
			if !assert.Equal(t, 0, len(filesNullMediaID), "MediaID has been nulled on a record") {
				t.Logf("Missing MediaID discoveredin File(s): %+v", filesNullMediaID)
				failed = true
			}

			r.root = false
			var fileShareDBFixtures []FileShare
			require.NoError(t, UnscopedDb().Find(&fileShareDBFixtures).Error)
			fileShareDBMap := KeyBy(fileShareDBFixtures, func(pk FileShare) string {
				return fmt.Sprintf("%d, %d, %s", pk.FileID, pk.ServiceID, pk.RemoteName)
			})
			fileShareFixturesMap := KeyBy(slices.Collect(maps.Values(FileShareFixtures)), func(pk FileShare) string {
				return fmt.Sprintf("%d, %d, %s", pk.FileID, pk.ServiceID, pk.RemoteName)
			})
			optIU = cmpopts.IgnoreUnexported(FileShare{})
			optIF = cmpopts.IgnoreFields(FileShare{}, "UpdatedAt", "CreatedAt", "File", "Account")
			gcmp.Diff(fileShareFixturesMap, fileShareDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("FileShare: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var fileSyncDBFixtures []FileSync
			require.NoError(t, UnscopedDb().Find(&fileSyncDBFixtures).Error)
			fileSyncDBMap := KeyBy(fileSyncDBFixtures, func(pk FileSync) string { return fmt.Sprintf("%s, %d", pk.RemoteName, pk.ServiceID) })
			fileSyncFixturesMap := KeyBy(slices.Collect(maps.Values(FileSyncFixtures)), func(pk FileSync) string { return fmt.Sprintf("%s, %d", pk.RemoteName, pk.ServiceID) })
			optIU = cmpopts.IgnoreUnexported(FileSync{})
			optIF = cmpopts.IgnoreFields(FileSync{}, "UpdatedAt", "CreatedAt", "File", "Account")
			gcmp.Diff(fileSyncFixturesMap, fileSyncDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("FileSync: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var folderDBFixtures []Folder
			require.NoError(t, UnscopedDb().Find(&folderDBFixtures).Error)
			folderDBMap := KeyBy(folderDBFixtures, func(pk Folder) string { return fmt.Sprintf("%s", pk.FolderUID) })
			folderFixturesMap := KeyBy(slices.Collect(maps.Values(FolderFixtures)), func(pk Folder) string { return fmt.Sprintf("%s", pk.FolderUID) })
			optIU = cmpopts.IgnoreUnexported(Folder{})
			optIF = cmpopts.IgnoreFields(Folder{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(folderFixturesMap, folderDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Folder: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var keywordDBFixtures []Keyword
			require.NoError(t, UnscopedDb().Find(&keywordDBFixtures).Error)
			keywordDBMap := KeyBy(keywordDBFixtures, func(pk Keyword) string { return fmt.Sprintf("%d", pk.ID) })
			keywordFixturesMap := KeyBy(slices.Collect(maps.Values(KeywordFixtures)), func(pk Keyword) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Keyword{})
			gcmp.Diff(keywordFixturesMap, keywordDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Keyword: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var labelDBFixtures []Label
			require.NoError(t, UnscopedDb().Find(&labelDBFixtures).Error)
			labelDBMap := KeyBy(labelDBFixtures, func(pk Label) string { return fmt.Sprintf("%d", pk.ID) })
			labelFixturesMap := KeyBy(slices.Collect(maps.Values(LabelFixtures)), func(pk Label) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Label{})
			optIF = cmpopts.IgnoreFields(Label{}, "UpdatedAt", "CreatedAt", "LabelCategories")
			gcmp.Diff(labelFixturesMap, labelDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Label: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var lensDBFixtures []Lens
			require.NoError(t, UnscopedDb().Find(&lensDBFixtures).Error)
			lensDBMap := KeyBy(lensDBFixtures, func(pk Lens) string { return fmt.Sprintf("%d", pk.ID) })
			// Add unknown fixture
			lensFixtures := slices.Collect(maps.Values(LensFixtures))
			lensFixtures = append(lensFixtures, Lens{ID: 1, LensSlug: UnknownID, LensName: "Unknown", LensMake: "", LensModel: "Unknown"})
			lensFixturesMap := KeyBy(lensFixtures, func(pk Lens) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Lens{})
			optIF = cmpopts.IgnoreFields(Lens{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(lensFixturesMap, lensDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Lens: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var linkDBFixtures []Link
			require.NoError(t, UnscopedDb().Find(&linkDBFixtures).Error)
			linkDBMap := KeyBy(linkDBFixtures, func(pk Link) string { return fmt.Sprintf("%s", pk.LinkUID) })
			linkFixturesMap := KeyBy(slices.Collect(maps.Values(LinkFixtures)), func(pk Link) string { return fmt.Sprintf("%s", pk.LinkUID) })
			optIU = cmpopts.IgnoreUnexported(Link{})
			optIF = cmpopts.IgnoreFields(Link{}, "ModifiedAt", "RefID")
			gcmp.Diff(linkFixturesMap, linkDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Link: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var markerDBFixtures []Marker
			require.NoError(t, UnscopedDb().Find(&markerDBFixtures).Error)
			markerDBMap := KeyBy(markerDBFixtures, func(pk Marker) string { return fmt.Sprintf("%s", pk.MarkerUID) })
			markerFixturesMap := KeyBy(slices.Collect(maps.Values(MarkerFixtures)), func(pk Marker) string { return fmt.Sprintf("%s", pk.MarkerUID) })
			optIU = cmpopts.IgnoreUnexported(Marker{})
			optIF = cmpopts.IgnoreFields(Marker{}, "UpdatedAt", "CreatedAt")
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
			var passcodeDBFixtures []Passcode
			require.NoError(t, UnscopedDb().Find(&passcodeDBFixtures).Error)
			passcodeDBMap := KeyBy(passcodeDBFixtures, func(pk Passcode) string { return fmt.Sprintf("%s, %s", pk.UID, pk.KeyType) })
			passcodeFixturesMap := KeyBy(slices.Collect(maps.Values(PasscodeFixtures)), func(pk Passcode) string { return fmt.Sprintf("%s, %s", pk.UID, pk.KeyType) })
			optIU = cmpopts.IgnoreUnexported(Passcode{})
			optIF = cmpopts.IgnoreFields(Passcode{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(passcodeFixturesMap, passcodeDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Passcode: Fixture vs Database failed with %s", diff)
			}

			// Passwords in the database are hashed, so need to use the Password.Valid function to check if they are correct.
			var passwordDBFixtures []Password
			passwordFixtures := slices.Collect(maps.Values(PasswordFixtures))
			admin := FindUser(Admin)
			require.NotNil(t, admin)
			passwordFixtures = append(passwordFixtures, PasswordFixture{UID: admin.UserUID, Password: "photoprism"})
			require.NoError(t, UnscopedDb().Find(&passwordDBFixtures).Error)
			passwordDBMap := KeyBy(passwordDBFixtures, func(pk Password) string { return fmt.Sprintf("%s", pk.UID) })
			for _, p := range passwordFixtures {
				if m, ok := passwordDBMap[p.UID]; ok {
					if !m.Valid(p.Password) {
						failed = true
						t.Logf("Password: Fixture %s password not matched", p.UID)
					}
					delete(passwordDBMap, p.UID)
				} else {
					failed = true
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
			var photoAlbumDBFixtures []PhotoAlbum
			require.NoError(t, UnscopedDb().Find(&photoAlbumDBFixtures).Error)
			photoAlbumDBMap := KeyBy(photoAlbumDBFixtures, func(pk PhotoAlbum) string { return fmt.Sprintf("%s, %s", pk.PhotoUID, pk.AlbumUID) })
			photoAlbumFixturesMap := KeyBy(slices.Collect(maps.Values(PhotoAlbumFixtures)), func(pk PhotoAlbum) string { return fmt.Sprintf("%s, %s", pk.PhotoUID, pk.AlbumUID) })
			optIU = cmpopts.IgnoreUnexported(PhotoAlbum{})
			optIF = cmpopts.IgnoreFields(PhotoAlbum{}, "UpdatedAt", "CreatedAt", "Photo", "Album")
			gcmp.Diff(photoAlbumFixturesMap, photoAlbumDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("PhotoAlbum: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var photoDBFixtures []Photo
			require.NoError(t, UnscopedDb().Find(&photoDBFixtures).Error)
			photoDBMap := KeyBy(photoDBFixtures, func(pk Photo) string { return fmt.Sprintf("%d", pk.ID) })
			photoFixturesMap := KeyBy(slices.Collect(maps.Values(PhotoFixtures)), func(pk Photo) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Photo{})
			optIF = cmpopts.IgnoreFields(Photo{}, "UpdatedAt", "CreatedAt", "Details", "Camera", "Cell", "Lens", "Place", "Keywords", "Albums", "Files", "Labels", "PhotoDescription", "DescriptionSrc", "TakenAt", "TakenAtLocal")
			gcmp.Diff(photoFixturesMap, photoDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Photo: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var photoKeywordDBFixtures []PhotoKeyword
			photoKeywordFixtures := slices.Collect(maps.Values(PhotoKeywordFixtures))
			require.NoError(t, UnscopedDb().Find(&photoKeywordDBFixtures).Error)
			photoKeywordDBMap := KeyBy(photoKeywordDBFixtures, func(pk PhotoKeyword) string { return fmt.Sprintf("%d, %d", pk.PhotoID, pk.KeywordID) })
			photoKeywordFixtureMap := KeyBy(photoKeywordFixtures, func(pk PhotoKeyword) string { return fmt.Sprintf("%d, %d", pk.PhotoID, pk.KeywordID) })
			optIU = cmpopts.IgnoreUnexported(PhotoKeyword{})
			gcmp.Diff(photoKeywordFixtureMap, photoKeywordDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("PhotoKeyword: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var placeDBFixtures []Place
			require.NoError(t, UnscopedDb().Find(&placeDBFixtures).Error)
			placeDBMap := KeyBy(placeDBFixtures, func(pk Place) string { return fmt.Sprintf("%s", pk.ID) })
			// Add unknown fixture
			placeFixtures := slices.Collect(maps.Values(PlaceFixtures))
			placeFixtures = append(placeFixtures, Place{ID: UnknownID, PlaceLabel: "Unknown", PlaceDistrict: "Unknown", PlaceCity: "Unknown", PlaceState: "Unknown", PlaceCountry: UnknownID, PlaceKeywords: "", PlaceFavorite: false, PhotoCount: -1})
			placeFixturesMap := KeyBy(placeFixtures, func(pk Place) string { return fmt.Sprintf("%s", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Place{})
			optIF = cmpopts.IgnoreFields(Place{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(placeFixturesMap, placeDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Place: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var reactionDBFixtures []Reaction
			require.NoError(t, UnscopedDb().Find(&reactionDBFixtures).Error)
			reactionDBMap := KeyBy(reactionDBFixtures, func(pk Reaction) string { return fmt.Sprintf("%s, %s, %s", pk.UID, pk.UserUID, pk.Reaction) })
			reactionFixturesMap := KeyBy(slices.Collect(maps.Values(ReactionFixtures)), func(pk Reaction) string { return fmt.Sprintf("%s, %s, %s", pk.UID, pk.UserUID, pk.Reaction) })
			optIU = cmpopts.IgnoreUnexported(Reaction{})
			gcmp.Diff(reactionFixturesMap, reactionDBMap, optRep, optIU)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Reaction: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var serviceDBFixtures []Service
			require.NoError(t, UnscopedDb().Find(&serviceDBFixtures).Error)
			serviceDBMap := KeyBy(serviceDBFixtures, func(pk Service) string { return fmt.Sprintf("%d", pk.ID) })
			serviceFixturesMap := KeyBy(slices.Collect(maps.Values(ServiceFixtures)), func(pk Service) string { return fmt.Sprintf("%d", pk.ID) })
			optIU = cmpopts.IgnoreUnexported(Service{})
			optIF = cmpopts.IgnoreFields(Service{}, "UpdatedAt", "CreatedAt", "SyncDate")
			gcmp.Diff(serviceFixturesMap, serviceDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Service: Fixture vs Database failed with %s", diff)
			}

			r.root = false
			var subjectDBFixtures []Subject
			require.NoError(t, UnscopedDb().Find(&subjectDBFixtures).Error)
			subjectDBMap := KeyBy(subjectDBFixtures, func(pk Subject) string { return fmt.Sprintf("%s", pk.SubjUID) })
			subjectFixturesMap := KeyBy(slices.Collect(maps.Values(SubjectFixtures)), func(pk Subject) string { return fmt.Sprintf("%s", pk.SubjUID) })
			optIU = cmpopts.IgnoreUnexported(Subject{})
			optIF = cmpopts.IgnoreFields(Subject{}, "UpdatedAt", "CreatedAt")
			gcmp.Diff(subjectFixturesMap, subjectDBMap, optRep, optIU, optIF)
			if diff := r.String(); diff != "" {
				failed = true
				t.Logf("Subject: Fixture vs Database failed with %s", diff)
			}

			if failed && strings.ToLower(validateMode) == "fail" {
				t.Fatal("TestValidateFixtures has reported failure")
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
