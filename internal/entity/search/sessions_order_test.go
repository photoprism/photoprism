package search

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
)

func TestSessions_OrderClientNameReverse(t *testing.T) {
	// Sessions of the same client show whether they keep their order: two created in the same
	// second, sorted by ID, and one created a second later.
	var created []string

	createdAt := entity.Now()

	for _, offset := range []time.Duration{0, 0, time.Second} {
		sess := entity.NewClientSession("order-reverse", 3600, "*", authn.GrantClientCredentials, nil)
		sess.CreatedAt = createdAt.Add(offset)
		require.NoError(t, sess.Create())
		t.Cleanup(func() { assert.NoError(t, sess.Delete()) })
		created = append(created, sess.ID)
	}

	slices.Sort(created[:2])

	search := func(reverse bool) (names []string, ids map[string][]string) {
		results, err := Sessions(form.SearchSessions{Order: sortby.ClientName, Reverse: reverse, Count: 1000})
		require.NoError(t, err)

		ids = make(map[string][]string)

		for _, s := range results {
			names = append(names, s.ClientName)
			ids[s.ClientName] = append(ids[s.ClientName], s.ID)
		}

		return names, ids
	}

	forward, forwardIds := search(false)
	reverse, reverseIds := search(true)

	require.Greater(t, len(slices.Compact(slices.Clone(forward))), 2)
	assert.Equal(t, created, forwardIds["order-reverse"])

	// Client names reverse, while the sessions of each client keep their order.
	slices.Reverse(reverse)
	assert.Equal(t, forward, reverse)
	assert.Equal(t, forwardIds, reverseIds)
}
