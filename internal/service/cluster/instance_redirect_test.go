package cluster

import (
	"errors"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstanceRedirect(t *testing.T) {
	const nodeUUID = "01997832-3b75-77e4-8b7d-b683aa405f3b"

	request := func(rawUrl string) *http.Request {
		u, err := url.Parse(rawUrl)
		require.NoError(t, err)
		return &http.Request{URL: u}
	}

	t.Run("NotRedirect", func(t *testing.T) {
		assert.NoError(t, InstanceRedirect(nodeUUID, "https://node.example.com/api/v1/users", nil))

		for _, status := range []int{http.StatusOK, http.StatusNoContent, http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway} {
			assert.NoError(t, InstanceRedirect(nodeUUID, "https://node.example.com/api/v1/users", &http.Response{StatusCode: status}))
		}
	})
	t.Run("Redirect", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusPermanentRedirect,
			Header:     http.Header{"Location": {"https://user:pass@other.example.com/api/v1/users?auth_id=abc123#frag"}},
			Request:    request("http://node.example.com/api/v1/users?auth_id=abc123&count=1000"),
		}

		err := InstanceRedirect(nodeUUID, "http://node.example.com/api/v1/users?auth_id=abc123&count=1000", resp)

		var redirectErr *InstanceRedirectError
		require.True(t, errors.As(err, &redirectErr))
		assert.Equal(t, nodeUUID, redirectErr.NodeUUID)
		assert.Equal(t, "http://node.example.com/api/v1/users?***", redirectErr.Url)
		assert.Equal(t, "https://other.example.com/api/v1/users?***", redirectErr.Location)
		assert.Equal(t, "node "+nodeUUID+" redirects http://node.example.com/api/v1/users?*** to https://other.example.com/api/v1/users?*** (status 308), set its advertise URL to the URL the instance serves", err.Error())
		assert.NotContains(t, err.Error(), "abc123")
		assert.NotContains(t, err.Error(), "pass")
	})
	t.Run("NoLocation", func(t *testing.T) {
		err := InstanceRedirect(nodeUUID, "https://node.example.com/api/v1/users/us7ndzmxlhhojlie", &http.Response{StatusCode: http.StatusFound, Header: http.Header{}})

		var redirectErr *InstanceRedirectError
		require.True(t, errors.As(err, &redirectErr))
		assert.Empty(t, redirectErr.Location)
		assert.Equal(t, "node "+nodeUUID+" answers https://node.example.com/api/v1/users/us7ndzmxlhhojlie with a redirect (status 302), set its advertise URL to the URL the instance serves", err.Error())
	})
}

func TestInstanceRedirectError_Error(t *testing.T) {
	t.Run("RedactsFields", func(t *testing.T) {
		err := &InstanceRedirectError{ //nolint:gosec // test URL
			NodeUUID:   "01997832-3b75-77e4-8b7d-b683aa405f3b",
			Url:        "https://admin:secret@node.example.com/api/v1/users",
			Location:   "https://node.example.com/login?token=abc123",
			StatusCode: http.StatusFound,
		}

		msg := err.Error()
		assert.NotContains(t, msg, "secret")
		assert.NotContains(t, msg, "abc123")
		assert.Contains(t, msg, "(status 302)")
	})
}
