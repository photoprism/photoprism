package hub

import (
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/form"
)

func TestNewFeedback(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		feedback := NewFeedback("xxx", "zqkunt22r0bewti9", "test", "test")
		assert.Equal(t, "xxx", feedback.ClientVersion)
		assert.Equal(t, "zqkunt22r0bewti9", feedback.ClientSerial)
	})
}

func TestSendFeedback(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := NewConfig("test", "testdata/new.yml", "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")

		feedback := Feedback{
			Category:      "Bug Report",
			Subject:       "",
			Message:       "I found a new bug",
			UserName:      "Test User",
			UserEmail:     "test@example.com",
			UserAgent:     "",
			ApiKey:        "123456",
			ClientVersion: "test",
			ClientOS:      "linux",
			ClientArch:    "amd64",
			ClientCPU:     2,
		}

		feedbackForm, formErr := form.NewFeedback(feedback)

		if formErr != nil {
			t.Fatal(formErr)
		}

		sendErr := c.SendFeedback(feedbackForm)
		assert.Error(t, sendErr)

		if Disabled() {
			assert.EqualError(t, sendErr, "unable to send feedback (service disabled)")
		}
	})
}

func TestSendFeedback_CloseResponse(t *testing.T) {
	frm, err := form.NewFeedback(Feedback{Category: "Bug Report", Message: "I found a new bug", UserEmail: "test@example.com"})
	require.NoError(t, err)

	for name, status := range map[string]int{"Success": http.StatusOK, "Redirect": http.StatusTemporaryRedirect, "NotFound": http.StatusNotFound, "ServerError": http.StatusInternalServerError} {
		t.Run(name, func(t *testing.T) {
			conns := newConnCountServer(t, status, `{}`)
			c := NewConfig("test", filepath.Join(t.TempDir(), "hub.yml"), "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")
			c.Key = "f60f5b25d59c397989e3cd374f81cdd7710a4fca"

			for range 2 {
				sendErr := c.SendFeedback(frm)

				if status < 300 {
					require.NoError(t, sendErr)
				} else {
					require.Error(t, sendErr)
					assert.ErrorContains(t, sendErr, fmt.Sprintf("(error %d)", status))
				}
			}

			assert.Equal(t, int32(1), conns.Load())
		})
	}
}

func TestSendFeedback_Redirect(t *testing.T) {
	frm, err := form.NewFeedback(Feedback{Category: "Bug Report", Message: "I found a new bug", UserEmail: "test@example.com"})
	require.NoError(t, err)

	hits := newRedirectServer(t)
	c := NewConfig("test", filepath.Join(t.TempDir(), "hub.yml"), "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")
	c.Key = "f60f5b25d59c397989e3cd374f81cdd7710a4fca"

	sendErr := c.SendFeedback(frm)
	require.Error(t, sendErr)
	assert.ErrorContains(t, sendErr, fmt.Sprintf("(error %d)", http.StatusTemporaryRedirect))
	assert.Equal(t, int32(0), hits.Load())
}

func TestSendFeedback_SentOnce(t *testing.T) {
	frm, err := form.NewFeedback(Feedback{Category: "Bug Report", Message: "I found a new bug", UserEmail: "test@example.com"})
	require.NoError(t, err)

	flaky := newFlakyServer(t, requestAttempts)
	c := NewConfig("test", filepath.Join(t.TempDir(), "hub.yml"), "zqkunt22r0bewti9", "test", "PhotoPrism/Test", "test")
	c.Key = "f60f5b25d59c397989e3cd374f81cdd7710a4fca"

	sendErr := c.SendFeedback(frm)
	require.Error(t, sendErr)
	assert.NotContains(t, sendErr.Error(), "ContentLength")

	bodies := flaky.Bodies()
	require.Len(t, bodies, 1)
	assert.Contains(t, bodies[0], "I found a new bug")
}
