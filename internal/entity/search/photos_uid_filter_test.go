package search

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// uidFilterCase is a uid filter value with the ID type it holds and whether the search can use it.
type uidFilterCase struct {
	name   string
	uid    string
	idType rnd.Type
	usable bool
}

// uidFilterCases returns the uid filter values the photo and map search tests check.
func uidFilterCases() []uidFilterCase {
	return []uidFilterCase{
		{"UUID", rnd.UUID(), rnd.TypeUUID, false},
		{"SessionID", rnd.AuthToken(), rnd.TypeSessionID, false},
		{"CrcToken", rnd.CrcToken(), rnd.TypeCrcToken, false},
		{"MD5", "8cad9168fa6acc5c5c2965ddf6ec465c", rnd.TypeMD5, false},
		{"RefID", rnd.RefID("ss"), rnd.TypeUnknown, false},
		{"Unknown", "abc", rnd.TypeUnknown, false},
		{"PhotoUIDAndSHA1", "ps6sg6be2lvl0y43|2cad9168fa6acc5c5c2965ddf6ec465ca42fd818", rnd.TypeMixed, false},
		{"PhotoAndFileUID", "ps6sg6be2lvl0y43|fs6sg6bw45bnlqdw", rnd.TypeUID, false},
		{"AlbumUID", "as6sg6bxpogaaba8", rnd.TypeUID, false},
		{"Separator", "|", rnd.TypeEmpty, false},
		{"PhotoUIDs", "ps6sg6be2lvl0y43|ps6sg6be2lvl0y15", rnd.TypeUID, true},
		{"FileUID", "fs6sg6bw45bnlqdw", rnd.TypeUID, true},
		{"SHA1", "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818", rnd.TypeSHA1, true},
		{"Empty", "", rnd.TypeEmpty, true},
	}
}

// TestUserPhotos_UidFilter checks that a uid filter the photo search cannot use matches nothing.
func TestUserPhotos_UidFilter(t *testing.T) {
	sess := entity.SessionFixtures.Pointer("alice")
	require.NotNil(t, sess)

	for _, c := range uidFilterCases() {
		t.Run(c.name, func(t *testing.T) {
			idType, _ := rnd.ContainsType(SplitOr(c.uid))
			require.Equal(t, c.idType, idType)

			photos, count, err := UserPhotos(form.SearchPhotos{UID: c.uid, Count: 100}, sess)
			require.NoError(t, err)

			if !c.usable {
				assert.Empty(t, photos)
				assert.Zero(t, count)
				return
			}

			require.NotEmpty(t, photos)

			if c.uid == "" {
				return
			}

			ids := SplitOr(c.uid)
			matched := make(map[string]bool, len(ids))

			for _, p := range photos {
				i := slices.IndexFunc(ids, func(id string) bool { return id == p.PhotoUID || id == p.FileUID || id == p.FileHash })
				require.GreaterOrEqual(t, i, 0, p.PhotoUID)
				matched[ids[i]] = true
			}

			assert.Len(t, matched, len(ids))
		})
	}
}
