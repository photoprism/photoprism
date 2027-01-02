package entity

import (
	"cmp"
	"slices"
	"strings"

	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/pkg/txt"
)

// textLabels describes how a text of a photo assigns labels. The text is empty if its source assigns none.
type textLabels struct {
	src         Src
	text        string
	uncertainty int
}

// textLabelsDisabled reports whether the source is a text that must not assign labels according to the settings.
func textLabelsDisabled(src Src) bool {
	sources := customize.ActiveLabelSources()

	switch src {
	case SrcTitle:
		return !sources.Title
	case SrcCaption:
		return !sources.Caption
	case SrcSubject:
		return !sources.Subject
	case SrcKeyword:
		return !sources.Keywords
	default:
		return false
	}
}

// titleLabels returns how the photo title assigns labels.
func (m *Photo) titleLabels() textLabels {
	result := textLabels{src: SrcTitle, uncertainty: 10}

	if SrcPriority[m.TitleSrc] >= SrcPriority[SrcName] {
		result.text = m.PhotoTitle
	}

	return result
}

// captionLabels returns how the photo caption assigns labels.
func (m *Photo) captionLabels() textLabels {
	result := textLabels{src: SrcCaption, uncertainty: 15}
	priority := SrcPriority[m.GetCaptionSrc()]

	if priority >= SrcPriority[SrcImage] {
		result.text = m.GetCaption()
	}

	if priority < SrcPriority[SrcMeta] {
		result.uncertainty = 20
	}

	return result
}

// subjectLabels returns how the subject in the photo details assigns labels.
func (m *Photo) subjectLabels() textLabels {
	result := textLabels{src: SrcSubject, uncertainty: 20}

	if details := m.GetDetails(); SrcPriority[details.SubjectSrc] >= SrcPriority[SrcMeta] {
		result.text = details.Subject
	}

	return result
}

// keywordLabels returns how the keywords in the photo details assign labels.
func (m *Photo) keywordLabels() textLabels {
	return textLabels{src: SrcKeyword, uncertainty: 25, text: m.GetDetails().Keywords}
}

// updateTextLabels assigns the known labels found in the texts and removes the other labels with the same sources.
// Labels are removed first, so that a label is assigned again if another text contains it. If the labels of the
// photo have been loaded, those in memory are updated as well. Texts disabled in the settings count as empty.
func (m *Photo) updateTextLabels(texts ...textLabels) error {
	found := make(map[Src][]uint, len(texts))
	known := make(map[uint]Label)
	conds := make([]string, 0, len(texts))
	args := []any{m.ID}

	for _, t := range texts {
		if textLabelsDisabled(t.src) {
			t.text = ""
		}

		for _, w := range txt.UniqueKeywords(t.text) {
			if label, err := FindLabel(w, true); err == nil && !label.Skip() {
				found[t.src] = append(found[t.src], label.ID)
				known[label.ID] = *label
			}
		}

		if ids := found[t.src]; len(ids) > 0 {
			conds = append(conds, "(label_src = ? AND label_id NOT IN (?))")
			args = append(args, t.src, ids)
		} else {
			conds = append(conds, "label_src = ?")
			args = append(args, t.src)
		}
	}

	deleted, err := DeletePhotoLabels("photo_id = ? AND ("+strings.Join(conds, " OR ")+")", args...)

	// Automatic titles are generated from the labels in memory.
	if deleted > 0 && m.Labels != nil {
		labels := make(PhotoLabels, 0, len(m.Labels))

		for _, l := range m.Labels {
			if slices.ContainsFunc(texts, func(t textLabels) bool { return t.src == l.LabelSrc }) && !slices.Contains(found[l.LabelSrc], l.LabelID) {
				i := slices.IndexFunc(texts, func(t textLabels) bool { return slices.Contains(found[t.src], l.LabelID) })

				if i < 0 {
					continue
				}

				l.LabelSrc, l.Uncertainty = texts[i].src, texts[i].uncertainty
			}

			labels = append(labels, l)
		}

		slices.SortStableFunc(labels, comparePhotoLabels)
		m.Labels = labels
	}

	for _, t := range texts {
		for _, id := range found[t.src] {
			l := FirstOrCreatePhotoLabel(NewPhotoLabel(m.ID, id, t.uncertainty, t.src))

			if l == nil || m.Labels == nil || slices.ContainsFunc(m.Labels, func(p PhotoLabel) bool { return p.LabelID == id }) {
				continue
			}

			added, label := *l, known[id]
			added.Label = &label
			m.Labels = append(slices.Clip(m.Labels), added)
			slices.SortStableFunc(m.Labels, comparePhotoLabels)
		}
	}

	return err
}

// comparePhotoLabels sorts photo labels like the queries that load them, by uncertainty and descending label ID.
func comparePhotoLabels(a, b PhotoLabel) int {
	return cmp.Or(cmp.Compare(a.Uncertainty, b.Uncertainty), cmp.Compare(b.LabelID, a.LabelID))
}
