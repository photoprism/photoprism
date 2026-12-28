package changes

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testEmbedded is embedded in testForm.
type testEmbedded struct {
	Notes string `json:"Notes"`
}

// testDetails is a nested struct of testForm.
type testDetails struct{ About string }

// testForm has fields of each kind that forms use.
type testForm struct {
	testEmbedded
	Name     string       `json:"Title,omitempty"`
	TitleSrc string       `json:"TitleSrc"`
	Lat      float64      `json:"Lat"`
	Year     int          `json:"Year"`
	Private  bool         `json:"Private"`
	TakenAt  time.Time    `json:"TakenAt"`
	EditedAt *time.Time   `json:"EditedAt"`
	Albums   []string     `json:"Albums"`
	Details  *testDetails `json:"Details"`
	Password string       `json:"-"`
	Session  string
	hidden   string
}

// testFields is the field map of testForm.
var testFields = FieldMap{
	"Notes": {}, "Title": {Src: "TitleSrc"}, "TitleSrc": {Ignore: "source"}, "Lat": {}, "Year": {}, "Private": {},
	"TakenAt": {}, "EditedAt": {}, "Albums": {}, "Details": {}, "Password": {Secret: true}, "Session": {Ignore: "test"},
}

func TestCompare(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	t.Run("Types", func(t *testing.T) {
		before := testForm{Name: "a", Lat: 53.5, Year: 2025, TakenAt: now, Albums: []string{"as6sg6bipotaajfa"}}
		after := testForm{testEmbedded: testEmbedded{Notes: "n"}, Name: "b", TitleSrc: "manual", Year: 2026, Private: true, TakenAt: now.Add(time.Hour), EditedAt: &now, Session: "x", hidden: "x"}

		c, err := Compare(before, &after, testFields)
		require.NoError(t, err)
		assert.Equal(t, Changes{
			"Notes":    {Old: "", New: "n"},
			"Title":    {Old: "a", New: "b", OldSrc: "", NewSrc: "manual"},
			"Lat":      {Old: 53.5, New: 0.0},
			"Year":     {Old: 2025, New: 2026},
			"Private":  {Old: false, New: true},
			"TakenAt":  {Old: now, New: now.Add(time.Hour)},
			"EditedAt": {Old: nil, New: now},
			"Albums":   {Old: []string{"as6sg6bipotaajfa"}, New: []string(nil)},
		}, c)
	})
	t.Run("Unchanged", func(t *testing.T) {
		same := now
		before := testForm{TakenAt: now, EditedAt: &now, Details: &testDetails{About: "a"}, Password: "a"}
		after := testForm{TakenAt: now.In(time.FixedZone("CET", 3600)), EditedAt: &same, Albums: []string{}, Details: &testDetails{About: "a"}, Password: "a"}

		c, err := Compare(before, after, testFields)
		require.NoError(t, err)
		assert.Empty(t, c)
	})
	t.Run("Nested", func(t *testing.T) {
		c, err := Compare(testForm{Details: &testDetails{}}, testForm{Details: &testDetails{About: "a"}}, testFields)
		require.NoError(t, err)
		assert.Equal(t, Changes{"Details": {Old: testDetails{}, New: testDetails{About: "a"}}}, c)
	})
	t.Run("Secret", func(t *testing.T) {
		c, err := Compare(testForm{Password: "old-secret"}, testForm{Password: "new-secret"}, testFields)
		require.NoError(t, err)
		assert.Equal(t, Changes{"Password": {Secret: true}}, c)
	})
	t.Run("SourceOnly", func(t *testing.T) {
		c, err := Compare(testForm{Name: "a", TitleSrc: "manual"}, testForm{Name: "a"}, testFields)
		require.NoError(t, err)
		assert.Equal(t, Changes{"TitleSrc": {Old: "manual", New: ""}}, c)
	})
	t.Run("LongValueIsComplete", func(t *testing.T) {
		long := strings.Repeat("x", 100000)
		c, err := Compare(testForm{}, testForm{Name: long}, testFields)
		require.NoError(t, err)
		assert.Equal(t, long, c["Title"].New)
	})
	t.Run("MissingField", func(t *testing.T) {
		c, err := Compare(testForm{Name: "a"}, testForm{Name: "b", Lat: 1}, FieldMap{"Title": {}})
		assert.ErrorContains(t, err, "field Lat of changes.testForm is not in the map")
		assert.Equal(t, []string{"Title"}, c.Fields(), "the other changes are returned")
	})
	t.Run("MissingSource", func(t *testing.T) {
		fields := FieldMap{}

		for name := range testFields {
			fields[name] = Field{}
		}

		fields["Lat"] = Field{Src: "PlaceSrc"}
		_, err := Compare(testForm{}, testForm{Lat: 1}, fields)
		assert.ErrorContains(t, err, "source PlaceSrc of field Lat does not exist")
	})
	t.Run("OtherTypes", func(t *testing.T) {
		for _, v := range []any{nil, (*testForm)(nil), "a", testDetails{}} {
			_, err := Compare(testForm{}, v, testFields)
			assert.Error(t, err)
		}
	})
}
