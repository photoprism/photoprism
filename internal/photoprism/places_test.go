package photoprism

import (
	"testing"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
)

func TestPlaces(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	testentity.CleanupTestRemoveCountries(t, "fr", "mx", "us")
	testentity.CleanupTestRemoveNewPhotoKeywordRecords(t)
	testentity.CleanupTestRemoveNewKeywordRecords(t)
	testentity.CleanupTestRemoveNewCellRecords(t)
	testentity.CleanupTestRemoveNewLabelRecords(t)
	testentity.CleanupTestRemoveNewPlaceRecords(t)
	testentity.CleanupTestRemoveNewPhotoRecords(t)
	testentity.CleanupTestRemoveNewDetailsRecords(t)
	testentity.CleanupTestRemovePhotoLabels(t, []uint{1000000, 1000000})
	testentity.CleanupTestSavePhotos(t, "Photo01", "Photo03", "Photo04", "Photo05", "Photo06", "Photo08", "Photo09", "Photo10", "Photo11", "Photo13", "Photo14", "Photo15", "Photo16", "Photo17", "Photo18", "Photo21", "Photo22", "Photo23", "Photo24", "Photo25", "Photo26", "Photo27", "photo29%", "photo%30", "&photo31", "photo&32", "photo33&", "'photo34", "photo'35", "photo36'", "*photo37", "photo*38", "photo39*", "|photo40", "photo|41", "photo42|", "43photo", "pho44to", "photo45", "\"photo46", "photo\"47", "photo48\"", " photo49", "photo 50", "photo51 ", "Photo52", "Photo53", "Photo54", "%photo28", "Photo56", "Photo57")
	testentity.CleanupTestSavePhotoLabels(t, "Photo03")
	testentity.CleanupTestSaveLabels(t, "landscape")
	testentity.CleanupTestSaveDetails(t, "non-photographic", "bridge", "1000057", "1000058")
	testentity.CleanupTestSaveCells(t, "emptyNameLongCity", "emptyNameShortCity", "veryLongLocName", "mediumLongLocName", "Germany", "California", "Neckarbrücke", "zinkwazi", "caravan park", "mexico")
	testentity.CleanupTestSavePlaces(t, "zz", "holidaypark", "mexico", "emptyNameLongCity", "emptyNameShortCity", "veryLongLocName", "mediumLongLocName", "Germany", "Mandeni", "California", "zinkwazi")
	testentity.CleanupTestSaveFiles(t, "Photo25_2.jpg")
	testentity.CleanupTestSavePhotoKeywords(t, "2", "5", "6", "8", "10", "11", "12", "13", "14", "32", "15", "31", "16", "17", "18", "19", "20", "21", "22", "29", "25", "26", "27", "28", "40", "42", "37", "23", "24", "35", "38", "9")

	w := NewPlaces(config.TestConfig())

	t.Run("Unresolved", func(t *testing.T) {
		updated, err := w.Start(false)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("updated: %#v", updated)

		affected, err := w.UpdatePhotos(false)

		if err != nil {
			t.Fatal(err)
		}

		if affected < 0 {
			t.Fatal("affected must not be negative")
		}
	})
	t.Run("Force", func(t *testing.T) {
		updated, err := w.Start(true)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("updated: %#v", updated)

		affected, err := w.UpdatePhotos(true)

		if err != nil {
			t.Fatal(err)
		}

		if affected < 0 {
			t.Fatal("affected must not be negative")
		}
	})
}
