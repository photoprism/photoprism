package query

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
)

// TestNotifyAlbumCoverChanges verifies notifications from each automatic cover updater.
func TestNotifyAlbumCoverChanges(t *testing.T) {
	for _, tc := range []struct {
		name      string
		albumType string
		update    func(...entity.Album) error
	}{
		{"Manual", entity.AlbumManual, UpdateAlbumManualCovers},
		{"Folder", entity.AlbumFolder, UpdateAlbumFolderCovers},
		{"Month", entity.AlbumMonth, UpdateAlbumMonthCovers},
	} {
		t.Run(tc.name, func(t *testing.T) {
			album := autoCoverAlbum(t, tc.albumType)
			cached, err := entity.CachedAlbumByUID(album.AlbumUID)
			require.NoError(t, err)
			require.Empty(t, cached.Thumb)

			sub := event.Subscribe("albums.updated")
			t.Cleanup(func() { event.Unsubscribe(sub) })

			require.NoError(t, tc.update(album))
			select {
			case message := <-sub.Receiver:
				assert.Equal(t, event.Data{"entities": []string{album.AlbumUID}}, message.Fields)
			case <-time.After(time.Second):
				t.Fatal("expected an album update")
			}

			updated, err := entity.CachedAlbumByUID(album.AlbumUID)
			require.NoError(t, err)
			require.Contains(t, albumCoverCandidates(t, album), updated.Thumb)

			require.NoError(t, tc.update(album))
			select {
			case <-sub.Receiver:
				t.Fatal("unchanged covers must not publish an update")
			case <-time.After(20 * time.Millisecond):
			}
		})
	}
	t.Run("ManualWithoutAlbum", func(t *testing.T) {
		tx := Db().Begin()
		require.NoError(t, tx.Error)
		previous := swapDbProvider(staticDbProvider{db: tx})
		t.Cleanup(func() {
			swapDbProvider(previous)
			assert.NoError(t, tx.Rollback().Error)
			entity.FlushAlbumCache()
		})

		album := autoCoverAlbum(t, entity.AlbumManual)
		cached, err := entity.CachedAlbumByUID(album.AlbumUID)
		require.NoError(t, err)
		require.Empty(t, cached.Thumb)

		sub := event.Subscribe("albums.updated")
		t.Cleanup(func() { event.Unsubscribe(sub) })

		require.NoError(t, UpdateAlbumManualCovers())
		select {
		case message := <-sub.Receiver:
			require.Contains(t, message.Fields["entities"], album.AlbumUID)
		case <-time.After(time.Second):
			t.Fatal("expected an album update")
		}

		updated, err := entity.CachedAlbumByUID(album.AlbumUID)
		require.NoError(t, err)
		require.Contains(t, albumCoverCandidates(t, album), updated.Thumb)
	})
}
