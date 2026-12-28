package form

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/form/changes"
)

// TestItemFields fails if a field of a form is missing in its map, or a map has a field that the form does not have.
func TestItemFields(t *testing.T) {
	for name, item := range map[string]struct {
		before, after any
		fields        changes.FieldMap
		changed       []string
	}{
		"Photo":   {Photo{}, Photo{PhotoTitle: "A", TitleSrc: "manual", PhotoLat: 1, CellID: "s2:1"}, PhotoFields, []string{"CellID", "Lat", "Title"}},
		"Details": {Details{}, Details{PhotoID: 1, Keywords: "a"}, DetailsFields, []string{"Keywords"}},
		"Album":   {Album{}, Album{AlbumTitle: "A", ThumbSrc: "manual"}, AlbumFields, []string{"ThumbSrc", "Title"}},
		"Label":   {Label{}, Label{LabelName: "A", Uncertainty: 1}, LabelFields, []string{"Name"}},
		"Subject": {Subject{}, Subject{SubjName: "A"}, SubjectFields, []string{"Name"}},
		"Face":    {Face{}, Face{FaceHidden: true}, FaceFields, []string{"Hidden"}},
		"Camera":  {Camera{}, Camera{CameraModel: "A"}, CameraFields, []string{"Model"}},
		"Lens":    {Lens{}, Lens{LensModel: "A"}, LensFields, []string{"Model"}},
	} {
		t.Run(name, func(t *testing.T) {
			diff, err := changes.Compare(item.before, item.after, item.fields)
			require.NoError(t, err)
			assert.Equal(t, item.changed, diff.Fields())
			assert.Empty(t, item.fields.Unknown(item.before))
		})
	}
}
