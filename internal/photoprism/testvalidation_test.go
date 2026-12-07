package photoprism

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
)

// countFilesAndFoldersRecursive counts all files and folders, including the root.  An empty root folder has a count of 1 (itself).
func countFilesAndFoldersRecursive(root string) (int, error) {
	count := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

// logFilesInFolderRecursive reports all the files and folders found as a warning
func logFilesInFolderRecursive(root string) error {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		log.Warnf("%s %s", path, d.Type().String())
		return nil
	})
	return err
}

// testValidateFixturesAndFiles checks that all the Fixtures are in the database, and that there are not extra records in place.
// Ensure that PHOTOPRISM_TEST_CLEANUP is set to a value in the environment for this function to be active.
// Please note that this doesn't prevent caches from causing subsequent test failures!
// It should be the 1st statement in a test declaration.  It can be added to all tests using the following perl command:
// Show all changes (for internal/entity):
// find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +
// Make all changes:
// find . -maxdepth 1 -type f -name "*test.go" -exec perl -0777 -i -pe 's/(func Test[A-Za-z0-9_]*\(t \*testing.T\) \{\n)\W(?!testValidateFixturesAndFiles)/$1\ttestValidateFixturesAndFiles(t)\n\t/gs' {} +
//
// The following command will remove all the changes.  This command is recursive:
// find . -type f -name "*test.go" -exec perl -0777 -i -pe 's/\n\WtestValidateFixturesAndFiles\(t\)\n/\n/gs' {} +
func testValidateFixturesAndFiles(t *testing.T) {
	t.Helper()
	if os.Getenv("PHOTOPRISM_TEST_CLEANUP") != "" {
		// Setup storage of "fixtures" that are dynamically created
		var photoLabelFixtures []entity.PhotoLabel
		require.NoError(t, entity.UnscopedDb().Find(&photoLabelFixtures).Error)
		var categoryFixtures []entity.Category
		require.NoError(t, entity.UnscopedDb().Find(&categoryFixtures).Error)
		// Count the number of files so we can check if some have been created/removed.
		// ToDo: refactor this so it will not fail to detect cases where a file is created and another file is deleted.
		c := config.TestConfig()
		importCount, err := countFilesAndFoldersRecursive(c.ImportPath())
		require.NoError(t, err, "counting ImportPath")
		originalsCount, err := countFilesAndFoldersRecursive(c.OriginalsPath())
		require.NoError(t, err, "counting OriginalsPath")
		sidecarCount, err := countFilesAndFoldersRecursive(c.SidecarPath())
		require.NoError(t, err, "counting SidecarPath")

		t.Cleanup(func() {
			t.Helper()

			failed := false
			// Validate the files on the file system
			c := config.TestConfig()
			if count, err := countFilesAndFoldersRecursive(c.ImportPath()); err != nil {
				failed = true
				t.Log(err)
			} else {
				if !assert.Equal(t, importCount, count, "files in %s", c.ImportPath()) {
					logFilesInFolderRecursive(c.ImportPath())
				}
			}
			if count, err := countFilesAndFoldersRecursive(c.OriginalsPath()); err != nil {
				failed = true
				t.Log(err)
			} else {
				if !assert.Equal(t, originalsCount, count, "files in %s", c.OriginalsPath()) {
					logFilesInFolderRecursive(c.OriginalsPath())
				}
			}
			if count, err := countFilesAndFoldersRecursive(c.SidecarPath()); err != nil {
				failed = true
				t.Log(err)
			} else {
				if !assert.Equal(t, sidecarCount, count, "files in %s", c.SidecarPath()) {
					logFilesInFolderRecursive(c.SidecarPath())
				}
			}

			// Validate the fixtures in the database
			var albumDBFixtures []entity.Album
			albumFixtures := slices.Collect(maps.Values(entity.AlbumFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&albumDBFixtures).Error)
			assert.Equal(t, len(albumFixtures), len(albumDBFixtures), "Number of DB Albums is wrong")
			if validateFixture(t, "Album", albumFixtures, albumDBFixtures) {
				failed = true
			}

			var clientDBFixtures []entity.Client
			clientFixtures := slices.Collect(maps.Values(entity.ClientFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&clientDBFixtures).Error)
			assert.Equal(t, len(clientFixtures), len(clientDBFixtures), "Number of DB Clients is wrong")
			if validateFixture(t, "Client", clientFixtures, clientDBFixtures) {
				failed = true
			}

			var sessionDBFixtures []entity.Session
			sessionFixtures := slices.Collect(maps.Values(entity.SessionFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&sessionDBFixtures).Error)
			assert.Equal(t, len(sessionFixtures), len(sessionDBFixtures), "Number of DB Sessions is wrong")
			if validateFixture(t, "Session", sessionFixtures, sessionDBFixtures) {
				failed = true
			}

			var userDBFixtures []entity.User
			userFixtures := slices.Collect(maps.Values(entity.UserFixtures))
			require.NoError(t, entity.UnscopedDb().Where("id in (1, -2, -1)").Find(&userDBFixtures).Error)
			userFixtures = append(userFixtures, userDBFixtures...)
			require.NoError(t, entity.UnscopedDb().Find(&userDBFixtures).Error)
			assert.Equal(t, len(userFixtures), len(userDBFixtures), "Number of DB Users is wrong")
			if validateFixture(t, "User", userFixtures, userDBFixtures, "UserDetails", "UserSettings", "PreviewToken", "RefID") {
				failed = true
			}

			var userShareDBFixtures []entity.UserShare
			userShareFixtures := slices.Collect(maps.Values(entity.UserShareFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&userShareDBFixtures).Error)
			assert.Equal(t, len(userShareFixtures), len(userShareDBFixtures), "Number of DB UserShares is wrong")
			if validateFixture(t, "UserShare", userShareFixtures, userShareDBFixtures) {
				failed = true
			}

			var cameraDBFixtures []entity.Camera
			cameraFixtures := slices.Collect(maps.Values(entity.CameraFixtures))
			unknownCamera := entity.UnknownCamera
			unknownCamera.ID = 1
			cameraFixtures = append(cameraFixtures, unknownCamera)
			require.NoError(t, entity.UnscopedDb().Find(&cameraDBFixtures).Error)
			assert.Equal(t, len(cameraFixtures), len(cameraDBFixtures), "Number of DB Cameras is wrong")
			if validateFixture(t, "Camera", cameraFixtures, cameraDBFixtures) {
				failed = true
			}

			var countryDBFixtures []entity.Country
			countryFixtures := slices.Collect(maps.Values(entity.CountryFixtures))
			unknownCountry := entity.UnknownCountry
			unknownCountry.New = false
			countryFixtures = append(countryFixtures, unknownCountry)
			require.NoError(t, entity.UnscopedDb().Find(&countryDBFixtures).Error)
			assert.Equal(t, len(countryFixtures), len(countryDBFixtures), "Number of DB Countrys is wrong")
			if validateFixture(t, "Country", countryFixtures, countryDBFixtures) {
				failed = true
			}

			var detailsDBFixtures []entity.Details
			detailsFixtures := slices.Collect(maps.Values(entity.DetailsFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&detailsDBFixtures).Error)
			assert.Equal(t, len(detailsFixtures), len(detailsDBFixtures), "Number of DB Detailss is wrong")
			if validateFixture(t, "Details", detailsFixtures, detailsDBFixtures) {
				failed = true
			}

			var duplicateDBFixtures []entity.Duplicate
			duplicateFixtures := []entity.Duplicate{}
			require.NoError(t, entity.UnscopedDb().Find(&duplicateDBFixtures).Error)
			assert.Equal(t, len(duplicateFixtures), len(duplicateDBFixtures), "Number of DB Duplicates is wrong")
			if validateFixture(t, "Duplicates", duplicateFixtures, duplicateDBFixtures) {
				failed = true
			}

			var faceDBFixtures []entity.Face
			faceFixtures := slices.Collect(maps.Values(entity.FaceFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&faceDBFixtures).Error)
			assert.Equal(t, len(faceFixtures), len(faceDBFixtures), "Number of DB Faces is wrong")
			if validateFixture(t, "Face", faceFixtures, faceDBFixtures) {
				failed = true
			}

			var fileDBFixtures []entity.File
			fileFixtures := slices.Collect(maps.Values(entity.FileFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&fileDBFixtures).Error)
			assert.Equal(t, len(fileFixtures), len(fileDBFixtures), "Number of DB Files is wrong")
			if validateFixture(t, "File", fileFixtures, fileDBFixtures, "Photo", "PhotoTakenAt", "TimeIndex", "MediaID", "FileColors") {
				failed = true
			}
			var filesNullMediaID []entity.File
			require.NoError(t, entity.UnscopedDb().Where("media_id is null").Find(&filesNullMediaID).Error)
			if !assert.Equal(t, 1, len(filesNullMediaID), "MediaID has been nulled on a record") {
				t.Logf("Missing MediaID discoveredin File, ignore ID:1000006: %+v", filesNullMediaID)
				failed = true
			}

			var fileShareDBFixtures []entity.FileShare
			fileShareFixtures := slices.Collect(maps.Values(entity.FileShareFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&fileShareDBFixtures).Error)
			assert.Equal(t, len(fileShareFixtures), len(fileShareDBFixtures), "Number of DB FileShares is wrong")
			if validateFixture(t, "FileShare", fileShareFixtures, fileShareDBFixtures, "Account") {
				failed = true
			}

			var fileSyncDBFixtures []entity.FileSync
			fileSyncFixtures := slices.Collect(maps.Values(entity.FileSyncFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&fileSyncDBFixtures).Error)
			assert.Equal(t, len(fileSyncFixtures), len(fileSyncDBFixtures), "Number of DB FileSyncs is wrong")
			if validateFixture(t, "FileSync", fileSyncFixtures, fileSyncDBFixtures, "Account", "File") {
				failed = true
			}

			var folderDBFixtures []entity.Folder
			folderFixtures := slices.Collect(maps.Values(entity.FolderFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&folderDBFixtures).Error)
			assert.Equal(t, len(folderFixtures), len(folderDBFixtures), "Number of DB Folders is wrong")
			if validateFixture(t, "Folder", folderFixtures, folderDBFixtures) {
				failed = true
			}

			var keywordDBFixtures []entity.Keyword
			keywordFixtures := slices.Collect(maps.Values(entity.KeywordFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&keywordDBFixtures).Error)
			assert.Equal(t, len(keywordFixtures), len(keywordDBFixtures), "Number of DB Keywords is wrong")
			if validateFixture(t, "Keyword", keywordFixtures, keywordDBFixtures) {
				failed = true
			}

			var labelDBFixtures []entity.Label
			labelFixtures := slices.Collect(maps.Values(entity.LabelFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&labelDBFixtures).Error)
			assert.Equal(t, len(labelFixtures), len(labelDBFixtures), "Number of DB Labels is wrong")
			if validateFixture(t, "Label", labelFixtures, labelDBFixtures) {
				failed = true
			}

			var lensDBFixtures []entity.Lens
			lensFixtures := slices.Collect(maps.Values(entity.LensFixtures))
			unknownLens := entity.UnknownLens
			unknownLens.ID = 1
			lensFixtures = append(lensFixtures, unknownLens)
			require.NoError(t, entity.UnscopedDb().Find(&lensDBFixtures).Error)
			assert.Equal(t, len(lensFixtures), len(lensDBFixtures), "Number of DB Lenss is wrong")
			if validateFixture(t, "Lens", lensFixtures, lensDBFixtures) {
				failed = true
			}

			var linkDBFixtures []entity.Link
			linkFixtures := slices.Collect(maps.Values(entity.LinkFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&linkDBFixtures).Error)
			assert.Equal(t, len(linkFixtures), len(linkDBFixtures), "Number of DB Links is wrong")
			if validateFixture(t, "Link", linkFixtures, linkDBFixtures, "RefID") {
				failed = true
			}

			var markerDBFixtures []entity.Marker
			markerFixtures := slices.Collect(maps.Values(entity.MarkerFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&markerDBFixtures).Error)
			assert.Equal(t, len(markerFixtures), len(markerDBFixtures), "Number of DB Markers is wrong")
			if validateFixture(t, "Marker", markerFixtures, markerDBFixtures, "FaceDist") {
				failed = true
			}

			var passcodeDBFixtures []entity.Passcode
			passcodeFixtures := slices.Collect(maps.Values(entity.PasscodeFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&passcodeDBFixtures).Error)
			assert.Equal(t, len(passcodeFixtures), len(passcodeDBFixtures), "Number of DB Passcodes is wrong")
			if validateFixture(t, "Passcode", passcodeFixtures, passcodeDBFixtures) {
				failed = true
			}

			var passwordDBFixtures []entity.Password
			passwordFixtures := slices.Collect(maps.Values(entity.PasswordFixtures))
			admin := entity.FindUser(entity.Admin)
			require.NotNil(t, admin)
			passwordFixtures = append(passwordFixtures, entity.PasswordFixture{UID: admin.UserUID, Password: "photoprism"})
			require.NoError(t, entity.UnscopedDb().Find(&passwordDBFixtures).Error)
			assert.Equal(t, len(passwordFixtures), len(passwordDBFixtures), "Number of DB Passwords is wrong")
			if validatePasswordFixture(t, passwordFixtures, passwordDBFixtures) {
				failed = true
			}

			var photoAlbumDBFixtures []entity.PhotoAlbum
			photoAlbumFixtures := slices.Collect(maps.Values(entity.PhotoAlbumFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&photoAlbumDBFixtures).Error)
			assert.Equal(t, len(photoAlbumFixtures), len(photoAlbumDBFixtures), "Number of DB PhotoAlbums is wrong")
			if validateFixture(t, "PhotoAlbum", photoAlbumFixtures, photoAlbumDBFixtures, "Photo", "Album") {
				failed = true
			}

			var photoDBFixtures []entity.Photo
			photoFixtures := slices.Collect(maps.Values(entity.PhotoFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&photoDBFixtures).Error)
			assert.Equal(t, len(photoFixtures), len(photoDBFixtures), "Number of DB Photos is wrong")
			if validateFixture(t, "Photo", photoFixtures, photoDBFixtures, "Details", "Camera", "Cell", "Lens", "Place", "Keywords", "Albums", "Files", "Labels", "PhotoDescription", "DescriptionSrc", "TakenAt", "TakenAtLocal") {
				failed = true
			}

			var photoKeywordDBFixtures []entity.PhotoKeyword
			photoKeywordFixtures := slices.Collect(maps.Values(entity.PhotoKeywordFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&photoKeywordDBFixtures).Error)
			assert.Equal(t, len(photoKeywordFixtures), len(photoKeywordDBFixtures), "Number of DB PhotoKeywords is wrong")
			if validateFixture(t, "PhotoKeyword", photoKeywordFixtures, photoKeywordDBFixtures) {
				failed = true
			}

			var cellDBFixtures []entity.Cell
			cellFixtures := slices.Collect(maps.Values(entity.CellFixtures))
			cellFixtures = append(cellFixtures, entity.UnknownLocation)
			require.NoError(t, entity.UnscopedDb().Find(&cellDBFixtures).Error)
			assert.Equal(t, len(cellFixtures), len(cellDBFixtures), "Number of DB Cells is wrong")
			if validateFixture(t, "Cell", cellFixtures, cellDBFixtures, "Place") {
				failed = true
			}

			var placeDBFixtures []entity.Place
			placeFixtures := slices.Collect(maps.Values(entity.PlaceFixtures))
			placeFixtures = append(placeFixtures, entity.UnknownPlace)
			require.NoError(t, entity.UnscopedDb().Find(&placeDBFixtures).Error)
			assert.Equal(t, len(placeFixtures), len(placeDBFixtures), "Number of DB Places is wrong")
			if validateFixture(t, "Place", placeFixtures, placeDBFixtures) {
				failed = true
			}

			var reactionDBFixtures []entity.Reaction
			reactionFixtures := slices.Collect(maps.Values(entity.ReactionFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&reactionDBFixtures).Error)
			assert.Equal(t, len(reactionFixtures), len(reactionDBFixtures), "Number of DB Reactions is wrong")
			if validateFixture(t, "Reaction", reactionFixtures, reactionDBFixtures) {
				failed = true
			}

			var serviceDBFixtures []entity.Service
			serviceFixtures := slices.Collect(maps.Values(entity.ServiceFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&serviceDBFixtures).Error)
			assert.Equal(t, len(serviceFixtures), len(serviceDBFixtures), "Number of DB Services is wrong")
			if validateFixture(t, "Service", serviceFixtures, serviceDBFixtures, "SyncDate") {
				failed = true
			}

			var subjectDBFixtures []entity.Subject
			subjectFixtures := slices.Collect(maps.Values(entity.SubjectFixtures))
			require.NoError(t, entity.UnscopedDb().Find(&subjectDBFixtures).Error)
			assert.Equal(t, len(subjectFixtures), len(subjectDBFixtures), "Number of DB Subjects is wrong")
			if validateFixture(t, "Subject", subjectFixtures, subjectDBFixtures) {
				failed = true
			}

			var photoLabelDBFixtures []entity.PhotoLabel
			require.NoError(t, entity.UnscopedDb().Find(&photoLabelDBFixtures).Error)
			assert.Equal(t, len(photoLabelFixtures), len(photoLabelDBFixtures), "Number of DB PhotoLabels is wrong")
			if validateFixture(t, "PhotoLabel", photoLabelFixtures, photoLabelDBFixtures) {
				failed = true
			}

			var categoryDBFixtures []entity.Category
			require.NoError(t, entity.UnscopedDb().Find(&categoryDBFixtures).Error)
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
func validatePasswordFixture(t *testing.T, fixture []entity.PasswordFixture, data []entity.Password) (failed bool) {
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
	var aV, bV entity.Values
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
func structToMap(m any, omit ...string) (result entity.Values, err error) {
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

	result = make(entity.Values, num)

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
