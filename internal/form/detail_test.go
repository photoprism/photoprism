package form

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// The detail tag of every field of the search forms. Adding a field fails these tests until the field is
// classified: tag it with detail:"full" or detail:"people" if it matches data that redacted responses leave
// out and that cannot be derived from the pictures, and list it here either way.
var searchPhotosDetail = map[string]string{
	"Query": "", "Scope": "", "Filter": "", "ID": "full", "UID": "", "Type": "", "Path": "", "Folder": "", "Name": "",
	"Filename": "", "Original": "", "Title": "", "Caption": "", "Description": "", "Hash": "", "Primary": "",
	"Stack": "", "Unstacked": "", "Stackable": "", "Photo": "", "Image": "", "Raw": "", "Media": "",
	"Animated": "", "Audio": "", "Video": "", "Live": "", "Vector": "", "Document": "", "Scan": "", "Mp": "",
	"Panorama": "", "Fisheye": "", "Portrait": "", "Landscape": "", "Square": "", "Archived": "full", "Public": "",
	"Private": "full", "Review": "full", "Error": "full", "Hidden": "full", "Favorite": "", "Unsorted": "full",
	"Near": "", "S2": "", "Olc": "", "Lat": "", "Lng": "", "Alt": "", "Dist": "", "Latlng": "", "Camera": "", "Lens": "",
	"Iso": "", "Mm": "", "F": "", "Color": "", "Codec": "", "Chroma": "", "Mono": "", "Diff": "", "Geo": "",
	"Keywords": "", "Label": "", "Category": "", "Country": "", "State": "", "City": "", "Year": "", "Month": "",
	"Day": "", "Face": "people", "Faces": "", "Person": "people", "Subject": "people", "People": "people",
	"Subjects": "people", "Album": "full", "Albums": "full", "Quality": "", "Added": "", "Updated": "", "Edited": "",
	"Taken": "", "Before": "", "After": "", "Count": "", "Offset": "", "Order": "", "Reverse": "", "Merged": "",
	"Details": "",
}
var searchPhotosGeoDetail = map[string]string{
	"Query": "", "Scope": "", "Filter": "", "ID": "full", "UID": "", "Type": "", "Path": "", "Folder": "", "Name": "",
	"Title": "", "Caption": "", "Description": "", "Added": "", "Updated": "", "Edited": "", "Taken": "", "Before": "",
	"After": "", "Favorite": "", "Unsorted": "full", "Photo": "", "Image": "", "Raw": "", "Media": "", "Animated": "",
	"Audio": "", "Video": "", "Live": "", "Vector": "", "Document": "", "Scan": "", "Mp": "", "Panorama": "",
	"Fisheye": "", "Portrait": "", "Landscape": "", "Square": "", "Archived": "full", "Public": "", "Private": "full",
	"Review": "full", "Quality": "", "Face": "people", "Faces": "", "Near": "", "S2": "", "Olc": "", "Lat": "", "Lng": "",
	"Alt": "", "Dist": "", "Latlng": "", "Camera": "", "Lens": "", "Iso": "", "Mm": "", "F": "", "Color": "",
	"Codec": "", "Chroma": "", "Mono": "", "Person": "people", "Subject": "people", "People": "people",
	"Subjects": "people", "Keywords": "", "Label": "", "Category": "", "Album": "full", "Albums": "full",
	"Country": "", "State": "", "City": "", "Year": "", "Month": "", "Day": "", "Count": "", "Offset": "",
}

// TestDetailFields checks that every field of the search forms is classified.
func TestDetailFields(t *testing.T) {
	t.Run("SearchPhotos", func(t *testing.T) {
		assert.Equal(t, searchPhotosDetail, DetailFields(reflect.TypeOf(SearchPhotos{})))
	})
	t.Run("SearchPhotosGeo", func(t *testing.T) {
		assert.Equal(t, searchPhotosGeoDetail, DetailFields(reflect.TypeOf(&SearchPhotosGeo{})))
	})
	t.Run("NotStruct", func(t *testing.T) {
		assert.Empty(t, DetailFields(reflect.TypeOf("")))
	})
}

// TestClearDetail checks that tagged fields are cleared for sessions without the named detail.
func TestClearDetail(t *testing.T) {
	type tagged struct {
		Name    string
		ID      string    `detail:"full"`
		Taken   time.Time `detail:"full"`
		Person  string    `detail:"people"`
		private string    `detail:"full"`
	}

	taken := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)
	value := func() tagged { return tagged{Name: "a", ID: "b", Taken: taken, Person: "c", private: "d"} }

	t.Run("Full", func(t *testing.T) {
		v := value()
		ClearDetail(&v, DetailFull, DetailPeople)
		assert.Equal(t, value(), v)
	})
	t.Run("NoFull", func(t *testing.T) {
		v := value()
		ClearDetail(&v, DetailPeople)
		assert.Equal(t, tagged{Name: "a", Person: "c", private: "d"}, v)
	})
	t.Run("NoPeople", func(t *testing.T) {
		v := value()
		ClearDetail(&v, DetailFull)
		assert.Equal(t, tagged{Name: "a", ID: "b", Taken: taken, private: "d"}, v)
	})
	t.Run("NotPointer", func(t *testing.T) {
		v := value()
		ClearDetail(v)
		ClearDetail(nil)
		var s *tagged
		ClearDetail(s)
		assert.Equal(t, value(), v)
	})
	t.Run("SearchPhotos", func(t *testing.T) {
		f := SearchPhotos{Query: "beach", Title: "Lake", Person: "Jane", Album: "Berlin", Private: true, Year: "2020"}
		ClearDetail(&f)
		assert.Equal(t, SearchPhotos{Query: "beach", Title: "Lake", Year: "2020"}, f)
	})
}
