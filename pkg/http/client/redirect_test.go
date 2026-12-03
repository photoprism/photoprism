package client

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNoRedirect(t *testing.T) {
	t.Run("ErrUseLastResponse", func(t *testing.T) {
		assert.ErrorIs(t, NoRedirect(nil, nil), http.ErrUseLastResponse)
	})
	t.Run("NotFollowed", func(t *testing.T) {
		hits := &atomic.Int32{}
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
		defer target.Close()

		server := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
		defer server.Close()

		c := &http.Client{CheckRedirect: NoRedirect}
		resp, err := c.Get(server.URL)
		require.NoError(t, err)
		DrainAndClose(resp)

		assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
		assert.Equal(t, target.URL, resp.Header.Get("Location"))
		assert.Equal(t, int32(0), hits.Load())
	})
}
