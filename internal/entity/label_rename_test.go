package entity

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// renameTestLabel stores a label with independent identity and metadata.
func renameTestLabel(t *testing.T, name string) *Label {
	t.Helper()
	label := NewLabel(name, 3)
	label.LabelDescription, label.LabelNotes = "Description control", "Notes control"
	require.NoError(t, label.Create())
	t.Cleanup(func() { UnscopedDb().Delete(&Label{}, "id = ?", label.ID) })
	var stored Label
	require.NoError(t, Db().First(&stored, label.ID).Error)
	return &stored
}

// TestLabel_Rename checks display-name updates against the global label naming rules.
func TestLabel_Rename(t *testing.T) {
	t.Run("PreserveProperties", func(t *testing.T) {
		label := renameTestLabel(t, "Original "+rnd.GenerateUID('l'))
		before := *label
		require.NoError(t, label.Rename("Renamed Label Control"))
		var stored Label
		require.NoError(t, Db().First(&stored, label.ID).Error)
		assert.Equal(t, "Renamed Label Control", stored.LabelName)
		assert.Equal(t, "renamed-label-control", stored.CustomSlug)
		before.LabelName, before.CustomSlug = stored.LabelName, stored.CustomSlug
		assert.Equal(t, before, stored)
		require.NoError(t, label.Rename("Renamed Label Control"))
	})
	t.Run("ExistingNameRefused", func(t *testing.T) {
		target := renameTestLabel(t, "Existing "+rnd.GenerateUID('l'))
		source := renameTestLabel(t, "Source "+rnd.GenerateUID('l'))
		control := renameTestLabel(t, "Control "+rnd.GenerateUID('l'))
		sourceBefore, controlBefore := *source, *control
		frm, err := form.NewLabel(control)
		require.NoError(t, err)
		frm.LabelName = strings.ToUpper(target.LabelName)
		require.ErrorIs(t, control.SaveForm(frm), ErrLabelExists)
		assert.Equal(t, controlBefore, *control)
		require.ErrorIs(t, source.Rename(target.LabelName), ErrLabelExists)
		require.ErrorIs(t, source.Rename(strings.ToLower(target.LabelName)), ErrLabelExists)
		assert.Equal(t, sourceBefore, *source)
		for _, before := range []Label{sourceBefore, controlBefore} {
			var stored Label
			require.NoError(t, Db().First(&stored, before.ID).Error)
			assert.Equal(t, before.LabelName, stored.LabelName)
			assert.Equal(t, before.CustomSlug, stored.CustomSlug)
		}
	})
	t.Run("ExistingTwinEditable", func(t *testing.T) {
		twin := renameTestLabel(t, "Twin "+rnd.GenerateUID('l'))
		label := renameTestLabel(t, "Twin Other "+rnd.GenerateUID('l'))
		require.NoError(t, UnscopedDb().Model(label).UpdateColumn("label_name", twin.LabelName).Error)
		label.LabelName = twin.LabelName
		frm, err := form.NewLabel(label)
		require.NoError(t, err)
		frm.LabelDescription = "Twin description control"
		require.NoError(t, label.SaveForm(frm))
		require.NoError(t, label.Rename(twin.LabelName))
		var stored Label
		require.NoError(t, Db().First(&stored, label.ID).Error)
		assert.Equal(t, twin.LabelName, stored.LabelName)
		assert.Equal(t, "Twin description control", stored.LabelDescription)
	})
	t.Run("LegacyNameEditable", func(t *testing.T) {
		suffix := strings.ToLower(rnd.GenerateUID('l'))
		renameTestLabel(t, "Legacy "+suffix)
		label := renameTestLabel(t, "Legacy Other "+suffix)
		require.NoError(t, UnscopedDb().Model(label).UpdateColumn("label_name", "legacy "+suffix).Error)
		label.LabelName = "legacy " + suffix
		frm, err := form.NewLabel(label)
		require.NoError(t, err)
		frm.LabelDescription = "Legacy description control"
		require.NoError(t, label.SaveForm(frm))
		var stored Label
		require.NoError(t, Db().First(&stored, label.ID).Error)
		assert.Equal(t, "Legacy description control", stored.LabelDescription)
	})
	t.Run("CaseOnly", func(t *testing.T) {
		label := renameTestLabel(t, "Case "+rnd.GenerateUID('l'))
		upper := strings.ToUpper(label.LabelName)
		require.NoError(t, label.Rename(upper))
		assert.Equal(t, upper, label.LabelName)
		frm, err := form.NewLabel(label)
		require.NoError(t, err)
		frm.LabelName = strings.ToLower(upper)
		require.NoError(t, label.SaveForm(frm))
		var stored Label
		require.NoError(t, Db().First(&stored, label.ID).Error)
		assert.Equal(t, label.LabelName, stored.LabelName)
	})
	t.Run("DeletedNameAllowed", func(t *testing.T) {
		deleted := renameTestLabel(t, "Deleted "+rnd.GenerateUID('l'))
		source := renameTestLabel(t, "Source "+rnd.GenerateUID('l'))
		require.NoError(t, deleted.Delete())
		require.NoError(t, source.Rename(deleted.LabelName))
		assert.Equal(t, deleted.LabelName, source.LabelName)
	})
	t.Run("DistinctNamesShareSlugBase", func(t *testing.T) {
		suffix := rnd.GenerateUID('l')
		target := renameTestLabel(t, "问 "+suffix)
		source := renameTestLabel(t, "Source "+suffix)
		originalSlug := source.LabelSlug
		require.NoError(t, source.Rename("吻 "+suffix))
		assert.NotEqual(t, target.CustomSlug, source.CustomSlug)
		assert.Equal(t, originalSlug, source.LabelSlug)
	})
	t.Run("MissingRow", func(t *testing.T) {
		label := renameTestLabel(t, "Missing "+rnd.GenerateUID('l'))
		before := *label
		require.NoError(t, UnscopedDb().Delete(label).Error)
		require.ErrorIs(t, label.Rename("Missing Rename"), gorm.ErrRecordNotFound)
		assert.Equal(t, before, *label)
	})
	t.Run("EmptyCanonicalSlug", func(t *testing.T) {
		label := renameTestLabel(t, "Empty "+rnd.GenerateUID('l'))
		require.NoError(t, UnscopedDb().Model(label).UpdateColumn("label_slug", "").Error)
		label.LabelSlug = ""
		require.NoError(t, label.Rename("Empty Slug Control"))
		var stored Label
		require.NoError(t, Db().First(&stored, label.ID).Error)
		assert.Equal(t, "empty-slug-control", stored.LabelSlug)
		assert.Equal(t, stored.LabelSlug, label.LabelSlug)
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		label := renameTestLabel(t, "Retry "+rnd.GenerateUID('l'))
		attempts := failFirstWrite(t, "update", label.TableName())
		require.NoError(t, label.Rename("Retry Rename Control"))
		assert.Equal(t, 2, *attempts)
		var stored Label
		require.NoError(t, Db().First(&stored, label.ID).Error)
		assert.Equal(t, "Retry Rename Control", stored.LabelName)
	})
	t.Run("WriteFailure", func(t *testing.T) {
		label := renameTestLabel(t, "Failed "+rnd.GenerateUID('l'))
		before := *label
		Db().Callback().Update().Before("gorm:begin_transaction").Register("test:rename-failure", func(tx *gorm.DB) {
			if tx.Statement.Table == (Label{}).TableName() {
				_ = tx.AddError(errors.New("rename write control"))
			}
		})
		t.Cleanup(func() { Db().Callback().Update().Remove("test:rename-failure") })
		require.ErrorContains(t, label.Rename("Failed Rename"), "rename write control")
		assert.Equal(t, before, *label)
		var stored Label
		require.NoError(t, Db().First(&stored, label.ID).Error)
		assert.Equal(t, before, stored)
	})
	t.Run("Invalid", func(t *testing.T) {
		label := renameTestLabel(t, "Invalid "+rnd.GenerateUID('l'))
		before := *label
		var missing *Label
		require.ErrorIs(t, missing.Rename("Name"), ErrInvalidName)
		require.ErrorIs(t, (&Label{}).Rename("Name"), ErrInvalidName)
		statements := countStatements(t, func() { require.ErrorIs(t, label.Rename(""), ErrInvalidName) })
		assert.Empty(t, statements)
		assert.Equal(t, before, *label)
	})
}

// TestPhoto_SaveLabels_AssignmentWrites checks that metadata maintenance keeps saved label assignments read-only.
func TestPhoto_SaveLabels_AssignmentWrites(t *testing.T) {
	WaitForAsyncJobs()
	photo := NewPhoto(false)
	require.NoError(t, photo.Save())
	label := renameTestLabel(t, "Sunflower "+rnd.GenerateUID('l'))
	link := NewPhotoLabel(photo.ID, label.ID, 0, SrcManual)
	require.NoError(t, link.Create())
	t.Cleanup(func() {
		WaitForAsyncJobs()
		UnscopedDb().Delete(&PhotoLabel{}, "photo_id = ?", photo.ID)
		UnscopedDb().Delete(&Details{}, "photo_id = ?", photo.ID)
		UnscopedDb().Delete(&photo)
	})
	photo.PreloadLabels()
	require.Len(t, photo.Labels, 1)
	var writes atomic.Int64
	Db().Callback().Update().Before("gorm:begin_transaction").Register("test:metadata-label-writes", func(tx *gorm.DB) {
		switch tx.Statement.Table {
		case (PhotoLabel{}).TableName():
			writes.Add(1)
		case (Label{}).TableName():
			if values, ok := tx.Statement.Dest.(map[string]interface{}); ok {
				if len(values) == 1 {
					if _, counts := values["photo_count"]; counts {
						return
					}
				}
			}
			writes.Add(1)
		}
	})
	t.Cleanup(func() { Db().Callback().Update().Remove("test:metadata-label-writes") })
	photo.PhotoTitle, photo.TitleSrc = "Metadata Title Control", SrcManual
	require.NoError(t, photo.SaveLabels())
	WaitForAsyncJobs()
	assert.Zero(t, writes.Load())
	require.Len(t, photo.Labels, 1)
	assert.Equal(t, label.ID, photo.Labels[0].LabelID)
	assert.Equal(t, "Metadata Title Control", photo.PhotoTitle)
	stored := FindPhoto(Photo{ID: photo.ID})
	require.NotNil(t, stored)
	assert.Equal(t, photo.PhotoTitle, stored.PhotoTitle)
}

// TestPhoto_SaveLabels_RestoreOnError keeps loaded assignments available after a metadata write failure.
func TestPhoto_SaveLabels_RestoreOnError(t *testing.T) {
	WaitForAsyncJobs()
	photo := NewPhoto(false)
	require.NoError(t, photo.Save())
	label := renameTestLabel(t, "Restore "+rnd.GenerateUID('l'))
	require.NoError(t, NewPhotoLabel(photo.ID, label.ID, 0, SrcManual).Create())
	t.Cleanup(func() {
		WaitForAsyncJobs()
		UnscopedDb().Delete(&PhotoLabel{}, "photo_id = ?", photo.ID)
		UnscopedDb().Delete(&Details{}, "photo_id = ?", photo.ID)
		UnscopedDb().Delete(&photo)
	})
	photo.PreloadLabels()
	before := photo.Labels
	Db().Callback().Update().Before("gorm:begin_transaction").Register("test:metadata-save-error", func(tx *gorm.DB) {
		if tx.Statement.Table == (Photo{}).TableName() {
			_ = tx.AddError(errors.New("metadata write control"))
		}
	})
	t.Cleanup(func() { Db().Callback().Update().Remove("test:metadata-save-error") })
	require.ErrorContains(t, photo.SaveLabels(), "metadata write control")
	assert.Equal(t, before, photo.Labels)
}

// TestLabel_RestoreOrActive checks that a deleted label gives way to an active label with the same name.
func TestLabel_RestoreOrActive(t *testing.T) {
	t.Run("Active", func(t *testing.T) {
		label := renameTestLabel(t, "Restore Active "+rnd.GenerateUID('l'))
		result, err := label.RestoreOrActive()
		require.NoError(t, err)
		assert.Same(t, label, result)
	})
	t.Run("Restore", func(t *testing.T) {
		label := renameTestLabel(t, "Restore Deleted "+rnd.GenerateUID('l'))
		require.NoError(t, label.Delete())
		found := FirstOrCreateLabel(NewLabel(label.LabelName, 0))
		require.NotNil(t, found)
		require.True(t, found.Deleted())
		result, err := found.RestoreOrActive()
		require.NoError(t, err)
		assert.Equal(t, label.ID, result.ID)
		assert.False(t, result.Deleted())
		require.NoError(t, Db().First(&Label{}, label.ID).Error)
	})
	t.Run("ActiveTwin", func(t *testing.T) {
		deleted := renameTestLabel(t, "Restore Twin "+rnd.GenerateUID('l'))
		active := renameTestLabel(t, "Restore Twin Other "+rnd.GenerateUID('l'))
		require.NoError(t, deleted.Delete())
		require.NoError(t, active.Rename(strings.ToUpper(deleted.LabelName)))
		found := FirstOrCreateLabel(NewLabel(deleted.LabelName, 0))
		require.NotNil(t, found)
		result, err := found.RestoreOrActive()
		require.NoError(t, err)
		assert.Equal(t, active.ID, result.ID)
		assert.ErrorIs(t, Db().First(&Label{}, deleted.ID).Error, gorm.ErrRecordNotFound)
	})
	t.Run("Nil", func(t *testing.T) {
		var label *Label
		result, err := label.RestoreOrActive()
		require.NoError(t, err)
		assert.Nil(t, result)
	})
}
