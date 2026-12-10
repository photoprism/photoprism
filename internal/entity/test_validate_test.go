package entity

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

	pmaps "github.com/photoprism/photoprism/internal/service/maps"
)

func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		testValidateFixtures(t)
	}
}

// ToDo: Move this into another Branch for a separate PR!

// TestValidateFixtures checks that all the fixture records are in the database and correct.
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
			var optSS gcmp.Option
			var optIU gcmp.Option
			var optIF gcmp.Option
			var r DiffReporter
			optRep := gcmp.Reporter(&r)

			r.root = false
			var albumDBFixtures []Album
			albumFixtures := slices.Collect(maps.Values(AlbumFixtures))
			require.NoError(t, UnscopedDb().Find(&albumDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Album) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Album{})
			optIF = cmpopts.IgnoreFields(Album{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(albumFixtures, albumDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Album: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var clientDBFixtures []Client
			clientFixtures := slices.Collect(maps.Values(ClientFixtures))
			require.NoError(t, UnscopedDb().Find(&clientDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Client) int { return cmp.Compare(a.ClientUID, b.ClientUID) })
			optIU = cmpopts.IgnoreUnexported(Client{})
			optIF = cmpopts.IgnoreFields(Client{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(clientFixtures, clientDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Client: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var sessionDBFixtures []Session
			sessionFixtures := slices.Collect(maps.Values(SessionFixtures))
			require.NoError(t, UnscopedDb().Find(&sessionDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Session) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Session{})
			optIF = cmpopts.IgnoreFields(Session{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(sessionFixtures, sessionDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Session: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var userDBFixtures []User
			userFixtures := slices.Collect(maps.Values(UserFixtures))
			// Add the 3 default users
			userFixtures = append(userFixtures, preUserFixtures...)
			require.NoError(t, UnscopedDb().Find(&userDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b User) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(User{})
			optIF = cmpopts.IgnoreFields(User{}, "UpdatedAt", "CreatedAt", "UserDetails", "UserSettings", "PreviewToken", "RefID")
			if diff := gcmp.Diff(userFixtures, userDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("User: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var userShareDBFixtures []UserShare
			userShareFixtures := slices.Collect(maps.Values(UserShareFixtures))
			require.NoError(t, UnscopedDb().Find(&userShareDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b UserShare) int {
				return cmp.Or(cmp.Compare(a.UserUID, b.UserUID), cmp.Compare(a.ShareUID, b.ShareUID))
			})
			optIU = cmpopts.IgnoreUnexported(UserShare{})
			optIF = cmpopts.IgnoreFields(UserShare{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(userShareFixtures, userShareDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("UserShare: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var cameraDBFixtures []Camera
			cameraFixtures := slices.Collect(maps.Values(CameraFixtures))
			cameraFixtures = append(cameraFixtures, Camera{ID: 1, CameraSlug: UnknownID, CameraName: "Unknown", CameraMake: MakeNone, CameraModel: ModelUnknown})
			require.NoError(t, UnscopedDb().Find(&cameraDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Camera) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Camera{})
			optIF = cmpopts.IgnoreFields(Camera{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(cameraFixtures, cameraDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Camera: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var categoryDBFixtures []Category
			categoryFixtures := slices.Collect(maps.Values(CategoryFixtures))
			require.NoError(t, UnscopedDb().Find(&categoryDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Category) int {
				return cmp.Or(cmp.Compare(a.LabelID, b.LabelID), cmp.Compare(a.CategoryID, b.CategoryID))
			})
			optIU = cmpopts.IgnoreUnexported(Category{})
			optIF = cmpopts.IgnoreFields(Category{}, "Label", "Category")
			if diff := gcmp.Diff(categoryFixtures, categoryDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Category: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var cellDBFixtures []Cell
			cellFixtures := slices.Collect(maps.Values(CellFixtures))
			cellFixtures = append(cellFixtures, Cell{ID: UnknownID, Place: &UnknownPlace, PlaceID: UnknownID, CellName: "", CellStreet: "", CellPostcode: "", CellCategory: ""})
			require.NoError(t, UnscopedDb().Find(&cellDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Cell) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Cell{})
			optIF = cmpopts.IgnoreFields(Cell{}, "UpdatedAt", "CreatedAt", "Place")
			if diff := gcmp.Diff(cellFixtures, cellDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Cell: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var countryDBFixtures []Country
			countryFixtures := slices.Collect(maps.Values(CountryFixtures))
			countryFixtures = append(countryFixtures, Country{ID: UnknownID, CountryName: pmaps.CountryNames[UnknownID], CountrySlug: UnknownID})
			require.NoError(t, UnscopedDb().Find(&countryDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Country) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Country{})
			if diff := gcmp.Diff(countryFixtures, countryDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Country: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var detailsDBFixtures []Details
			detailsFixtures := slices.Collect(maps.Values(DetailsFixtures))
			require.NoError(t, UnscopedDb().Find(&detailsDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Details) int { return cmp.Compare(a.PhotoID, b.PhotoID) })
			optIU = cmpopts.IgnoreUnexported(Details{})
			optIF = cmpopts.IgnoreFields(Details{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(detailsFixtures, detailsDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Details: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var duplicateDBFixtures []Duplicate
			duplicateFixtures := []Duplicate{} // slices.Collect(maps.Values(DuplicateFixtures))
			require.NoError(t, UnscopedDb().Find(&duplicateDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Duplicate) int {
				return cmp.Or(cmp.Compare(a.FileName, b.FileName), cmp.Compare(a.FileRoot, b.FileRoot))
			})
			optIU = cmpopts.IgnoreUnexported(Duplicate{})
			if diff := gcmp.Diff(duplicateFixtures, duplicateDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Duplicate: Fixture vs Database failed with %s", r.String())
			}

			var faceDBFixtures []Face
			faceFixtures := slices.Collect(maps.Values(FaceFixtures))
			require.NoError(t, UnscopedDb().Find(&faceDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Face) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Face{})
			optIF = cmpopts.IgnoreFields(Face{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(faceFixtures, faceDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Face: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var fileDBFixtures []File
			fileFixtures := slices.Collect(maps.Values(FileFixtures))
			require.NoError(t, UnscopedDb().Find(&fileDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b File) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(File{})
			optIF = cmpopts.IgnoreFields(File{}, "UpdatedAt", "CreatedAt", "PhotoTakenAt", "TimeIndex", "MediaID", "FileColors", "Photo", "Share", "Sync")
			if diff := gcmp.Diff(fileFixtures, fileDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("File: Fixture vs Database failed with %s", r.String())
			}
			r.root = false
			var filesNullMediaID []File
			require.NoError(t, UnscopedDb().Where("media_id is null").Find(&filesNullMediaID).Error)
			if !assert.Equal(t, 1, len(filesNullMediaID), "MediaID has been nulled on a record") {
				t.Logf("Missing MediaID discoveredin File, ignore ID:1000006: %+v", filesNullMediaID)
				failed = true
			}

			r.root = false
			var fileShareDBFixtures []FileShare
			fileShareFixtures := slices.Collect(maps.Values(FileShareFixtures))
			require.NoError(t, UnscopedDb().Find(&fileShareDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b FileShare) int {
				return cmp.Or(cmp.Compare(a.FileID, b.FileID), cmp.Compare(a.ServiceID, b.ServiceID), cmp.Compare(a.RemoteName, b.RemoteName))
			})
			optIU = cmpopts.IgnoreUnexported(FileShare{})
			optIF = cmpopts.IgnoreFields(FileShare{}, "UpdatedAt", "CreatedAt", "File", "Account")
			if diff := gcmp.Diff(fileShareFixtures, fileShareDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("FileShare: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var fileSyncDBFixtures []FileSync
			fileSyncFixtures := slices.Collect(maps.Values(FileSyncFixtures))
			require.NoError(t, UnscopedDb().Find(&fileSyncDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b FileSync) int {
				return cmp.Or(cmp.Compare(a.RemoteName, b.RemoteName), cmp.Compare(a.ServiceID, b.ServiceID))
			})
			optIU = cmpopts.IgnoreUnexported(FileSync{})
			optIF = cmpopts.IgnoreFields(FileSync{}, "UpdatedAt", "CreatedAt", "File", "Account")
			if diff := gcmp.Diff(fileSyncFixtures, fileSyncDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("FileSync: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var folderDBFixtures []Folder
			folderFixtures := slices.Collect(maps.Values(FolderFixtures))
			require.NoError(t, UnscopedDb().Find(&folderDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Folder) int { return cmp.Compare(a.FolderUID, b.FolderUID) })
			optIU = cmpopts.IgnoreUnexported(Folder{})
			optIF = cmpopts.IgnoreFields(Folder{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(folderFixtures, folderDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Folder: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var keywordDBFixtures []Keyword
			keywordFixtures := slices.Collect(maps.Values(KeywordFixtures))
			require.NoError(t, UnscopedDb().Find(&keywordDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Keyword) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Keyword{})
			if diff := gcmp.Diff(keywordFixtures, keywordDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Keyword: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var labelDBFixtures []Label
			labelFixtures := slices.Collect(maps.Values(LabelFixtures))
			require.NoError(t, UnscopedDb().Find(&labelDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Label) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Label{})
			optIF = cmpopts.IgnoreFields(Label{}, "UpdatedAt", "CreatedAt", "LabelCategories")
			if diff := gcmp.Diff(labelFixtures, labelDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Label: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var lensDBFixtures []Lens
			lensFixtures := slices.Collect(maps.Values(LensFixtures))
			lensFixtures = append(lensFixtures, Lens{ID: 1, LensSlug: UnknownID, LensName: "Unknown", LensMake: "", LensModel: "Unknown"})
			require.NoError(t, UnscopedDb().Find(&lensDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Lens) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Lens{})
			optIF = cmpopts.IgnoreFields(Lens{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(lensFixtures, lensDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Lens: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var linkDBFixtures []Link
			linkFixtures := slices.Collect(maps.Values(LinkFixtures))
			require.NoError(t, UnscopedDb().Find(&linkDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Link) int { return cmp.Compare(a.LinkUID, b.LinkUID) })
			optIU = cmpopts.IgnoreUnexported(Link{})
			optIF = cmpopts.IgnoreFields(Link{}, "ModifiedAt", "RefID")
			if diff := gcmp.Diff(linkFixtures, linkDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Link: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var markerDBFixtures []Marker
			markerFixtures := slices.Collect(maps.Values(MarkerFixtures))
			require.NoError(t, UnscopedDb().Find(&markerDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Marker) int { return cmp.Compare(a.MarkerUID, b.MarkerUID) })
			optIU = cmpopts.IgnoreUnexported(Marker{})
			optIF = cmpopts.IgnoreFields(Marker{}, "UpdatedAt", "CreatedAt")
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
			var passcodeDBFixtures []Passcode
			passcodeFixtures := slices.Collect(maps.Values(PasscodeFixtures))
			require.NoError(t, UnscopedDb().Find(&passcodeDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Passcode) int { return cmp.Or(cmp.Compare(a.UID, b.UID), cmp.Compare(a.KeyType, b.KeyType)) })
			optIU = cmpopts.IgnoreUnexported(Passcode{})
			optIF = cmpopts.IgnoreFields(Passcode{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(passcodeFixtures, passcodeDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Passcode: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var passwordDBFixtures []Password
			passwordFixtures := slices.Collect(maps.Values(PasswordFixtures))
			admin := FindUser(Admin)
			require.NotNil(t, admin)
			passwordFixtures = append(passwordFixtures, PasswordFixture{UID: admin.UserUID, Password: "photoprism"})
			require.NoError(t, UnscopedDb().Find(&passwordDBFixtures).Error)
			passwordDBMap := make(map[string]Password)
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
			var photoAlbumDBFixtures []PhotoAlbum
			photoAlbumFixtures := slices.Collect(maps.Values(PhotoAlbumFixtures))
			require.NoError(t, UnscopedDb().Find(&photoAlbumDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b PhotoAlbum) int {
				return cmp.Or(cmp.Compare(a.PhotoUID, b.PhotoUID), cmp.Compare(a.AlbumUID, b.AlbumUID))
			})
			optIU = cmpopts.IgnoreUnexported(PhotoAlbum{})
			optIF = cmpopts.IgnoreFields(PhotoAlbum{}, "UpdatedAt", "CreatedAt", "Photo", "Album")
			if diff := gcmp.Diff(photoAlbumFixtures, photoAlbumDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("PhotoAlbum: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var photoDBFixtures []Photo
			photoFixtures := slices.Collect(maps.Values(PhotoFixtures))
			require.NoError(t, UnscopedDb().Find(&photoDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Photo) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Photo{})
			optIF = cmpopts.IgnoreFields(Photo{}, "UpdatedAt", "CreatedAt", "Details", "Camera", "Cell", "Lens", "Place", "Keywords", "Albums", "Files", "Labels", "PhotoDescription", "DescriptionSrc", "TakenAt", "TakenAtLocal")
			if diff := gcmp.Diff(photoFixtures, photoDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Photo: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var photoKeywordDBFixtures []PhotoKeyword
			photoKeywordFixtures := slices.Collect(maps.Values(PhotoKeywordFixtures))
			require.NoError(t, UnscopedDb().Find(&photoKeywordDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b PhotoKeyword) int {
				return cmp.Or(cmp.Compare(a.PhotoID, b.PhotoID), cmp.Compare(a.KeywordID, b.KeywordID))
			})
			optIU = cmpopts.IgnoreUnexported(PhotoKeyword{})
			if diff := gcmp.Diff(photoKeywordFixtures, photoKeywordDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("PhotoKeyword: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var placeDBFixtures []Place
			placeFixtures := slices.Collect(maps.Values(PlaceFixtures))
			placeFixtures = append(placeFixtures, Place{ID: UnknownID, PlaceLabel: "Unknown", PlaceDistrict: "Unknown", PlaceCity: "Unknown", PlaceState: "Unknown", PlaceCountry: UnknownID, PlaceKeywords: "", PlaceFavorite: false, PhotoCount: -1})
			require.NoError(t, UnscopedDb().Find(&placeDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Place) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Place{})
			optIF = cmpopts.IgnoreFields(Place{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(placeFixtures, placeDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Place: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var reactionDBFixtures []Reaction
			reactionFixtures := slices.Collect(maps.Values(ReactionFixtures))
			require.NoError(t, UnscopedDb().Find(&reactionDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Reaction) int {
				return cmp.Or(cmp.Compare(a.UID, b.UID), cmp.Compare(a.UserUID, b.UserUID), cmp.Compare(a.Reaction, b.Reaction))
			})
			optIU = cmpopts.IgnoreUnexported(Reaction{})
			if diff := gcmp.Diff(reactionFixtures, reactionDBFixtures, optRep, optSS, optIU); diff != "" {
				failed = true
				t.Logf("Reaction: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var serviceDBFixtures []Service
			serviceFixtures := slices.Collect(maps.Values(ServiceFixtures))
			require.NoError(t, UnscopedDb().Find(&serviceDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Service) int { return cmp.Compare(a.ID, b.ID) })
			optIU = cmpopts.IgnoreUnexported(Service{})
			optIF = cmpopts.IgnoreFields(Service{}, "UpdatedAt", "CreatedAt", "SyncDate")
			if diff := gcmp.Diff(serviceFixtures, serviceDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Service: Fixture vs Database failed with %s", r.String())
			}

			r.root = false
			var subjectDBFixtures []Subject
			subjectFixtures := slices.Collect(maps.Values(SubjectFixtures))
			require.NoError(t, UnscopedDb().Find(&subjectDBFixtures).Error)
			optSS = cmpopts.SortSlices(func(a, b Subject) int { return cmp.Compare(a.SubjUID, b.SubjUID) })
			optIU = cmpopts.IgnoreUnexported(Subject{})
			optIF = cmpopts.IgnoreFields(Subject{}, "UpdatedAt", "CreatedAt")
			if diff := gcmp.Diff(subjectFixtures, subjectDBFixtures, optRep, optSS, optIU, optIF); diff != "" {
				failed = true
				t.Logf("Subject: Fixture vs Database failed with %s", r.String())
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

func (r *DiffReporter) Report2(rs gcmp.Result) {
	if sf, ok := r.currs.(gcmp.StructField); ok {
		idx := sf.Index()
		vx, vy := r.path.Last().Values()
		if idx == 0 {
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
		} else if idx < 3 {
			if rs.Equal() {
				r.firstThree = append(r.firstThree, fmt.Sprintf("\t%+v\t : %v", r.path, safeFormat(vx)))
			} else {
				r.notEqual = append(r.notEqual, fmt.Sprintf("%+v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
			}
		} else {
			if !rs.Equal() {
				vx, vy := r.path.Last().Values()
				r.notEqual = append(r.notEqual, fmt.Sprintf("%+v:\n\t-: %+v\n\t+: %+v", r.path, safeFormat(vx), safeFormat(vy)))
			}
		}
	} else {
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
