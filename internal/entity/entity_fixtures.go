package entity

import (
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity/migrate"
	"github.com/photoprism/photoprism/pkg/clean"
)

// CreateDefaultFixtures inserts default fixtures for test and production.
func CreateDefaultFixtures() {
	CreateDefaultUsers()
	CreateUnknownPlace()
	CreateUnknownLocation()
	CreateUnknownCountry()
	CreateUnknownCamera()
	CreateUnknownLens()

	// Default fixtures have fixed IDs.
	if err := SyncSequences(Db()); err != nil {
		log.Warnf("migrate: %s", clean.Error(err))
	}
}

// hasDefaultFixtureTables checks if the tables that CreateDefaultFixtures reads and writes exist.
func hasDefaultFixtureTables(db *gorm.DB) bool {
	for _, name := range []string{User{}.TableName(), Place{}.TableName(), Cell{}.TableName(),
		Country{}.TableName(), Camera{}.TableName(), Lens{}.TableName()} {
		if found, err := DbHasTable(db, name); err != nil || !found {
			return false
		}
	}

	return true
}

// ResetTestFixtures recreates database tables and test fixtures.
func ResetTestFixtures() {
	start := time.Now()

	// Make sure that the migrations and versions tables are already there, as once prevents these from being handled correctly in tests.
	if !Db().Migrator().HasTable(&migrate.Migration{}) {
		Log("migrate", "create migrations table", Db().AutoMigrate(&migrate.Migration{}))
	}
	if !Db().Migrator().HasTable(&migrate.Version{}) {
		Log("migrate", "create versions table", Db().AutoMigrate(&migrate.Version{}))
	}

	if err := Entities.Migrate(Db(), migrate.Opt(true, false, nil)); err != nil {
		log.Errorf("migrate: %s [%s]", clean.Error(err), time.Since(start))
	}

	if err := Entities.WaitForMigration(Db()); err != nil {
		log.Errorf("migrate: %s [%s]", clean.Error(err), time.Since(start))
	}

	Entities.Truncate(Db())

	FlushCaches() // Have to flush the cache here or it can prevent the default fixtures from being recreated by FirstOrCreatexxxxx.

	CreateDefaultFixtures()

	CreateTestFixtures()

	if err := SyncSequences(Db()); err != nil {
		log.Errorf("migrate: %s [%s]", clean.Error(err), time.Since(start))
	}

	FlushCaches()

	File{}.RegenerateIndex()

	log.Debugf("migrate: recreated test fixtures [%s]", time.Since(start))
}

// ValidateFixtures checks that all the Fixtures are in the database, and that there are not extra records in place.
// Ensure that PHOTOPRISM_TEST_CLEANUP is set to a value in the environment for this function to be active.
// Please note that this doesn't prevent caches from causing subsequent test failures!
// It should be the 1st statement in a test declaration.  It can be added to all tests using the following perl command:
// Show all changes (for internal/entity):
// find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!ValidateFixtures)/$1\tValidateFixtures(t)\n\t/gs' {} +
// Make all changes:
// find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!ValidateFixtures)/$1\tValidateFixtures(t)\n\t/gs' {} +
//
// The following commands do the same for other packages, but, they do not add the required import:
// "github.com/photoprism/photoprism/internal/entity"
// To add the required import, run make fmt-go in the base project folder.
//
// Show all changes (for other packages than internal/entity):
// find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!entity\.ValidateFixtures)/$1\tentity\.ValidateFixtures(t)\n\t/gs' {} +
// Make all changes:
// find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!entity\.ValidateFixtures)/$1\tentity\.ValidateFixtures(t)\n\t/gs' {} +
//
// The following command will remove all the changes.  This command is recursive:
// find . -type f -name "*test.go" -exec perl -0777 -i -pe 's/\n\W(ValidateFixtures|entity\.ValidateFixtures)\(t\)\n/\n/gs' {} +
func ValidateFixtures(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		var photoLabelFixtures []PhotoLabel
		require.NoError(t, UnscopedDb().Find(&photoLabelFixtures).Error)
		var categoryFixtures []Category
		require.NoError(t, UnscopedDb().Find(&categoryFixtures).Error)

		t.Cleanup(func() {
			t.Helper()

			failed := false
			var albumDBFixtures []Album
			albumFixtures := slices.Collect(maps.Values(AlbumFixtures))
			require.NoError(t, UnscopedDb().Find(&albumDBFixtures).Error)
			assert.Equal(t, len(albumFixtures), len(albumDBFixtures), "Number of DB Albums is wrong")
			if validateFixture(t, "Album", albumFixtures, albumDBFixtures) {
				failed = true
			}

			var clientDBFixtures []Client
			clientFixtures := slices.Collect(maps.Values(ClientFixtures))
			require.NoError(t, UnscopedDb().Find(&clientDBFixtures).Error)
			assert.Equal(t, len(clientFixtures), len(clientDBFixtures), "Number of DB Clients is wrong")
			if validateFixture(t, "Client", clientFixtures, clientDBFixtures) {
				failed = true
			}

			var sessionDBFixtures []Session
			sessionFixtures := slices.Collect(maps.Values(SessionFixtures))
			require.NoError(t, UnscopedDb().Find(&sessionDBFixtures).Error)
			assert.Equal(t, len(sessionFixtures), len(sessionDBFixtures), "Number of DB Sessions is wrong")
			if validateFixture(t, "Session", sessionFixtures, sessionDBFixtures) {
				failed = true
			}

			var userDBFixtures []User
			userFixtures := slices.Collect(maps.Values(UserFixtures))
			require.NoError(t, UnscopedDb().Where("id in (1, -2, -1)").Find(&userDBFixtures).Error)
			userFixtures = append(userFixtures, userDBFixtures...)
			require.NoError(t, UnscopedDb().Find(&userDBFixtures).Error)
			assert.Equal(t, len(userFixtures), len(userDBFixtures), "Number of DB Users is wrong")
			if validateFixture(t, "User", userFixtures, userDBFixtures, "UserDetails", "UserSettings", "PreviewToken", "RefID") {
				failed = true
			}

			var userShareDBFixtures []UserShare
			userShareFixtures := slices.Collect(maps.Values(UserShareFixtures))
			require.NoError(t, UnscopedDb().Find(&userShareDBFixtures).Error)
			assert.Equal(t, len(userShareFixtures), len(userShareDBFixtures), "Number of DB UserShares is wrong")
			if validateFixture(t, "UserShare", userShareFixtures, userShareDBFixtures) {
				failed = true
			}

			var cameraDBFixtures []Camera
			cameraFixtures := slices.Collect(maps.Values(CameraFixtures))
			unknownCamera := UnknownCamera
			unknownCamera.ID = 1
			cameraFixtures = append(cameraFixtures, unknownCamera)
			require.NoError(t, UnscopedDb().Find(&cameraDBFixtures).Error)
			assert.Equal(t, len(cameraFixtures), len(cameraDBFixtures), "Number of DB Cameras is wrong")
			if validateFixture(t, "Camera", cameraFixtures, cameraDBFixtures) {
				failed = true
			}

			var countryDBFixtures []Country
			countryFixtures := slices.Collect(maps.Values(CountryFixtures))
			unknownCountry := UnknownCountry
			unknownCountry.New = false
			countryFixtures = append(countryFixtures, unknownCountry)
			require.NoError(t, UnscopedDb().Find(&countryDBFixtures).Error)
			assert.Equal(t, len(countryFixtures), len(countryDBFixtures), "Number of DB Countrys is wrong")
			if validateFixture(t, "Country", countryFixtures, countryDBFixtures) {
				failed = true
			}

			var detailsDBFixtures []Details
			detailsFixtures := slices.Collect(maps.Values(DetailsFixtures))
			require.NoError(t, UnscopedDb().Find(&detailsDBFixtures).Error)
			assert.Equal(t, len(detailsFixtures), len(detailsDBFixtures), "Number of DB Detailss is wrong")
			if validateFixture(t, "Details", detailsFixtures, detailsDBFixtures) {
				failed = true
			}

			var duplicateDBFixtures []Duplicate
			duplicateFixtures := []Duplicate{}
			require.NoError(t, UnscopedDb().Find(&duplicateDBFixtures).Error)
			assert.Equal(t, len(duplicateFixtures), len(duplicateDBFixtures), "Number of DB Duplicates is wrong")
			if validateFixture(t, "Duplicates", duplicateFixtures, duplicateDBFixtures) {
				failed = true
			}

			var faceDBFixtures []Face
			faceFixtures := slices.Collect(maps.Values(FaceFixtures))
			require.NoError(t, UnscopedDb().Find(&faceDBFixtures).Error)
			assert.Equal(t, len(faceFixtures), len(faceDBFixtures), "Number of DB Faces is wrong")
			if validateFixture(t, "Face", faceFixtures, faceDBFixtures) {
				failed = true
			}

			var fileDBFixtures []File
			fileFixtures := slices.Collect(maps.Values(FileFixtures))
			require.NoError(t, UnscopedDb().Find(&fileDBFixtures).Error)
			assert.Equal(t, len(fileFixtures), len(fileDBFixtures), "Number of DB Files is wrong")
			if validateFixture(t, "File", fileFixtures, fileDBFixtures, "Photo", "PhotoTakenAt", "TimeIndex", "MediaID", "FileColors") {
				failed = true
			}
			var filesNullMediaID []File
			require.NoError(t, UnscopedDb().Where("media_id is null").Find(&filesNullMediaID).Error)
			if !assert.Equal(t, 1, len(filesNullMediaID), "MediaID has been nulled on a record") {
				t.Logf("Missing MediaID discoveredin File, ignore ID:1000006: %+v", filesNullMediaID)
				failed = true
			}

			var fileShareDBFixtures []FileShare
			fileShareFixtures := slices.Collect(maps.Values(FileShareFixtures))
			require.NoError(t, UnscopedDb().Find(&fileShareDBFixtures).Error)
			assert.Equal(t, len(fileShareFixtures), len(fileShareDBFixtures), "Number of DB FileShares is wrong")
			if validateFixture(t, "FileShare", fileShareFixtures, fileShareDBFixtures, "Account") {
				failed = true
			}

			var fileSyncDBFixtures []FileSync
			fileSyncFixtures := slices.Collect(maps.Values(FileSyncFixtures))
			require.NoError(t, UnscopedDb().Find(&fileSyncDBFixtures).Error)
			assert.Equal(t, len(fileSyncFixtures), len(fileSyncDBFixtures), "Number of DB FileSyncs is wrong")
			if validateFixture(t, "FileSync", fileSyncFixtures, fileSyncDBFixtures, "Account", "File") {
				failed = true
			}

			var folderDBFixtures []Folder
			folderFixtures := slices.Collect(maps.Values(FolderFixtures))
			require.NoError(t, UnscopedDb().Find(&folderDBFixtures).Error)
			assert.Equal(t, len(folderFixtures), len(folderDBFixtures), "Number of DB Folders is wrong")
			if validateFixture(t, "Folder", folderFixtures, folderDBFixtures) {
				failed = true
			}

			var keywordDBFixtures []Keyword
			keywordFixtures := slices.Collect(maps.Values(KeywordFixtures))
			require.NoError(t, UnscopedDb().Find(&keywordDBFixtures).Error)
			assert.Equal(t, len(keywordFixtures), len(keywordDBFixtures), "Number of DB Keywords is wrong")
			if validateFixture(t, "Keyword", keywordFixtures, keywordDBFixtures) {
				failed = true
			}

			var labelDBFixtures []Label
			labelFixtures := slices.Collect(maps.Values(LabelFixtures))
			require.NoError(t, UnscopedDb().Find(&labelDBFixtures).Error)
			assert.Equal(t, len(labelFixtures), len(labelDBFixtures), "Number of DB Labels is wrong")
			if validateFixture(t, "Label", labelFixtures, labelDBFixtures) {
				failed = true
			}

			var lensDBFixtures []Lens
			lensFixtures := slices.Collect(maps.Values(LensFixtures))
			unknownLens := UnknownLens
			unknownLens.ID = 1
			lensFixtures = append(lensFixtures, unknownLens)
			require.NoError(t, UnscopedDb().Find(&lensDBFixtures).Error)
			assert.Equal(t, len(lensFixtures), len(lensDBFixtures), "Number of DB Lenss is wrong")
			if validateFixture(t, "Lens", lensFixtures, lensDBFixtures) {
				failed = true
			}

			var linkDBFixtures []Link
			linkFixtures := slices.Collect(maps.Values(LinkFixtures))
			require.NoError(t, UnscopedDb().Find(&linkDBFixtures).Error)
			assert.Equal(t, len(linkFixtures), len(linkDBFixtures), "Number of DB Links is wrong")
			if validateFixture(t, "Link", linkFixtures, linkDBFixtures, "RefID") {
				failed = true
			}

			var markerDBFixtures []Marker
			markerFixtures := slices.Collect(maps.Values(MarkerFixtures))
			require.NoError(t, UnscopedDb().Find(&markerDBFixtures).Error)
			assert.Equal(t, len(markerFixtures), len(markerDBFixtures), "Number of DB Markers is wrong")
			if validateFixture(t, "Marker", markerFixtures, markerDBFixtures, "FaceDist") {
				failed = true
			}

			var passcodeDBFixtures []Passcode
			passcodeFixtures := slices.Collect(maps.Values(PasscodeFixtures))
			require.NoError(t, UnscopedDb().Find(&passcodeDBFixtures).Error)
			assert.Equal(t, len(passcodeFixtures), len(passcodeDBFixtures), "Number of DB Passcodes is wrong")
			if validateFixture(t, "Passcode", passcodeFixtures, passcodeDBFixtures) {
				failed = true
			}

			var passwordDBFixtures []Password
			passwordFixtures := slices.Collect(maps.Values(PasswordFixtures))
			admin := FindUser(Admin)
			require.NotNil(t, admin)
			passwordFixtures = append(passwordFixtures, PasswordFixture{admin.UserUID, "photoprism"})
			require.NoError(t, UnscopedDb().Find(&passwordDBFixtures).Error)
			assert.Equal(t, len(passwordFixtures), len(passwordDBFixtures), "Number of DB Passwords is wrong")
			if validatePasswordFixture(t, passwordFixtures, passwordDBFixtures) {
				failed = true
			}

			var photoAlbumDBFixtures []PhotoAlbum
			photoAlbumFixtures := slices.Collect(maps.Values(PhotoAlbumFixtures))
			require.NoError(t, UnscopedDb().Find(&photoAlbumDBFixtures).Error)
			assert.Equal(t, len(photoAlbumFixtures), len(photoAlbumDBFixtures), "Number of DB PhotoAlbums is wrong")
			if validateFixture(t, "PhotoAlbum", photoAlbumFixtures, photoAlbumDBFixtures, "Photo", "Album") {
				failed = true
			}

			var photoDBFixtures []Photo
			photoFixtures := slices.Collect(maps.Values(PhotoFixtures))
			require.NoError(t, UnscopedDb().Find(&photoDBFixtures).Error)
			assert.Equal(t, len(photoFixtures), len(photoDBFixtures), "Number of DB Photos is wrong")
			if validateFixture(t, "Photo", photoFixtures, photoDBFixtures, "Details", "Camera", "Cell", "Lens", "Place", "Keywords", "Albums", "Files", "Labels", "PhotoDescription", "DescriptionSrc", "TakenAt", "TakenAtLocal") {
				failed = true
			}

			var photoKeywordDBFixtures []PhotoKeyword
			photoKeywordFixtures := slices.Collect(maps.Values(PhotoKeywordFixtures))
			require.NoError(t, UnscopedDb().Find(&photoKeywordDBFixtures).Error)
			assert.Equal(t, len(photoKeywordFixtures), len(photoKeywordDBFixtures), "Number of DB PhotoKeywords is wrong")
			if validateFixture(t, "PhotoKeyword", photoKeywordFixtures, photoKeywordDBFixtures) {
				failed = true
			}

			var cellDBFixtures []Cell
			cellFixtures := slices.Collect(maps.Values(CellFixtures))
			cellFixtures = append(cellFixtures, UnknownLocation)
			require.NoError(t, UnscopedDb().Find(&cellDBFixtures).Error)
			assert.Equal(t, len(cellFixtures), len(cellDBFixtures), "Number of DB Cells is wrong")
			if validateFixture(t, "Cell", cellFixtures, cellDBFixtures, "Place") {
				failed = true
			}

			var placeDBFixtures []Place
			placeFixtures := slices.Collect(maps.Values(PlaceFixtures))
			placeFixtures = append(placeFixtures, UnknownPlace)
			require.NoError(t, UnscopedDb().Find(&placeDBFixtures).Error)
			assert.Equal(t, len(placeFixtures), len(placeDBFixtures), "Number of DB Places is wrong")
			if validateFixture(t, "Place", placeFixtures, placeDBFixtures) {
				failed = true
			}

			var reactionDBFixtures []Reaction
			reactionFixtures := slices.Collect(maps.Values(ReactionFixtures))
			require.NoError(t, UnscopedDb().Find(&reactionDBFixtures).Error)
			assert.Equal(t, len(reactionFixtures), len(reactionDBFixtures), "Number of DB Reactions is wrong")
			if validateFixture(t, "Reaction", reactionFixtures, reactionDBFixtures) {
				failed = true
			}

			var serviceDBFixtures []Service
			serviceFixtures := slices.Collect(maps.Values(ServiceFixtures))
			require.NoError(t, UnscopedDb().Find(&serviceDBFixtures).Error)
			assert.Equal(t, len(serviceFixtures), len(serviceDBFixtures), "Number of DB Services is wrong")
			if validateFixture(t, "Service", serviceFixtures, serviceDBFixtures, "SyncDate") {
				failed = true
			}

			var subjectDBFixtures []Subject
			subjectFixtures := slices.Collect(maps.Values(SubjectFixtures))
			require.NoError(t, UnscopedDb().Find(&subjectDBFixtures).Error)
			assert.Equal(t, len(subjectFixtures), len(subjectDBFixtures), "Number of DB Subjects is wrong")
			if validateFixture(t, "Subject", subjectFixtures, subjectDBFixtures) {
				failed = true
			}

			var photoLabelDBFixtures []PhotoLabel
			require.NoError(t, UnscopedDb().Find(&photoLabelDBFixtures).Error)
			assert.Equal(t, len(photoLabelFixtures), len(photoLabelDBFixtures), "Number of DB PhotoLabels is wrong")
			if validateFixture(t, "PhotoLabel", photoLabelFixtures, photoLabelDBFixtures) {
				failed = true
			}

			var categoryDBFixtures []Category
			require.NoError(t, UnscopedDb().Find(&categoryDBFixtures).Error)
			assert.Equal(t, len(categoryFixtures), len(categoryDBFixtures), "Number of DB Categories is wrong")
			if validateFixture(t, "Category", categoryFixtures, categoryDBFixtures) {
				failed = true
			}

			if failed {
				t.Fatal()
			}
		})
	}
}

// validatePasswordFixture confirms that the data in the database for the password fixture matches the expected data
// This has to be separate as the hashes can be regenerated as different byte values, but the same underlying unhashed value
func validatePasswordFixture(t *testing.T, fixture []PasswordFixture, data []Password) (failed bool) {
	t.Helper()
	failed = false
	name := "Password"
	// Validate fixture against data
	for _, a := range fixture {
		matched := false
		for _, b := range data {
			if a.UID == b.UID && b.Valid(a.Password) {
				matched = true
				break
			}
		}
		assert.True(t, matched, "unable to match Fixture %s from (%+v)", name, a)
		if !matched {
			failed = true
		}
	}
	// Validate data against fixture
	for _, a := range data {
		matched := false
		for _, b := range fixture {
			if a.UID == b.UID && a.Valid(b.Password) {
				matched = true
				break
			}
		}
		assert.True(t, matched, "unable to match DB value %s from (%+v)", name, a)
		if !matched {
			failed = true
		}
	}
	if failed {
		t.Logf("failed was true for %s", name)
	}
	return
}

// validateFixture confirms that the data in the database for a fixture matches the expected data
func validateFixture[T any](t *testing.T, name string, fixture []T, data []T, omit ...string) (failed bool) {
	t.Helper()
	var err error
	var aV, bV Values
	failed = false
	// Validate fixture against data
	for _, a := range fixture {
		matched := false
		if aV, err = structToMap(&a, omit...); err != nil {
			require.NoError(t, err, "processing %+v", a)
		}
		for _, b := range data {
			if bV, err = structToMap(&b, omit...); err != nil {
				require.NoError(t, err, "processing %+v", b)
			}

			if maps.Equal(aV, bV) {
				matched = true
				break
			}
		}
		assert.True(t, matched, "unable to match Fixture %s from (%+v)", name, a)
		if !matched {
			failed = true
		}
	}
	// Validate data against fixture
	for _, a := range data {
		matched := false
		if aV, err = structToMap(&a, omit...); err != nil {
			require.NoError(t, err, "processing %+v", a)
		}
		for _, b := range fixture {
			if bV, err = structToMap(&b, omit...); err != nil {
				require.NoError(t, err, "processing %+v", b)
			}

			if maps.Equal(aV, bV) {
				matched = true
				break
			}
		}
		assert.True(t, matched, "unable to match DB value %s from (%+v)", name, a)
		if !matched {
			failed = true
		}
	}
	if failed {
		t.Logf("failed was true for %s", name)
	}
	return
}

// structToMap extracts struct fields into a Values map, optionally excluding selected names.
func structToMap(m any, omit ...string) (result Values, err error) {
	mustOmit := func(name string) bool {
		return slices.Contains(omit, name)
	}

	r := reflect.ValueOf(m)

	if r.Kind() != reflect.Pointer {
		return result, fmt.Errorf("model interface expected")
	}

	values := r.Elem()

	if kind := values.Kind(); kind != reflect.Struct {
		return result, fmt.Errorf("model expected")
	}

	t := values.Type()
	num := t.NumField()

	result = make(Values, num)

	// Add exported fields to result.
	for i := range num {
		field := t.Field(i)

		fieldName := field.Name

		// Skip non-exported fields, because reflect can't get at them by design.
		if !field.IsExported() {
			continue
		}

		// Skip timestamps.
		if fieldName == "" || fieldName == "UpdatedAt" || fieldName == "CreatedAt" {
			continue
		}

		v := values.Field(i)

		switch v.Kind() {
		case reflect.Slice, reflect.Chan, reflect.Func, reflect.Map, reflect.UnsafePointer:
			continue
		case reflect.Struct:
			if v.IsZero() {
				continue
			}
		}

		// Skip read-only fields.
		if !v.CanSet() {
			continue
		}

		// Skip omitted.
		if mustOmit(fieldName) {
			continue
		}

		if field.Type == reflect.TypeOf(time.Time{}) {
			if t, err := timeReflectToString(v); err == nil {
				result[fieldName] = t
				continue
			}
		}
		if v.Kind() == reflect.Pointer && v.Type().String() == "*time.Time" {
			if t, err := timeReflectToString(v.Elem()); err == nil {
				result[fieldName] = t
				continue
			}
		}

		// Add value to result.
		result[fieldName] = v.Interface()
	}

	if len(result) == 0 {
		return result, fmt.Errorf("no values")
	}

	return result, nil
}

// timeReflectToString extracts a time value from a reflected value
func timeReflectToString(v reflect.Value) (string, error) {
	// Ensure the underlying type matches time.Time or a named type based on it
	if !v.IsValid() {
		return "", fmt.Errorf("invalid reflect.Value")
	}

	// Extract the underlying interface and assert it to time.Time
	if t, ok := v.Interface().(time.Time); ok {
		// Use t.String() or t.Format("2006-01-02 15:04:05") for custom formats
		return t.Format(time.RFC3339), nil
	}

	return "", fmt.Errorf("value is not of type time.Time")
}

// cleanupTestClient removes test client records within a t.Cleanup
func cleanupTestClient(t *testing.T, client *Client) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, client.Delete())
		require.NoError(t, UnscopedDb().Delete(client).Error)
	})
}

// cleanupTestKeywordFixtures removes new records created by tests, must not be used within a t.Cleanup func
func cleanupTestKeywordFixtures(t *testing.T) {
	t.Helper()
	var kwId int
	require.NoError(t, Db().Model(&Keyword{}).Select("max(id)").Scan(&kwId).Error)

	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Where("keyword_id > ?", kwId).Delete(&PhotoKeyword{}).Error)
		require.NoError(t, UnscopedDb().Where("id > ?", kwId).Delete(&Keyword{}).Error)
		FlushKeywordCache()
	})
}

// cleanupTestLabelFixtures removes new records created by tests, must not be used within a t.Cleanup func
func cleanupTestLabelFixtures(t *testing.T) {
	t.Helper()
	var lbId int
	require.NoError(t, Db().Model(&Label{}).Select("max(id)").Scan(&lbId).Error)

	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Where("label_id > ?", lbId).Delete(&PhotoLabel{}).Error)
		require.NoError(t, UnscopedDb().Where("label_id > ?", lbId).Delete(&Category{}).Error)
		require.NoError(t, UnscopedDb().Where("id > ?", lbId).Delete(&Label{}).Error)
		FlushLabelCache()
	})
}

// cleanupTestSaveLens saves a lens and flushes the cache within a t.Cleanup func
func cleanupTestSaveLens(t *testing.T, l *Lens) {
	t.Helper()
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Save(l).Error)
		FlushLensCache()
	})
}

// cleanupTestPhotoCounts resets PhotoCount to the value in the fixtures, must not be used within a t.Cleanup func
func cleanupTestPhotoCounts(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		WaitForAsyncJobs()
		for _, fl := range LabelFixtures {
			require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = ?", fl.ID).Updates(Values{"photo_count": fl.PhotoCount}).Error)
		}
		for _, fp := range PlaceFixtures {
			require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", fp.ID).Updates(Values{"photo_count": fp.PhotoCount}).Error)
		}
		for _, fs := range SubjectFixtures {
			require.NoError(t, UnscopedDb().Model(&Subject{}).Where("subj_uid = ?", fs.SubjUID).Updates(Values{"photo_count": fs.PhotoCount, "file_count": fs.FileCount}).Error)
		}
		require.NoError(t, UnscopedDb().Model(&Label{}).Where("id = 1").Updates(Values{"photo_count": -1}).Error)
		require.NoError(t, UnscopedDb().Model(&Place{}).Where("id = ?", "zz").Updates(Values{"photo_count": -1}).Error)
	})
}
