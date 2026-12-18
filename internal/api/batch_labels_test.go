package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestBatchLabelsDeleteEvent checks that a batch delete publishes only the labels it deleted.
func TestBatchLabelsDeleteEvent(t *testing.T) {
	app, router, _ := NewApiTest()
	BatchLabelsDelete(router)

	sub := event.Subscribe("labels.deleted")
	t.Cleanup(func() { event.Unsubscribe(sub) })

	t.Run("OnlyDeleted", func(t *testing.T) {
		label := entity.NewLabel("Batch Delete Event", 0)
		require.NoError(t, label.Create())
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Delete(label).Error) })
		unknown := rnd.GenerateUID(entity.LabelUID)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/labels/delete", fmt.Sprintf(`{"labels": [%q, %q]}`, label.LabelUID, unknown))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, i18n.Msg(i18n.MsgLabelsDeleted), gjson.Get(r.Body.String(), "message").String())

		var stored entity.Label
		require.NoError(t, entity.UnscopedDb().Where("label_uid = ?", label.LabelUID).First(&stored).Error)
		assert.True(t, stored.Deleted())

		select {
		case msg := <-sub.Receiver:
			assert.Equal(t, []string{label.LabelUID}, msg.Fields["entities"])
		case <-time.After(2 * time.Second):
			t.Fatal("expected one labels.deleted event")
		}
	})
	t.Run("NoneDeleted", func(t *testing.T) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/batch/labels/delete", fmt.Sprintf(`{"labels": [%q, "not a label"]}`, rnd.GenerateUID(entity.LabelUID)))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, i18n.Msg(i18n.MsgLabelsDeleted), gjson.Get(r.Body.String(), "message").String())

		select {
		case msg := <-sub.Receiver:
			t.Fatalf("unexpected event: %s %v", msg.Name, msg.Fields)
		case <-time.After(200 * time.Millisecond):
		}
	})
}
