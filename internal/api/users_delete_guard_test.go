package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/authn"
)

// guardTestContext returns a gin test context and its response recorder.
func guardTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/users", nil)
	return c, w
}

func TestAbortUserDelete(t *testing.T) {
	alice := entity.UserFixtures.Pointer("alice")
	bob := entity.UserFixtures.Pointer("bob")
	friend := entity.UserFixtures.Pointer("friend")
	clusterJWT := &entity.Session{GrantType: authn.GrantJwtBearer.String(), AuthScope: "cluster users"}
	clientUsers := &entity.Session{GrantType: authn.GrantClientCredentials.String(), AuthScope: "cluster users"}

	cases := []struct {
		name    string
		s       *entity.Session
		m       *entity.User
		refused bool
		action  string
	}{
		{"SuperAdminDeletesAdmin", entity.SessionFixtures.Pointer("alice"), bob, false, ""},
		{"AdminDeletesUser", entity.SessionFixtures.Pointer("bob"), friend, false, ""},
		{"AdminDeletesSuperAdmin", entity.SessionFixtures.Pointer("bob"), alice, true, "delete super admin"},
		{"SuperAdminDeletesOwnAccount", entity.SessionFixtures.Pointer("alice"), alice, true, "delete own account"},
		{"AdminDeletesOwnAccount", entity.SessionFixtures.Pointer("bob"), bob, true, "delete own account"},
		{"ClusterJWTDeletesSuperAdmin", clusterJWT, alice, false, ""},
		{"ClientDeletesSuperAdmin", clientUsers, alice, true, "delete super admin"},
		{"ClientDeletesAdmin", clientUsers, bob, false, ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hook := captureAuditLog(t)
			c, w := guardTestContext()

			assert.Equal(t, tc.refused, AbortUserDelete(c, tc.s, tc.m))

			if tc.refused {
				assert.Equal(t, http.StatusForbidden, w.Code)
				require.Len(t, hook.AllEntries(), 1)
				assert.Regexp(t, `^audit: \S+ › session \S* › user › '`+tc.m.UserName+`' › `+tc.action+` › denied$`, hook.LastEntry().Message)
			} else {
				assert.False(t, c.IsAborted())
				assert.Empty(t, hook.AllEntries())
			}
		})
	}
	t.Run("NilUser", func(t *testing.T) {
		c, _ := guardTestContext()
		assert.False(t, AbortUserDelete(c, entity.SessionFixtures.Pointer("bob"), nil))
		assert.False(t, c.IsAborted())
	})
	t.Run("NilSession", func(t *testing.T) {
		c, w := guardTestContext()
		assert.True(t, AbortUserDelete(c, nil, bob))
		assert.Equal(t, http.StatusForbidden, w.Code)
	})
}
