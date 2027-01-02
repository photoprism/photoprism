package entity

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/classify"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/form"
)

// textLabelCases lists the texts that assign labels, with a source that does not assign any if there is one.
var textLabelCases = []struct {
	name        string
	src         Src
	uncertainty int
	ignored     Src
	set         func(m *Photo, text, src string)
	update      func(m *Photo) error
}{
	{"Title", SrcTitle, 10, SrcModified, func(m *Photo, text, src string) { m.PhotoTitle, m.TitleSrc = text, src }, (*Photo).UpdateTitleLabels},
	{"Caption", SrcCaption, 15, SrcName, func(m *Photo, text, src string) { m.PhotoCaption, m.CaptionSrc = text, src }, (*Photo).UpdateCaptionLabels},
	{"Subject", SrcSubject, 20, SrcImage, func(m *Photo, text, src string) {
		m.GetDetails().Subject, m.GetDetails().SubjectSrc = text, src
	}, (*Photo).UpdateSubjectLabels},
	{"Keywords", SrcKeyword, 25, "", func(m *Photo, text, src string) {
		m.GetDetails().Keywords, m.GetDetails().KeywordsSrc = text, src
	}, (*Photo).UpdateKeywordLabels},
}

// setLabelSources changes the texts that assign labels until the test ends.
func setLabelSources(t *testing.T, sources customize.LabelSources) {
	t.Helper()

	saved := customize.ActiveLabelSources()
	t.Cleanup(func() { customize.SetActiveLabelSources(saved) })
	customize.SetActiveLabelSources(sources)
}

// disableLabelSource returns the default label sources without the specified one.
func disableLabelSource(src Src) customize.LabelSources {
	sources := customize.NewLabelSettings().Sources

	switch src {
	case SrcTitle:
		sources.Title = false
	case SrcCaption:
		sources.Caption = false
	case SrcSubject:
		sources.Subject = false
	case SrcKeyword:
		sources.Keywords = false
	}

	return sources
}

// photoLabelSources returns the stored sources of the labels of a photo by label ID.
func photoLabelSources(t *testing.T, photoId uint) map[uint]Src {
	t.Helper()

	var rows PhotoLabels
	require.NoError(t, UnscopedDb().Where("photo_id = ?", photoId).Find(&rows).Error)
	result := make(map[uint]Src, len(rows))

	for _, row := range rows {
		result[row.LabelID] = row.LabelSrc
	}

	return result
}

// TestPhoto_UpdateTextLabels checks that the labels assigned by a text follow this text.
func TestPhoto_UpdateTextLabels(t *testing.T) {
	for _, tt := range textLabelCases {
		for _, updateAll := range []bool{false, true} {
			name, update := tt.name, tt.update

			if updateAll {
				name, update = name+"All", (*Photo).UpdateLabels
			}

			// The first label is assigned by the text, and the others in a different way.
			setup := func(t *testing.T) (m *Photo, labels []*Label, other map[uint]Src) {
				t.Helper()
				m, labels = newCachedLabelPhoto(t, "Quarbeltext", "Vintreltext", "Manualtext", "Batchtext", "Modeltext", "Placetext", "Rejectedtext")
				other = make(map[uint]Src)

				for i, src := range []Src{SrcManual, SrcBatch, SrcImage, SrcLocation, SrcManual} {
					uncertainty := 0

					// The last label has been rejected by the user.
					if i == 4 {
						uncertainty = 100
					}

					require.NoError(t, NewPhotoLabel(m.ID, labels[i+2].ID, uncertainty, src).Create())
					other[labels[i+2].ID] = src
				}

				tt.set(m, "The Quarbeltext", SrcManual)
				require.NoError(t, update(m))
				require.Equal(t, tt.src, photoLabelSources(t, m.ID)[labels[0].ID])
				m.PreloadLabels()
				require.Len(t, m.Labels, 6)

				for _, l := range m.Labels {
					if l.LabelID == labels[0].ID {
						assert.Equal(t, tt.uncertainty, l.Uncertainty)
					}
				}

				return m, labels, other
			}

			check := func(t *testing.T, m *Photo, expected map[uint]Src) {
				t.Helper()
				assert.Equal(t, expected, photoLabelSources(t, m.ID))
				assert.Len(t, m.Labels, len(expected), "the labels in memory must be updated")
				statements := countedStatements(t, func() { require.NoError(t, update(m)) })
				assert.Equal(t, expected, photoLabelSources(t, m.ID))

				count := 0

				for _, s := range statements {
					assert.True(t, strings.HasPrefix(s, "SELECT"), s)

					if strings.Contains(s, "label_src") {
						count++
					}
				}

				assert.Equal(t, 1, count, "%q", statements)
			}

			t.Run(name+"WithoutLabel", func(t *testing.T) {
				m, _, other := setup(t)
				tt.set(m, "The Unknowntext", SrcManual)
				require.NoError(t, update(m))
				check(t, m, other)
			})
			t.Run(name+"Cleared", func(t *testing.T) {
				m, _, other := setup(t)
				tt.set(m, "", SrcManual)
				require.NoError(t, update(m))
				check(t, m, other)
			})

			// Keywords assign labels with any source.
			if tt.src != SrcKeyword {
				t.Run(name+"LowerPriority", func(t *testing.T) {
					m, _, other := setup(t)
					tt.set(m, "The Vintreltext", tt.ignored)
					require.NoError(t, update(m))
					check(t, m, other)
				})
			}

			t.Run(name+"OtherLabel", func(t *testing.T) {
				m, labels, expected := setup(t)
				tt.set(m, "The Vintreltext", SrcManual)
				require.NoError(t, update(m))
				expected[labels[1].ID] = tt.src
				check(t, m, expected)
			})
			t.Run(name+"Unchanged", func(t *testing.T) {
				m, labels, expected := setup(t)
				require.NoError(t, UnscopedDb().Model(&PhotoLabel{}).Where("photo_id = ? AND label_id = ?", m.ID, labels[0].ID).UpdateColumn("uncertainty", 100).Error)
				require.NoError(t, update(m))
				expected[labels[0].ID] = tt.src
				assert.Equal(t, expected, photoLabelSources(t, m.ID))

				var row PhotoLabel
				require.NoError(t, UnscopedDb().Where("photo_id = ? AND label_id = ?", m.ID, labels[0].ID).First(&row).Error)
				assert.Equal(t, 100, row.Uncertainty)

				// A label rejected by the user is removed with the text that assigned it.
				tt.set(m, "The Unknowntext", SrcManual)
				require.NoError(t, update(m))
				delete(expected, labels[0].ID)
				assert.Equal(t, expected, photoLabelSources(t, m.ID))
			})
		}
	}

	t.Run("OtherText", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext")
		m.PhotoTitle, m.TitleSrc = "Quarbeltext", SrcManual
		m.GetDetails().Keywords = "quarbeltext"
		require.NoError(t, m.UpdateLabels())
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcTitle}, photoLabelSources(t, m.ID))
		m.PreloadLabels()

		// The keywords still contain the label, which also stays in memory.
		m.PhotoTitle = ""
		require.NoError(t, m.UpdateLabels())
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcKeyword}, photoLabelSources(t, m.ID))
		require.Len(t, m.Labels, 1)
		assert.Equal(t, SrcKeyword, m.Labels[0].LabelSrc)
		assert.Equal(t, 25, m.Labels[0].Uncertainty)
		assert.NotNil(t, m.Labels[0].Label)
	})
	t.Run("OtherTextOrder", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext", "Vintreltext")
		m.PhotoTitle, m.TitleSrc = "Quarbeltext", SrcManual
		m.GetDetails().Keywords = "quarbeltext, vintreltext"
		m.PreloadLabels()
		require.NoError(t, m.UpdateLabels())
		require.Len(t, m.Labels, 2)
		assert.Equal(t, labels[0].ID, m.Labels[0].LabelID)
		m.PhotoTitle = ""
		require.NoError(t, m.UpdateLabels())
		require.Len(t, m.Labels, 2)
		assert.Equal(t, labels[1].ID, m.Labels[0].LabelID)
	})
	t.Run("AddedInMemory", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext", "Vintreltext", "Winterltext", "Manualtext")
		require.NoError(t, NewPhotoLabel(m.ID, labels[3].ID, 100, SrcManual).Create())
		m.PreloadLabels()
		m.Labels = slices.Grow(m.Labels, 3)
		loaded := m.Labels
		m.PhotoTitle, m.TitleSrc = "Winterltext Vintreltext", SrcManual
		m.GetDetails().Keywords = "quarbeltext"
		require.NoError(t, m.UpdateLabels())
		require.Len(t, m.Labels, 4)

		// Other references to the list still see the labels that were loaded.
		require.Len(t, loaded, 1)
		assert.Equal(t, labels[3].ID, loaded[0].LabelID)

		// The labels in memory have the same order and values as those in the database.
		stored := Photo{ID: m.ID, PhotoUID: m.PhotoUID}
		stored.PreloadLabels()

		for i := range stored.Labels {
			assert.Equal(t, stored.Labels[i].LabelID, m.Labels[i].LabelID)
			assert.Equal(t, stored.Labels[i].LabelSrc, m.Labels[i].LabelSrc)
			assert.Equal(t, stored.Labels[i].Uncertainty, m.Labels[i].Uncertainty)
			require.NotNil(t, m.Labels[i].Label)
			assert.Equal(t, stored.Labels[i].Label.LabelName, m.Labels[i].Label.LabelName)
		}

		assert.Equal(t, labels[2].ID, m.Labels[0].LabelID)
		loaded = m.Labels
		require.NoError(t, m.UpdateLabels())
		assert.Equal(t, loaded, m.Labels)
	})
	t.Run("LabelsNotLoaded", func(t *testing.T) {
		m, _ := newCachedLabelPhoto(t, "Quarbeltext")
		m.PhotoTitle, m.TitleSrc = "Quarbeltext", SrcManual
		require.NoError(t, m.UpdateLabels())
		m.PhotoTitle = ""
		require.NoError(t, m.UpdateLabels())
		assert.Nil(t, m.Labels)
	})
	t.Run("OtherPhoto", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext", "Vintreltext", "Winterltext", "Yonderltext")
		other := createKeywordPhoto(t, "")
		expected := make(map[uint]Src, len(textLabelCases))

		for i, tt := range textLabelCases {
			tt.set(other, labels[i].LabelName, SrcManual)
			expected[labels[i].ID] = tt.src
		}

		require.NoError(t, other.UpdateLabels())
		assert.Equal(t, expected, photoLabelSources(t, other.ID))
		require.NoError(t, m.UpdateLabels())
		assert.Equal(t, expected, photoLabelSources(t, other.ID))
	})
	t.Run("Merged", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext")
		merge := createKeywordPhoto(t, "Quarbeltext")

		for _, photo := range []*Photo{m, merge} {
			photo.PhotoPath, photo.PhotoName = "labels", m.PhotoUID
			require.NoError(t, photo.Updates(Values{"PhotoPath": photo.PhotoPath, "PhotoName": photo.PhotoName}))
		}

		require.NoError(t, merge.UpdateLabels())
		original, _, err := merge.Merge(false, false)
		require.NoError(t, err)
		require.Equal(t, m.ID, original.ID)
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcTitle}, photoLabelSources(t, m.ID))

		// The title is not merged, so its labels are removed with the next update.
		require.NoError(t, original.UpdateLabels())
		assert.Empty(t, photoLabelSources(t, m.ID))
	})
	t.Run("SaveForm", func(t *testing.T) {
		// Automatic titles of pictures with a place contain their best label.
		m, labels := newCachedLabelPhoto(t, "Quarbeltext")
		require.NoError(t, UnscopedDb().Model(m).UpdateColumn("place_id", PlaceFixtures.Get("mexico").ID).Error)

		save := func(title string, src Src) {
			m = FindPhoto(Photo{ID: m.ID})
			frm, err := form.NewPhoto(m)
			require.NoError(t, err)
			frm.PhotoTitle, frm.TitleSrc = title, src
			require.NoError(t, SavePhotoForm(m, frm))
		}

		save("Quarbeltext", SrcManual)
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcTitle}, photoLabelSources(t, m.ID))

		// An automatic title replaces the one that was cleared.
		save("", SrcAuto)
		assert.Empty(t, photoLabelSources(t, m.ID))
		assert.NotEmpty(t, m.PhotoTitle)
		assert.NotContains(t, m.PhotoTitle, "Quarbeltext")
	})
}

func TestComparePhotoLabels(t *testing.T) {
	labels := PhotoLabels{{LabelID: 1, Uncertainty: 10}, {LabelID: 3}, {LabelID: 2, Uncertainty: 10}, {LabelID: 4}}
	slices.SortFunc(labels, comparePhotoLabels)
	assert.Equal(t, PhotoLabels{{LabelID: 4}, {LabelID: 3}, {LabelID: 2, Uncertainty: 10}, {LabelID: 1, Uncertainty: 10}}, labels)
	assert.Zero(t, comparePhotoLabels(labels[0], labels[0]))
}

func TestTextLabelsDisabled(t *testing.T) {
	for _, tt := range textLabelCases {
		t.Run(tt.name, func(t *testing.T) {
			assert.False(t, textLabelsDisabled(tt.src))
			setLabelSources(t, disableLabelSource(tt.src))

			for _, other := range textLabelCases {
				assert.Equal(t, other.src == tt.src, textLabelsDisabled(other.src), other.name)
			}
		})
	}
	t.Run("OtherSources", func(t *testing.T) {
		setLabelSources(t, customize.LabelSources{})
		for _, src := range []Src{SrcManual, SrcBatch, SrcImage, SrcOllama, SrcLocation, SrcAuto} {
			assert.False(t, textLabelsDisabled(src), src)
		}
	})
}

// TestPhoto_UpdateTextLabels_Disabled checks that a disabled text assigns no labels and loses those it has assigned.
func TestPhoto_UpdateTextLabels_Disabled(t *testing.T) {
	for _, tt := range textLabelCases {
		// setup assigns a label with each text, and others in a different way.
		setup := func(t *testing.T) (m *Photo, labels []*Label, expected map[uint]Src) {
			t.Helper()
			m, labels = newCachedLabelPhoto(t, "Quarbeltext", "Vintreltext", "Winterltext", "Yonderltext", "Manualtext", "Batchtext", "Modeltext", "Placetext", "Rejectedtext")
			expected = make(map[uint]Src)

			for i, other := range textLabelCases {
				other.set(m, labels[i].LabelName, SrcManual)
				expected[labels[i].ID] = other.src
			}

			for i, src := range []Src{SrcManual, SrcBatch, SrcImage, SrcLocation, SrcManual} {
				uncertainty := 0

				// The last label has been rejected by the user.
				if i == 4 {
					uncertainty = 100
				}

				require.NoError(t, NewPhotoLabel(m.ID, labels[i+4].ID, uncertainty, src).Create())
				expected[labels[i+4].ID] = src
			}

			require.NoError(t, m.UpdateLabels())
			require.Equal(t, expected, photoLabelSources(t, m.ID))
			m.PreloadLabels()

			return m, labels, expected
		}

		// without returns the sources of all labels that the text has not assigned.
		without := func(sources map[uint]Src) map[uint]Src {
			result := make(map[uint]Src, len(sources))

			for id, src := range sources {
				if src != tt.src {
					result[id] = src
				}
			}

			return result
		}

		for name, update := range map[string]func(*Photo) error{"": tt.update, "All": (*Photo).UpdateLabels} {
			t.Run(tt.name+name, func(t *testing.T) {
				m, _, expected := setup(t)
				saved := customize.ActiveLabelSources()
				setLabelSources(t, disableLabelSource(tt.src))
				assert.Equal(t, expected, photoLabelSources(t, m.ID), "changing the settings must not change labels")
				require.NoError(t, update(m))
				assert.Equal(t, without(expected), photoLabelSources(t, m.ID))
				assert.Len(t, m.Labels, len(expected)-1)

				customize.SetActiveLabelSources(saved)
				require.NoError(t, update(m))
				assert.Equal(t, expected, photoLabelSources(t, m.ID))
				assert.Len(t, m.Labels, len(expected))
			})
		}
		t.Run(tt.name+"Optimize", func(t *testing.T) {
			m, _, expected := setup(t)
			require.NoError(t, m.SaveDetails())
			require.NoError(t, UnscopedDb().Model(m).UpdateColumns(Values{"photo_title": m.PhotoTitle, "title_src": m.TitleSrc,
				"photo_caption": m.PhotoCaption, "caption_src": m.CaptionSrc, "checked_at": Now()}).Error)
			setLabelSources(t, disableLabelSource(tt.src))

			// Photos that have been checked keep their labels unless the run is forced.
			m = FindPhoto(Photo{ID: m.ID})
			_, _, err := m.Optimize(false, false, false, false)
			require.NoError(t, err)
			assert.Equal(t, expected, photoLabelSources(t, m.ID))
			_, _, err = m.Optimize(false, false, false, true)
			require.NoError(t, err)
			assert.Equal(t, without(expected), photoLabelSources(t, m.ID))
		})
	}
	t.Run("OtherText", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext")
		m.PhotoTitle, m.TitleSrc = "Quarbeltext", SrcManual
		m.GetDetails().Keywords = "quarbeltext"
		require.NoError(t, m.UpdateLabels())
		setLabelSources(t, disableLabelSource(SrcTitle))
		require.NoError(t, m.UpdateLabels())
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcKeyword}, photoLabelSources(t, m.ID))
	})
	t.Run("GeneratedCaption", func(t *testing.T) {
		m, _ := newCachedLabelPhoto(t, "Quarbeltext")
		setLabelSources(t, disableLabelSource(SrcCaption))
		m.SetCaption("A Quarbeltext", SrcOllama)
		require.Equal(t, "A Quarbeltext", m.PhotoCaption)
		require.NoError(t, m.UpdateCaptionLabels())
		assert.Empty(t, photoLabelSources(t, m.ID))
	})
}

// TestPhoto_AddLabels_DisabledText checks that labels found by a model are kept if a disabled text has assigned them.
func TestPhoto_AddLabels_DisabledText(t *testing.T) {
	// add assigns a label with the title, and with a less certain model after changing the sources.
	add := func(t *testing.T, uncertainty int, sources customize.LabelSources) (m *Photo, label PhotoLabel) {
		t.Helper()
		m, labels := newCachedLabelPhoto(t, "Quarbeltext")
		m.PhotoTitle, m.TitleSrc = "Quarbeltext", SrcManual
		require.NoError(t, m.UpdateLabels())

		if uncertainty > 0 {
			require.NoError(t, NewPhotoLabel(m.ID, labels[0].ID, 0, "").Update("uncertainty", uncertainty))
		}

		setLabelSources(t, sources)
		m.AddLabels(classify.Labels{{Name: "Quarbeltext", Uncertainty: 40, Source: SrcImage}})
		require.NoError(t, UnscopedDb().Where("photo_id = ? AND label_id = ?", m.ID, labels[0].ID).First(&label).Error)
		return m, label
	}

	t.Run("Disabled", func(t *testing.T) {
		m, label := add(t, 0, disableLabelSource(SrcTitle))
		assert.Equal(t, SrcImage, label.LabelSrc)
		assert.Equal(t, 40, label.Uncertainty)
		require.NoError(t, m.UpdateLabels())
		assert.Equal(t, map[uint]Src{label.LabelID: SrcImage}, photoLabelSources(t, m.ID))
	})
	t.Run("OtherDisabled", func(t *testing.T) {
		_, label := add(t, 0, disableLabelSource(SrcCaption))
		assert.Equal(t, SrcTitle, label.LabelSrc)
		assert.Equal(t, 10, label.Uncertainty)
	})
	t.Run("Rejected", func(t *testing.T) {
		_, label := add(t, 100, disableLabelSource(SrcTitle))
		assert.Equal(t, SrcTitle, label.LabelSrc)
		assert.Equal(t, 100, label.Uncertainty)
	})

	// Another process, e.g. the web interface while the command line interface is indexing, has changed the label.
	for name, uncertainty := range map[string]int{"ConfirmedMeanwhile": 0, "RejectedMeanwhile": 100} {
		t.Run(name, func(t *testing.T) {
			m, labels := newCachedLabelPhoto(t, "Quarbeltext")
			m.PhotoTitle, m.TitleSrc = "Quarbeltext", SrcManual
			require.NoError(t, m.UpdateLabels())
			cachePhotoLabel(t, m.ID, labels[0].ID)
			require.NoError(t, UnscopedDb().Model(&PhotoLabel{}).Where("photo_id = ? AND label_id = ?", m.ID, labels[0].ID).
				UpdateColumns(Values{"label_src": SrcManual, "uncertainty": uncertainty}).Error)
			setLabelSources(t, disableLabelSource(SrcTitle))
			m.AddLabels(classify.Labels{{Name: "Quarbeltext", Uncertainty: 40, Source: SrcImage}})

			var row PhotoLabel
			require.NoError(t, UnscopedDb().Where("photo_id = ? AND label_id = ?", m.ID, labels[0].ID).First(&row).Error)
			assert.Equal(t, SrcManual, row.LabelSrc)
			assert.Equal(t, uncertainty, row.Uncertainty)
			require.NoError(t, m.UpdateLabels())
			assert.Equal(t, map[uint]Src{labels[0].ID: SrcManual}, photoLabelSources(t, m.ID))
		})
	}
	t.Run("RemovedMeanwhile", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext")
		m.PhotoTitle, m.TitleSrc = "Quarbeltext", SrcManual
		require.NoError(t, m.UpdateLabels())
		cachePhotoLabel(t, m.ID, labels[0].ID)
		require.NoError(t, UnscopedDb().Where("photo_id = ?", m.ID).Delete(&PhotoLabel{}).Error)
		setLabelSources(t, disableLabelSource(SrcTitle))
		m.AddLabels(classify.Labels{{Name: "Quarbeltext", Uncertainty: 40, Source: SrcImage}})
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcImage}, photoLabelSources(t, m.ID))
	})
}
