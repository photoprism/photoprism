package entity

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/rnd"

	"github.com/photoprism/photoprism/internal/form"
)

// cleanupRefreshSubjects saves the listed Subject fixtures
func cleanupRefreshSubjects(t *testing.T, subjects ...string) {
	t.Cleanup(func() {
		for _, sf := range subjects {
			require.NoError(t, UnscopedDb().Save(SubjectFixtures.Pointer(sf)).Error)
		}
	})
}

func TestSubject_TableName(t *testing.T) {
	m := &Subject{}
	assert.Contains(t, m.TableName(), "subjects")
}

func TestNewSubject(t *testing.T) {
	t.Run("JensMander", func(t *testing.T) {
		m := NewSubject("Jens Mander", SubjPerson, SrcAuto)
		assert.Equal(t, "Jens Mander", m.SubjName)
		assert.Equal(t, "jens-mander", m.SubjSlug)
		assert.Equal(t, "person", m.SubjType)
	})
	t.Run("SubjectTypeEmpty", func(t *testing.T) {
		m := NewSubject("Anna Mander", "", SrcAuto)
		assert.Equal(t, "Anna Mander", m.SubjName)
		assert.Equal(t, "anna-mander", m.SubjSlug)
		assert.Equal(t, "person", m.SubjType)
	})
	t.Run("SubjectNameEmpty", func(t *testing.T) {
		m := NewSubject("", "", SrcAuto)
		assert.Nil(t, m)
	})
}

func TestSubject_SetName(t *testing.T) {
	t.Run("Ok", func(t *testing.T) {
		m := NewSubject("Jens Mander", SubjPerson, SrcAuto)

		assert.Equal(t, "Jens Mander", m.SubjName)
		assert.Equal(t, "jens-mander", m.SubjSlug)

		if err := m.SetName("Foo McBar"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Foo McBar", m.SubjName)
		assert.Equal(t, "foo-mcbar", m.SubjSlug)
	})
	t.Run("Empty", func(t *testing.T) {
		m := NewSubject("Jens Mander", SubjPerson, SrcAuto)

		assert.Equal(t, "Jens Mander", m.SubjName)
		assert.Equal(t, "jens-mander", m.SubjSlug)

		err := m.SetName("")

		if err == nil {
			t.Fatal(err)
		}

		assert.Equal(t, "name must not be empty", err.Error())
		assert.Equal(t, "Jens Mander", m.SubjName)
	})
	t.Run("NoChange", func(t *testing.T) {
		m := NewSubject("Anna Mander", SubjPerson, SrcAuto)

		assert.Equal(t, "Anna Mander", m.SubjName)

		if err := m.SetName("Anna Mander"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Anna Mander", m.SubjName)
	})
}

func TestFirstOrCreatePerson(t *testing.T) {
	t.Run("NotYetExistingPerson", func(t *testing.T) {
		m := NewSubject("Create Me", SubjPerson, SrcAuto)
		result := FirstOrCreateSubject(m)
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		if result == nil {
			t.Fatal("result must not be nil")
		}

		assert.Equal(t, "Create Me", m.SubjName)
		assert.Equal(t, "create-me", m.SubjSlug)
	})
	t.Run("ExistingPerson", func(t *testing.T) {
		m := SubjectFixtures.Pointer("john-doe")
		result := FirstOrCreateSubject(m)

		if result == nil {
			t.Fatal("result must not be nil")
		}

		assert.Equal(t, "John Doe", m.SubjName)
		assert.Equal(t, "john-doe", m.SubjSlug)
		assert.Equal(t, "Short Note", m.SubjNotes)
	})
}

func TestSubject_Save(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := NewSubject("Save Me", SubjPerson, SrcAuto)
		initialDate := m.UpdatedAt
		err := m.Save()

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		afterDate := m.UpdatedAt

		assert.True(t, afterDate.After(initialDate))

	})
}

func TestSubject_Delete(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := NewSubject("Jens Mander", SubjPerson, SrcAuto)
		err := m.Save()
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, m.Deleted())
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })

		var subj Subjects

		if err := Db().Where("subj_name = ?", m.SubjName).Find(&subj).Error; err != nil {
			t.Fatal(err)
		}

		assert.Len(t, subj, 1)

		err = m.Delete()
		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, m.Deleted(), "in-memory record is marked as deleted")

		if err := Db().Where("subj_name = ?", m.SubjName).Find(&subj).Error; err != nil {
			t.Fatal(err)
		}

		assert.Len(t, subj, 0)
	})
	t.Run("MarksRecord", func(t *testing.T) {
		m := NewSubject("Delete Marks Gus", SubjPerson, SrcManual)
		require.NoError(t, m.Create())
		t.Cleanup(func() { UnscopedDb().Delete(m) })
		require.NoError(t, m.Delete())
		assert.True(t, m.Deleted())

		// The same record restores the row, and deletes it permanently after another deletion.
		var live, stored int64
		require.NoError(t, m.Restore())
		assert.False(t, m.Deleted())
		require.NoError(t, Db().Model(&Subject{}).Where("subj_uid = ?", m.SubjUID).Count(&live).Error)
		assert.EqualValues(t, 1, live)
		require.NoError(t, m.Delete())
		require.NoError(t, m.DeletePermanently())
		require.NoError(t, UnscopedDb().Model(&Subject{}).Where("subj_uid = ?", m.SubjUID).Count(&stored).Error)
		assert.Zero(t, stored)
	})
	t.Run("AlreadyDeleted", func(t *testing.T) {
		m := NewSubject("Jens Doe", SubjPerson, SrcAuto)

		err := m.Save()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		assert.False(t, m.Deleted())

		time := Now()
		m.DeletedAt = DeletedAtTime(time)

		assert.True(t, m.Deleted())

		assert.Nil(t, m.Delete())
	})
}

func TestSubject_Restore(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		var deleteTime = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

		m := &Subject{DeletedAt: DeletedAtTime(deleteTime), SubjType: SubjPerson, SubjName: "ToBeRestored"}
		err := m.Save()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		assert.True(t, m.Deleted())

		err = m.Restore()
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, m.Deleted())
	})
	t.Run("SubjectNotDeleted", func(t *testing.T) {
		m := &Subject{SubjType: SubjPerson, SubjName: "NotDeleted1234"}
		err := m.Restore()
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, m.Deleted())
	})
}

func TestFindSubject(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := NewSubject("Find Me", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })

		if s := FindSubject(m.SubjName); s != nil {
			t.Fatal("result must be nil")
		}

		if s := FindSubject(m.SubjUID); s != nil {
			assert.Equal(t, "Find Me", s.SubjName)
		} else {
			t.Fatal("result must not be nil")
		}
	})
	t.Run("Nil", func(t *testing.T) {
		r := FindSubject("XXX")
		assert.Nil(t, r)
	})
	t.Run("EmptyUid", func(t *testing.T) {
		r := FindSubject("")
		assert.Nil(t, r)
	})
}

func TestFindSubjectByName(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		r := FindSubjectByName("John Doe", false)
		assert.Equal(t, "John Doe", r.SubjName)
	})
	t.Run("NameEmpty", func(t *testing.T) {
		assert.Nil(t, FindSubjectByName("", false))
	})
	t.Run("RestoreDeleted", func(t *testing.T) {
		m := NewSubject("Jim Doe", SubjPerson, SrcAuto)

		time := Now()
		m.DeletedAt = DeletedAtTime(time)

		err := m.Save()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		assert.True(t, m.Deleted())

		r := FindSubjectByName("Jim Doe", false)
		assert.Equal(t, "Jim Doe", r.SubjName)
		assert.True(t, r.Deleted())

		r = FindSubjectByName("Jim Doe", true)
		assert.Equal(t, "Jim Doe", r.SubjName)
		assert.False(t, r.Deleted())
	})
}

func TestSubject_Links(t *testing.T) {
	t.Run("NoResult", func(t *testing.T) {
		m := SubjectFixtures.Pointer("john-doe")
		links := m.Links()
		assert.Empty(t, links)
	})
}

func TestSubject_String(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		var m *Subject
		assert.Equal(t, "Subject<nil>", m.String())
		//nolint:staticcheck // the point is that fmt reaches String(), which calling it cannot show.
		assert.Equal(t, "Subject<nil>", fmt.Sprintf("%s", m))
	})
	t.Run("New", func(t *testing.T) {
		m := &Subject{}
		assert.Equal(t, "*Subject", m.String())
		//nolint:staticcheck // the point is that fmt reaches String(), which calling it cannot show.
		assert.Equal(t, "*Subject", fmt.Sprintf("%s", m))
	})
	t.Run("JohnDoe", func(t *testing.T) {
		m := SubjectFixtures.Pointer("john-doe")
		assert.Equal(t, "John Doe", m.String())
	})
}

func TestSubject_Update(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := NewSubject("Update Me", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		if err := m.Update("SubjName", "Updated Name"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "Updated Name", m.SubjName)
		}
	})

}

// TODO fails on mariadb
func TestSubject_Updates(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := NewSubject("Update Me", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		if err := m.Updates(Subject{SubjName: "UpdatedName", SubjType: "newtype"}); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "UpdatedName", m.SubjName)
			assert.Equal(t, "newtype", m.SubjType)
		}
	})

}

func TestSubject_Visible(t *testing.T) {
	t.Run("Hidden", func(t *testing.T) {
		subj := NewSubject("Jens Mander", SubjPerson, SrcManual)
		assert.True(t, subj.Visible())
		subj.SubjHidden = true
		assert.False(t, subj.Visible())
	})
	t.Run("Private", func(t *testing.T) {
		subj := NewSubject("Jens Mander", SubjPerson, SrcManual)
		assert.True(t, subj.Visible())
		subj.SubjPrivate = true
		assert.False(t, subj.Visible())
	})
	t.Run("Excluded", func(t *testing.T) {
		subj := NewSubject("Jens Mander", SubjPerson, SrcManual)
		assert.True(t, subj.Visible())
		subj.SubjExcluded = true
		assert.False(t, subj.Visible())
	})
}

func TestSubject_SaveForm(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		subj := NewSubject("Save Form Test", SubjPerson, SrcManual)

		assert.Equal(t, "Save Form Test", subj.SubjName)
		assert.Equal(t, "save-form-test", subj.SubjSlug)
		assert.Equal(t, false, subj.SubjHidden)
		assert.Equal(t, true, subj.IsPerson())

		if err := subj.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(subj).Error) })
		subjForm, err := form.NewSubject(subj)

		if err != nil {
			t.Fatal(err)
		}

		subjForm.SubjName = "Bill Gates III"
		subjForm.SubjHidden = true
		subjForm.SubjFavorite = true

		t.Logf("Subject Form: %#v", subjForm)

		if changed, err := subj.SaveForm(subjForm); err != nil {
			t.Fatal(err)
		} else if !changed {
			t.Fatal("subject must be changed")
		}

		assert.Equal(t, "Bill Gates III", subj.SubjName)
		assert.Equal(t, "bill-gates-iii", subj.SubjSlug)
		assert.Equal(t, true, subj.SubjHidden)
		assert.Equal(t, true, subj.SubjFavorite)
		assert.Equal(t, true, subj.IsPerson())

		if err := subj.Delete(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("NoUid", func(t *testing.T) {
		subj := NewSubject("No Uid", SubjPerson, SrcManual)

		assert.Equal(t, true, subj.IsPerson())

		if err := subj.Create(); err != nil {
			t.Fatal(err)
		}
		suid := subj.SubjUID
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(&Subject{}, "subj_uid = ?", suid).Error) })

		subjForm, err := form.NewSubject(subj)

		if err != nil {
			t.Fatal(err)
		}

		subj.SubjUID = ""

		changed, err := subj.SaveForm(subjForm)

		assert.Contains(t, err.Error(), "no uid")
		assert.False(t, changed)
	})
	t.Run("ManualThumb", func(t *testing.T) {
		subj := NewSubject("Cover Person", SubjPerson, SrcAuto)
		subj.SubjFavorite = true
		if err := subj.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(subj).Error) })
		subjForm, err := form.NewSubject(subj)
		if err != nil {
			t.Fatal(err)
		}

		hash := FileFixtures.Get("exampleFileName.jpg").FileHash + "-0910162fd2fd"
		subjForm.Thumb = hash
		subjForm.ThumbSrc = "manual"

		changed, err := subj.SaveForm(subjForm)
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, changed)
		assert.Equal(t, hash, subj.Thumb)
		assert.Equal(t, SrcManual, subj.ThumbSrc)

		if err := subj.Delete(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("DefaultThumbSrc", func(t *testing.T) {
		subj := NewSubject("Auto Src", SubjPerson, SrcAuto)
		if err := subj.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(subj).Error) })
		subjForm, err := form.NewSubject(subj)
		if err != nil {
			t.Fatal(err)
		}

		subjForm.Thumb = "6f6cbaa6ae8ead9da7ee99ab66aca1ae7eed8d5c"
		subjForm.ThumbSrc = ""

		changed, err := subj.SaveForm(subjForm)

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid thumb")
		assert.False(t, changed)
		assert.Equal(t, "", subj.Thumb)
		assert.Equal(t, "", subj.ThumbSrc)

		if err := subj.Delete(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("InvalidThumbSrc", func(t *testing.T) {
		subj := NewSubject("Invalid Src", SubjPerson, SrcAuto)
		if err := subj.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(subj).Error) })
		subjForm, err := form.NewSubject(subj)
		if err != nil {
			t.Fatal(err)
		}

		subjForm.Thumb = "6f6cbaa6ae8ead9da7ee99ab66aca1ae7eed8d5c-0910162fd2fd"
		subjForm.ThumbSrc = "invalid-src"

		_, err = subj.SaveForm(subjForm)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid thumb source")

		if err := subj.Delete(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSubject_UpdateName(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := NewSubject("Test Person", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		assert.Equal(t, "Test Person", m.SubjName)
		assert.Equal(t, "test-person", m.SubjSlug)

		if s, err := m.UpdateName("New New"); err != nil {
			t.Fatal(err)
		} else if s == nil {
			t.Fatal("subject is nil")
		} else {
			assert.Equal(t, "New New", m.SubjName)
			assert.Equal(t, "new-new", m.SubjSlug)
			assert.Equal(t, "New New", s.SubjName)
			assert.Equal(t, "new-new", s.SubjSlug)
		}
	})
	t.Run("PublishesUidOnlyUpdatedEvents", func(t *testing.T) {
		m := NewSubject("Uid Only Person", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		sub := event.Subscribe("subjects.updated", "people.updated")
		t.Cleanup(func() { event.Unsubscribe(sub) })

		if _, err := m.UpdateName("Uid Only Renamed"); err != nil {
			t.Fatal(err)
		}

		// A rename publishes one subjects.updated and one people.updated event,
		// both carrying only the subject UID.
		for _, expected := range []string{"subjects.updated", "people.updated"} {
			select {
			case msg := <-sub.Receiver:
				assert.Equal(t, expected, msg.Name)
				uids, ok := msg.Fields["entities"].([]string)
				assert.True(t, ok, "entities payload should be []string, got %T", msg.Fields["entities"])
				assert.Equal(t, []string{m.SubjUID}, uids)
			case <-time.After(2 * time.Second):
				t.Fatalf("expected one %s event", expected)
			}
		}
	})
	t.Run("SubjNameEmpty", func(t *testing.T) {
		m := NewSubject("Empty", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		m.SubjName = ""

		assert.Equal(t, "", m.SubjName)

		s, err := m.UpdateName("hans")
		assert.Equal(t, "", s.SubjName)
		assert.Error(t, err)
	})
	t.Run("SubjUidEmpty", func(t *testing.T) {
		m := NewSubject("Janet", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		suid := m.SubjUID
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(&Subject{}, "subj_uid = ?", suid).Error) })
		m.SubjUID = ""

		assert.Equal(t, "", m.SubjUID)

		s, err := m.UpdateName("hans")
		assert.Equal(t, "", s.SubjUID)
		assert.Error(t, err)
	})
	t.Run("EmptyName", func(t *testing.T) {
		m := NewSubject("Test Person2", SubjPerson, SrcAuto)

		if err := m.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(m).Error) })
		assert.Equal(t, "Test Person2", m.SubjName)
		assert.Equal(t, "test-person2", m.SubjSlug)

		if s, err := m.UpdateName(""); err == nil {
			t.Error("error expected")
		} else if s == nil {
			t.Fatal("subject is nil")
		} else {
			assert.Equal(t, "Test Person2", m.SubjName)
			assert.Equal(t, "test-person2", m.SubjSlug)
			assert.Equal(t, "Test Person2", s.SubjName)
			assert.Equal(t, "test-person2", s.SubjSlug)
		}
	})
}

func TestSubject_RefreshPhotos(t *testing.T) {
	subj := SubjectFixtures.Get("john-doe")

	if err := subj.RefreshPhotos(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p := PhotoFixtures.Get("Photo04")
		require.NoError(t, UnscopedDb().Model(&Photo{}).Where("id = ?", p.ID).UpdateColumns(Values{"checked_at": p.CheckedAt}).Error)
	})
}

// TestSubject_AfterDelete verifies that deleting a subject leaves the counters of other subjects
// unchanged, including a delete by condition through an empty model.
func TestSubject_AfterDelete(t *testing.T) {
	// newCountedSubject creates a person with the specified counters and removes it afterwards.
	newCountedSubject := func(t *testing.T, name string, files, photos int) *Subject {
		m := NewSubject(name, SubjPerson, SrcManual)
		require.NoError(t, m.Create())
		t.Cleanup(func() { UnscopedDb().Delete(m) })
		require.NoError(t, UnscopedDb().Model(m).UpdateColumns(Values{"file_count": files, "photo_count": photos}).Error)
		return m
	}

	// counts returns the stored counters of the specified subject, including a deleted one.
	counts := func(t *testing.T, uid string) []int {
		var m Subject
		require.NoError(t, UnscopedDb().Where("subj_uid = ?", uid).First(&m).Error)
		return []int{m.FileCount, m.PhotoCount}
	}

	t.Run("Delete", func(t *testing.T) {
		kept := newCountedSubject(t, "AfterDelete Kept Ada", 5, 4)
		deleted := newCountedSubject(t, "AfterDelete Deleted Ben", 3, 2)
		require.NoError(t, deleted.Delete())
		assert.Equal(t, []int{5, 4}, counts(t, kept.SubjUID))
	})
	t.Run("DeletePermanently", func(t *testing.T) {
		kept := newCountedSubject(t, "AfterDelete Kept Eve", 5, 4)
		deleted := newCountedSubject(t, "AfterDelete Deleted Finn", 3, 2)
		require.NoError(t, UnscopedDb().Delete(deleted).Error)
		assert.Equal(t, []int{5, 4}, counts(t, kept.SubjUID))
	})
	t.Run("DeleteByCondition", func(t *testing.T) {
		kept := newCountedSubject(t, "AfterDelete Kept Cleo", 5, 4)
		deleted := newCountedSubject(t, "AfterDelete Deleted Dan", 3, 2)
		require.NoError(t, UnscopedDb().Delete(&Subject{}, "subj_uid = ?", deleted.SubjUID).Error)
		assert.Equal(t, []int{5, 4}, counts(t, kept.SubjUID))
	})
}

func TestSubject_DeletePermanently(t *testing.T) {
	m := NewSubject("Tim Doe", SubjPerson, SrcAuto)

	if err := m.Save(); err != nil {
		t.Fatal(err)
	}

	assert.Equal(t, "Tim Doe", m.SubjName)
	assert.Empty(t, m.DeletedAt)
	assert.NotEmpty(t, FindSubject(m.SubjUID))

	assert.Nil(t, m.DeletePermanently())

	time := Now()
	m.DeletedAt = DeletedAtTime(time)

	if err := m.Save(); err != nil {
		t.Fatal(err)
	}

	assert.NotEmpty(t, m.DeletedAt)
	assert.NotEmpty(t, FindSubject(m.SubjUID))

	if err := m.DeletePermanently(); err != nil {
		t.Fatal(err)
	}

	assert.NotEmpty(t, m.DeletedAt)
	assert.Empty(t, FindSubject(m.SubjUID))
}

func TestReassignSubject(t *testing.T) {
	t.Run("OtherPersonOwnsName", func(t *testing.T) {
		subj := FirstOrCreateSubject(NewSubject("Reassign Lookup Source", SubjPerson, SrcManual))
		other := FirstOrCreateSubject(NewSubject("Reassign Lookup Target", SubjPerson, SrcManual))
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(subj).Error)
			require.NoError(t, UnscopedDb().Delete(other).Error)
		})

		if subj == nil || other == nil {
			t.Fatal("failed creating test subjects")
		}

		found := ReassignSubject(subj, "Reassign Lookup Target")

		if assert.NotNil(t, found) {
			assert.Equal(t, other.SubjUID, found.SubjUID)
		}
	})
	t.Run("NameIsUnused", func(t *testing.T) {
		subj := FirstOrCreateSubject(NewSubject("Reassign Lookup Unused", SubjPerson, SrcManual))

		if subj == nil {
			t.Fatal("failed creating test subject")
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(subj).Error)
		})

		assert.Nil(t, ReassignSubject(subj, "Reassign Lookup Nobody Has This"))
	})
	t.Run("SamePerson", func(t *testing.T) {
		subj := FirstOrCreateSubject(NewSubject("Reassign Lookup Self", SubjPerson, SrcManual))

		if subj == nil {
			t.Fatal("failed creating test subject")
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(subj).Error)
		})

		assert.Nil(t, ReassignSubject(subj, "Reassign Lookup Self"))
	})
	t.Run("EmptyName", func(t *testing.T) {
		subj := FirstOrCreateSubject(NewSubject("Reassign Lookup Empty", SubjPerson, SrcManual))

		if subj == nil {
			t.Fatal("failed creating test subject")
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(subj).Error)
		})

		assert.Nil(t, ReassignSubject(subj, ""))
		assert.Nil(t, ReassignSubject(subj, "   "))
	})
	t.Run("NilSubject", func(t *testing.T) {
		assert.Nil(t, ReassignSubject(nil, "Reassign Lookup Target"))
	})
	t.Run("DeletedPersonOwnsName", func(t *testing.T) {
		subj := FirstOrCreateSubject(NewSubject("Reassign Lookup Live", SubjPerson, SrcManual))
		gone := FirstOrCreateSubject(NewSubject("Reassign Lookup Gone", SubjPerson, SrcManual))

		if subj == nil || gone == nil {
			t.Fatal("failed creating test subjects")
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Delete(subj).Error)
			require.NoError(t, UnscopedDb().Delete(gone).Error)
		})

		if err := gone.Delete(); err != nil {
			t.Fatal(err)
		}

		assert.Nil(t, ReassignSubject(subj, "Reassign Lookup Gone"))
	})
}

// TestSubject_MergeWith_ClearsCollisions pins that stating two subjects are one person also
// retracts the geometry that treating them as two produced.
//
// A collision narrows a cluster's accept distance and nothing else widens it again, so without
// this the clusters stay gated against faces that the merge just established do belong to them.
func TestSubject_MergeWith_ClearsCollisions(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		typo := NewSubject("Merge Collision Typo", SubjPerson, SrcManual)
		require.NotNil(t, typo)
		require.NoError(t, typo.Create())

		keep := NewSubject("Merge Collision Keep", SubjPerson, SrcManual)
		require.NotNil(t, keep)
		require.NoError(t, keep.Create())

		// One narrowed cluster per subject: the merge has to reach both, because the collision was
		// recorded on each side of the same false premise.
		typoFace := &Face{
			ID: "MERGECOLLISION0000000000000000C1", SubjUID: typo.SubjUID, FaceSrc: SrcManual,
			SampleRadius: 0.3, Samples: 4, Collisions: 1, CollisionRadius: 0.64,
			FaceKind: int(face.AmbiguousFace),
		}
		keepFace := &Face{
			ID: "MERGECOLLISION0000000000000000C2", SubjUID: keep.SubjUID, FaceSrc: SrcManual,
			SampleRadius: 0.3, Samples: 4, Collisions: 2, CollisionRadius: 0.802,
		}

		require.NoError(t, Db().Create(typoFace).Error)
		require.NoError(t, Db().Create(keepFace).Error)

		t.Cleanup(func() {
			UnscopedDb().Delete(&Face{}, "id IN (?)", []string{typoFace.ID, keepFace.ID})
			UnscopedDb().Delete(&Subject{}, "subj_uid IN (?)", []string{typo.SubjUID, keep.SubjUID})
		})

		require.NoError(t, typo.MergeWith(keep))

		var merged, kept Face

		require.NoError(t, UnscopedDb().Where("id = ?", typoFace.ID).First(&merged).Error)
		assert.Equal(t, keep.SubjUID, merged.SubjUID, "the cluster moves to the surviving subject")
		assert.Zero(t, merged.Collisions)
		assert.Zero(t, merged.CollisionRadius)
		assert.Equal(t, int(face.RegularFace), merged.FaceKind, "and takes part in matching again")
		assert.Nil(t, merged.MatchedAt, "so the markers it refused are compared against it again")

		require.NoError(t, UnscopedDb().Where("id = ?", keepFace.ID).First(&kept).Error)
		assert.Zero(t, kept.Collisions, "the surviving subject's own clusters are cleared too")
		assert.Zero(t, kept.CollisionRadius)
	})
}

// TestSubject_SaveForm_Verified covers the one path that may set the verified flag.
//
// The rule the column depends on is that nothing automatic writes it: a flag the matcher, the
// clusterer or an import could raise stops meaning "a person vouched for this name".
func TestSubject_SaveForm_Verified(t *testing.T) {
	m := NewSubject("Verified Form Subject", SubjPerson, SrcManual)
	require.NotNil(t, m)
	require.NoError(t, m.Create())

	t.Cleanup(func() { UnscopedDb().Delete(&Subject{}, "subj_uid = ?", m.SubjUID) })

	assert.False(t, m.Verified, "a new person is not vouched for")

	frm, err := form.NewSubject(m)
	require.NoError(t, err)
	assert.False(t, frm.Verified, "and the form round-trips that")

	frm.Verified = true

	changed, err := m.SaveForm(frm)
	require.NoError(t, err)
	assert.True(t, changed)

	stored := FindSubject(m.SubjUID)
	require.NotNil(t, stored)
	assert.True(t, stored.Verified, "the flag has to persist, not only stick to the instance")

	// And it clears again, so a wrong assertion is not permanent.
	frm.Verified = false

	_, err = m.SaveForm(frm)
	require.NoError(t, err)

	stored = FindSubject(m.SubjUID)
	require.NotNil(t, stored)
	assert.False(t, stored.Verified)
}

// TestSubject_MergeWith_Verified pins that the flag follows the person rather than the row.
//
// The survivor keeps it, or the most ordinary People action - renaming one person onto another -
// would silently strip the protection and the next reset would delete the name. The absorbed row
// loses it, or the tombstone becomes uncollectable: the orphan sweep skips a verified row.
func TestSubject_MergeWith_Verified(t *testing.T) {
	merge := func(t *testing.T, vouchedIsAbsorbed bool) (survivor, absorbed *Subject) {
		t.Helper()

		a := NewSubject("ZZ Merge Verified A", SubjPerson, SrcManual)
		b := NewSubject("ZZ Merge Verified B", SubjPerson, SrcManual)
		require.NotNil(t, a)
		require.NotNil(t, b)

		if vouchedIsAbsorbed {
			a.Verified = true
		} else {
			b.Verified = true
		}

		require.NoError(t, a.Create())
		require.NoError(t, b.Create())

		t.Cleanup(func() {
			UnscopedDb().Delete(&Subject{}, "subj_uid IN (?)", []string{a.SubjUID, b.SubjUID})
		})

		require.NoError(t, a.MergeWith(b))

		var stored, gone Subject
		require.NoError(t, UnscopedDb().Where("subj_uid = ?", b.SubjUID).First(&stored).Error)
		require.NoError(t, UnscopedDb().Where("subj_uid = ?", a.SubjUID).First(&gone).Error)

		return &stored, &gone
	}

	t.Run("AbsorbedWasVerified", func(t *testing.T) {
		survivor, absorbed := merge(t, true)

		assert.True(t, survivor.Verified, "the survivor inherits it, or a reset deletes the name")
		assert.False(t, absorbed.Verified, "and the deleted row gives it up, or it can never be collected")
	})
	t.Run("SurvivorWasVerified", func(t *testing.T) {
		survivor, _ := merge(t, false)

		assert.True(t, survivor.Verified, "a merge does not withdraw what somebody vouched for")
	})
}

// TestSubject_SetBirthday pins the normalization, because the column carries a time and a zone that
// the value it stores does not have: the day is what the check reading it compares.
func TestSubject_SetBirthday(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)

	t.Run("Success", func(t *testing.T) {
		m := &Subject{}
		born := time.Date(1990, 8, 1, 0, 0, 0, 0, berlin)

		changed, err := m.SetBirthday(&born)
		require.NoError(t, err)
		assert.True(t, changed)
		require.NotNil(t, m.SubjBirthday)

		// Local midnight in Berlin is the previous day in UTC, so a truncating conversion would
		// store July 31 - the day the calendar date is read in decides this, not the instant.
		assert.Equal(t, time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC), *m.SubjBirthday)
	})
	t.Run("Unchanged", func(t *testing.T) {
		m := &Subject{}
		utc := time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC)
		local := time.Date(1990, 8, 1, 0, 0, 0, 0, berlin)

		changed, err := m.SetBirthday(&utc)
		require.NoError(t, err)
		require.True(t, changed)

		changed, err = m.SetBirthday(&local)
		require.NoError(t, err)
		assert.False(t, changed, "the same day in another zone is not an edit")
	})
	t.Run("Clear", func(t *testing.T) {
		born := time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC)
		m := &Subject{SubjBirthday: &born}

		changed, err := m.SetBirthday(nil)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Nil(t, m.SubjBirthday)

		changed, err = m.SetBirthday(nil)
		require.NoError(t, err)
		assert.False(t, changed)
	})
	t.Run("Zero", func(t *testing.T) {
		born := time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC)
		m := &Subject{SubjBirthday: &born}
		zero := time.Time{}

		changed, err := m.SetBirthday(&zero)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Nil(t, m.SubjBirthday, "a zero time is unset, not the year one")
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		born := time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC)
		m := &Subject{SubjBirthday: &born}
		future := time.Now().UTC().AddDate(0, 0, 3)

		changed, err := m.SetBirthday(&future)
		assert.Error(t, err)
		assert.False(t, changed)
		require.NotNil(t, m.SubjBirthday)
		assert.Equal(t, born, *m.SubjBirthday, "a rejected value leaves the stored one alone")
	})
	t.Run("TooFarInThePast", func(t *testing.T) {
		born := time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC)
		m := &Subject{SubjBirthday: &born}
		mistyped := time.Date(190, 8, 1, 0, 0, 0, 0, time.UTC)

		changed, err := m.SetBirthday(&mistyped)
		assert.Error(t, err)
		assert.False(t, changed)
		require.NotNil(t, m.SubjBirthday)
		assert.Equal(t, born, *m.SubjBirthday)
	})
	t.Run("Boundary", func(t *testing.T) {
		// Literal years, because every other case reads the constant and would follow it anywhere -
		// while the picker's copy of it in frontend/src/model/subject.js would not.
		assert.Equal(t, 1800, BirthYearMin)

		m := &Subject{}
		tooEarly := time.Date(1799, 12, 31, 0, 0, 0, 0, time.UTC)
		earliest := time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC)

		changed, err := m.SetBirthday(&tooEarly)
		assert.Error(t, err)
		assert.False(t, changed)

		changed, err = m.SetBirthday(&earliest)
		require.NoError(t, err)
		assert.True(t, changed)
	})
	t.Run("OldestPlausible", func(t *testing.T) {
		// Accepted: portrait photography starts in the 1840s, and a sitter of that decade could have
		// been born around then - the bound exists to catch a mistyped year, not to date the medium.
		m := &Subject{}
		oldest := time.Date(BirthYearMin, 1, 1, 0, 0, 0, 0, time.UTC)

		changed, err := m.SetBirthday(&oldest)
		require.NoError(t, err)
		assert.True(t, changed)
	})
	t.Run("Tomorrow", func(t *testing.T) {
		// Accepted, since a date-only value read in the easternmost zones is legitimately a day
		// ahead of UTC - the bound exists to catch a year, not an hour.
		m := &Subject{}
		// Whole days only: subtracting an hour lands back on today whenever the run starts before
		// 01:00 UTC, and today's midnight is accepted with or without the headroom.
		tomorrow := time.Now().UTC().AddDate(0, 0, 1)

		changed, err := m.SetBirthday(&tomorrow)
		require.NoError(t, err)
		assert.True(t, changed)
	})
}

// TestSubject_SaveForm_RejectsBeforeWriting pins that a value the form refuses is refused before
// anything reaches the database, since a rename writes as it goes rather than at the end.
func TestSubject_SaveForm_RejectsBeforeWriting(t *testing.T) {
	m := NewSubject("Reject Before Writing", SubjPerson, SrcManual)
	require.NotNil(t, m)
	require.NoError(t, m.Create())

	t.Cleanup(func() { UnscopedDb().Delete(&Subject{}, "subj_uid = ?", m.SubjUID) })

	frm, err := form.NewSubject(m)
	require.NoError(t, err)

	// A rename and an impossible date in one request, which the edit dialog sends whenever the user
	// changes both: the rename must not be committed on a request the client is told failed.
	future := time.Now().UTC().AddDate(1, 0, 0)
	frm.SubjName = "Renamed Before Rejecting"
	frm.SubjBirthday = &future

	_, err = m.SaveForm(frm)
	assert.Error(t, err)

	stored := FindSubject(m.SubjUID)
	require.NotNil(t, stored)
	assert.Equal(t, "Reject Before Writing", stored.SubjName, "the rename must not have been written")
	assert.Equal(t, "reject-before-writing", stored.SubjSlug)
	assert.Nil(t, stored.SubjBirthday)
}

// TestNormalizeBirthday covers the validation on its own, since SaveForm calls it before the rename
// and applies the result after - the two halves have to be usable apart.
func TestNormalizeBirthday(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		in := time.Date(1990, 8, 1, 23, 30, 0, 0, time.FixedZone("east", 14*60*60))

		born, err := NormalizeBirthday(&in)
		require.NoError(t, err)
		require.NotNil(t, born)
		assert.Equal(t, time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC), *born)
	})
	t.Run("Empty", func(t *testing.T) {
		zero := time.Time{}

		born, err := NormalizeBirthday(nil)
		require.NoError(t, err)
		assert.Nil(t, born)

		born, err = NormalizeBirthday(&zero)
		require.NoError(t, err)
		assert.Nil(t, born)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		future := time.Now().UTC().AddDate(1, 0, 0)
		early := time.Date(1799, 12, 31, 0, 0, 0, 0, time.UTC)

		for _, in := range []time.Time{future, early} {
			born, err := NormalizeBirthday(&in)
			assert.Nil(t, born)
			require.Error(t, err)
			// Wrapped, or the handler reports a value the client must correct as a server fault.
			assert.ErrorIs(t, err, ErrInvalidValue)
		}
	})
}

// TestSubject_SaveForm_Merge pins what a rename onto an existing person does with the rest of the
// form. Nothing else is applied, because the subject it was applied to no longer exists - and the
// handler serializes the entity it was given, so a value assigned and not saved would be reported
// back to the client as if it had been.
func TestSubject_SaveForm_Merge(t *testing.T) {
	a := NewSubject("ZZ Merge Form Source", SubjPerson, SrcManual)
	b := NewSubject("ZZ Merge Form Target", SubjPerson, SrcManual)
	require.NotNil(t, a)
	require.NotNil(t, b)
	require.NoError(t, a.Create())
	require.NoError(t, b.Create())

	t.Cleanup(func() {
		UnscopedDb().Delete(&Subject{}, "subj_uid IN (?)", []string{a.SubjUID, b.SubjUID})
	})

	frm, err := form.NewSubject(a)
	require.NoError(t, err)

	born := time.Date(1990, 8, 1, 0, 0, 0, 0, time.UTC)
	frm.SubjName = b.SubjName
	frm.SubjBirthday = &born

	changed, err := a.SaveForm(frm)
	require.NoError(t, err)
	assert.False(t, changed)

	assert.Nil(t, a.SubjBirthday, "an unsaved value must not be left on the entity")

	// The merge itself still happened, and it did not carry the date onto the survivor either.
	stored := FindSubject(b.SubjUID)
	require.NotNil(t, stored)
	assert.Nil(t, stored.SubjBirthday)

	merged := FindSubject(a.SubjUID)
	require.NotNil(t, merged)
	assert.True(t, merged.Deleted(), "the renamed person is merged away")
}

// TestSubject_SaveForm_Birthday covers the field through the database rather than the setter, since
// the column is created by auto-migration and a map update is what writes the NULL back.
func TestSubject_SaveForm_Birthday(t *testing.T) {
	m := NewSubject("Birthday Form Subject", SubjPerson, SrcManual)
	require.NotNil(t, m)
	require.NoError(t, m.Create())

	t.Cleanup(func() { UnscopedDb().Delete(&Subject{}, "subj_uid = ?", m.SubjUID) })

	frm, err := form.NewSubject(m)
	require.NoError(t, err)
	assert.Nil(t, frm.SubjBirthday, "a new person has no date of birth")

	born := time.Date(1990, 8, 1, 12, 30, 0, 0, time.UTC)
	frm.SubjBirthday = &born

	changed, err := m.SaveForm(frm)
	require.NoError(t, err)
	assert.True(t, changed)

	stored := FindSubject(m.SubjUID)
	require.NotNil(t, stored)
	require.NotNil(t, stored.SubjBirthday)
	assert.Equal(t, 1990, stored.SubjBirthday.Year())
	assert.Equal(t, time.August, stored.SubjBirthday.Month())
	assert.Equal(t, 1, stored.SubjBirthday.Day())
	assert.Equal(t, 0, stored.SubjBirthday.UTC().Hour(), "the time of day is dropped on the way in")

	// And it clears again, or a date entered for the wrong person would be permanent.
	frm.SubjBirthday = nil

	_, err = m.SaveForm(frm)
	require.NoError(t, err)

	stored = FindSubject(m.SubjUID)
	require.NotNil(t, stored)
	assert.Nil(t, stored.SubjBirthday)
}

func TestFindSubjectByName_Literal(t *testing.T) {
	suffix := rnd.Base36(6)
	other := NewSubject("Like JoXhn "+suffix, SubjPerson, SrcManual)
	special := NewSubject("Like Jo_hn! "+suffix, SubjPerson, SrcManual)

	for _, m := range []*Subject{other, special} {
		require.NoError(t, m.Save())
		t.Cleanup(func() { _ = UnscopedDb().Delete(m).Error })

		// Clear the name cache, so that each lookup queries the database.
		SubjNames.Unset(m.SubjUID)
	}

	assert.Nil(t, FindSubjectByName("Like Jo_hn "+suffix, false))

	if found := FindSubjectByName(strings.ToLower(special.SubjName), false); assert.NotNil(t, found) {
		assert.Equal(t, special.SubjUID, found.SubjUID)
	}
}
