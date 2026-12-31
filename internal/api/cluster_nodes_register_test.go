package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/oidc"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/server/wellknown"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/internal/service/cluster/provisioner"
	reg "github.com/photoprism/photoprism/internal/service/cluster/registry"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestClusterNodesRegister(t *testing.T) {
	t.Run("FeatureDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.Options().NodeRole = cluster.RoleInstance
		ClusterNodesRegister(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-01"}`)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("ExistingNodeMutationRequiresOAuthToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-auth", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))
		nr, err := regy.RotateSecret(n.UUID)
		assert.NoError(t, err)

		// Join tokens must not mutate existing registrations.
		body := `{"NodeName":"pp-auth","Labels":{"env":"prod"}}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusConflict, r.Code)
		assert.Contains(t, r.Body.String(), "already registered")

		// Existing-node mutations with a valid node access token must succeed.
		token := oauthNodeAccessToken(t, app, router, conf, nr.ClientID, nr.ClientSecret)
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code)
		cleanupRegisterProvisioning(t, conf, r)

		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-auth","RotateSecret":true}`, token)
		assert.Equal(t, http.StatusOK, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
	})
	t.Run("MissingToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		ClusterNodesRegister(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-01"}`)
		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		body := `{"NodeName":"pp-node-big","Labels":{"env":"` + strings.Repeat("a", 300*1024) + `"}}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
	t.Run("ClusterCIDRBlocksClientIPOutsideRange", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		prevClusterCIDR := conf.Options().ClusterCIDR
		t.Cleanup(func() {
			conf.Options().ClusterCIDR = prevClusterCIDR
		})
		conf.Options().ClusterCIDR = "192.0.2.0/24"
		ClusterNodesRegister(router)

		hook := captureAuditLog(t)
		r := AuthenticatedRequestWithBodyAndIP(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-cidr-blocked"}`, "invalid-join-token", "198.51.100.9")
		assert.Equal(t, http.StatusUnauthorized, r.Code)

		// A refusal without a valid join token is audited at debug level only.
		require.NotEmpty(t, hook.AllEntries())
		for _, e := range hook.AllEntries() {
			assert.Equal(t, logrus.DebugLevel, e.Level, e.Message)
		}

		// A valid join token from outside the range is audited as a warning.
		hook.Reset()
		r = AuthenticatedRequestWithBodyAndIP(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-cidr-blocked"}`, cluster.ExampleJoinToken, "198.51.100.9")
		assert.Equal(t, http.StatusUnauthorized, r.Code)

		if e := hook.LastEntry(); assert.NotNil(t, e) {
			assert.Equal(t, logrus.WarnLevel, e.Level, e.Message)
			assert.Contains(t, e.Message, "outside cluster-cidr")
		}
	})
	t.Run("ClusterCIDRAllowsClientIPInRange", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		prevClusterCIDR := conf.Options().ClusterCIDR
		t.Cleanup(func() {
			conf.Options().ClusterCIDR = prevClusterCIDR
		})
		conf.Options().ClusterCIDR = "198.51.100.0/24, 192.0.2.0/24"
		ClusterNodesRegister(router)

		r := AuthenticatedRequestWithBodyAndIP(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-cidr-allowed"}`, cluster.ExampleJoinToken, "192.0.2.42")
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
	})
	t.Run("ClusterCIDRInvalidListFailsClosed", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		prevClusterCIDR := conf.Options().ClusterCIDR
		t.Cleanup(func() {
			conf.Options().ClusterCIDR = prevClusterCIDR
		})
		conf.Options().ClusterCIDR = "192.0.2.0/24,garbage"
		ClusterNodesRegister(router)

		r := AuthenticatedRequestWithBodyAndIP(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-cidr-invalid"}`, cluster.ExampleJoinToken, "192.0.2.42")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("ForbiddenFromCDN", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		req, _ := http.NewRequest(http.MethodPost, "/api/v1/cluster/nodes/register", nil)
		req.Header.Set(header.CdnHost, "edge.example")
		req.Header.Set(header.Auth, header.AuthBearer+" "+cluster.ExampleJoinToken)
		req.Header.Set(header.Accept, "application/json")

		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
	t.Run("CreateNodeWithoutRotateSkipsProvisioner", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Provisioner is independent of the main DB; with MariaDB admin DSN configured
		// it should successfully provision and return 201.
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-01"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		body := r.Body.String()
		assert.Contains(t, body, "\"Database\"")
		assert.Contains(t, body, "\"Secrets\"")
		assert.Contains(t, body, "\"ClientSecret\"")
		assert.Equal(t, "", gjson.Get(body, "Database.Name").String())
		assert.False(t, gjson.Get(body, "AlreadyProvisioned").Bool())
		cleanupRegisterProvisioning(t, conf, r)
	})
	t.Run("CreateNodeRotateDatabaseProvisioned", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// The reported server is the one databases are provisioned on, not the Portal's own.
		origHost, origPort := provisioner.DatabaseHost, provisioner.DatabasePort
		t.Cleanup(func() { provisioner.DatabaseHost, provisioner.DatabasePort = origHost, origPort })
		provisioner.DatabaseHost, provisioner.DatabasePort = "provision-db", 3307

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-rotate","RotateDatabase":true}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		body := r.Body.String()
		assert.NotEqual(t, "", gjson.Get(body, "Database.Name").String())
		assert.NotEqual(t, "", gjson.Get(body, "Database.Password").String())
		assert.Equal(t, "provision-db", gjson.Get(body, "Database.Host").String())
		assert.Equal(t, int64(3307), gjson.Get(body, "Database.Port").Int())
		assert.Contains(t, gjson.Get(body, "Database.DSN").String(), "@tcp(provision-db:3307)/")
		assert.True(t, gjson.Get(body, "AlreadyProvisioned").Bool())
		cleanupRegisterProvisioning(t, conf, r)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)
		stored, err := regy.FindByName("pp-node-rotate")
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, gjson.Get(body, "Database.Name").String(), stored.Database.Name)
			assert.Equal(t, gjson.Get(body, "Database.RotatedAt").String(), stored.Database.RotatedAt)
		}
	})
	t.Run("ExistingNodeRotateSecretKeepsRequestToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-node-rotate-keep", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Put(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		n, err = regy.RotateSecret(n.UUID)
		require.NoError(t, err)

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)

		client := entity.FindClientByUID(n.ClientID)
		require.NotNil(t, client)
		other := entity.NewSession(3600, 0)
		other.SetClient(client)
		require.NoError(t, other.Save())

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-rotate-keep","RotateSecret":true}`, token)
		require.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
		assert.NotEmpty(t, gjson.Get(r.Body.String(), "Secrets.ClientSecret").String())

		_, otherErr := entity.FindSession(other.ID)
		assert.Error(t, otherErr, "other access tokens must be revoked")

		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-rotate-keep"}`, token)
		assert.Equal(t, http.StatusOK, r.Code, "the request token must stay valid")
	})
	t.Run("RenameRotateSecretKeepsRequestToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-node-rename-from", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Put(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		n, err = regy.RotateSecret(n.UUID)
		require.NoError(t, err)

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)

		client := entity.FindClientByUID(n.ClientID)
		require.NotNil(t, client)
		other := entity.NewSession(3600, 0)
		other.SetClient(client)
		require.NoError(t, other.Save())

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-rename-to","RotateSecret":true}`, token)
		require.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
		assert.Equal(t, "pp-node-rename-to", gjson.Get(r.Body.String(), "Node.Name").String())

		_, otherErr := entity.FindSession(other.ID)
		assert.Error(t, otherErr, "other access tokens must be revoked")

		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-rename-to"}`, token)
		assert.Equal(t, http.StatusOK, r.Code, "the request token must stay valid")
	})
	t.Run("ExistingNodeRotateSecretAndDatabase", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-node-rotate-both", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Put(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		n, err = regy.RotateSecret(n.UUID)
		require.NoError(t, err)

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-rotate-both","RotateSecret":true,"RotateDatabase":true}`, token)
		cleanupRegisterProvisioning(t, conf, r)
		require.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())

		body := r.Body.String()
		secret := gjson.Get(body, "Secrets.ClientSecret").String()
		assert.NotEmpty(t, secret)
		assert.NotEmpty(t, gjson.Get(body, "Database.Password").String())
		assert.True(t, gjson.Get(body, "AlreadyProvisioned").Bool())

		stored, err := regy.FindByName("pp-node-rotate-both")
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, stored.Database.Name, gjson.Get(body, "Database.Name").String())
			assert.Equal(t, stored.Database.User, gjson.Get(body, "Database.User").String())
			assert.Equal(t, stored.Database.Driver, gjson.Get(body, "Database.Driver").String())
		}

		client := entity.FindClientByUID(n.ClientID)
		if assert.NotNil(t, client) {
			assert.True(t, client.VerifySecret(secret))
			assert.False(t, client.VerifySecret(n.ClientSecret))
		}
	})
	t.Run("UUIDChangeWithJoinTokenReturnsConflict", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		// Pre-create node with a UUID
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-lock", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))

		// Attempt to change UUID via join token must fail with conflict.
		newUUID := rnd.UUIDv7()
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-lock","NodeUUID":"`+newUUID+`"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusConflict, r.Code)
	})
	t.Run("JoinWithUnclaimedNodeUUID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Config.NodeUUID generates and persists one when unset, so every first join pins a UUID.
		pinned := rnd.UUIDv7()
		body := `{"NodeName":"pp-uuid-pinned","NodeRole":"instance","NodeUUID":"` + pinned + `"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
		assert.Equal(t, pinned, gjson.Get(r.Body.String(), "Node.UUID").String())

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		got, err := regy.FindByNodeUUID(pinned)
		assert.NoError(t, err)
		if assert.NotNil(t, got) {
			assert.Equal(t, "pp-uuid-pinned", got.Name)
		}
	})
	t.Run("JoinWithMalformedNodeUUID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Not a canonical UUID: 36 hex characters with no separators.
		body := `{"NodeName":"pp-uuid-malformed","NodeUUID":"111111111111111111111111111111111111"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("JoinWithDisallowedNodeRole", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// A join creates an OAuth client, so it may only carry a node role.
		body := `{"NodeName":"pp-role-admin","NodeRole":"admin"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusBadRequest, r.Code)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		_, err = regy.FindByName("pp-role-admin")
		assert.Error(t, err)
	})
	t.Run("JoinDefaultsToInstanceRole", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-role-default"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
		assert.Equal(t, cluster.RoleInstance, gjson.Get(r.Body.String(), "Node.Role").String())
	})
	t.Run("NonNodeClientRoleDenied", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// An ordinary OAuth client shares the name space with nodes and is not eligible.
		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-plain-client", Role: "client"}}
		assert.NoError(t, regy.Create(n))
		nr, err := regy.RotateSecret(n.UUID)
		assert.NoError(t, err)

		token := oauthNodeAccessTokenWithScope(t, app, router, conf, nr.ClientID, nr.ClientSecret, "cluster")
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-plain-client"}`, token)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("NodeUUIDClaimedByAnotherNode", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		other := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-uuid-other", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(other))

		own := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-uuid-own", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(own))
		nr, err := regy.RotateSecret(own.UUID)
		assert.NoError(t, err)

		// A node may not name a UUID that belongs to another registration.
		token := oauthNodeAccessToken(t, app, router, conf, nr.ClientID, nr.ClientSecret)
		body := `{"NodeName":"pp-uuid-own","NodeUUID":"` + other.UUID + `","RotateSecret":true}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Empty(t, gjson.Get(r.Body.String(), "Secrets.ClientSecret").String())

		got, err := regy.FindByNodeUUID(other.UUID)
		assert.NoError(t, err)
		if assert.NotNil(t, got) {
			assert.Equal(t, "pp-uuid-other", got.Name)
			assert.Equal(t, other.ClientID, got.ClientID)
		}
	})
	t.Run("JoinWithClaimedNodeUUID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-uuid-joined", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))

		// A join token admits a new node, so a registered UUID is a conflict.
		body := `{"NodeName":"pp-uuid-unused","NodeUUID":"` + n.UUID + `"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusConflict, r.Code)
		assert.Contains(t, r.Body.String(), "already registered")

		got, err := regy.FindByNodeUUID(n.UUID)
		assert.NoError(t, err)
		if assert.NotNil(t, got) {
			assert.Equal(t, "pp-uuid-joined", got.Name)
			assert.Equal(t, n.ClientID, got.ClientID)
		}
	})
	t.Run("JoinWithRetiredNodeUUID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-uuid-retired", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))
		assert.NoError(t, regy.DeleteAllByUUID(n.UUID))

		// A removed registration retires its UUID rather than releasing it, so a later
		// join may not claim that identifier.
		body := `{"NodeName":"pp-uuid-successor","NodeUUID":"` + n.UUID + `"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusConflict, r.Code, "body=%s", r.Body.String())
		assert.Contains(t, r.Body.String(), "already registered")

		// The retired node is not resurrected by the refused request.
		_, err = regy.FindByNodeUUID(n.UUID)
		assert.Error(t, err)
	})
	t.Run("NodeUUIDRetiredByAnotherNode", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		other := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-retired-other", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(other))
		assert.NoError(t, regy.DeleteAllByUUID(other.UUID))

		own := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-retired-own", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(own))
		nr, err := regy.RotateSecret(own.UUID)
		assert.NoError(t, err)

		// A live node may not move onto a retired UUID either.
		token := oauthNodeAccessToken(t, app, router, conf, nr.ClientID, nr.ClientSecret)
		body := `{"NodeName":"pp-retired-own","NodeUUID":"` + other.UUID + `","RotateSecret":true}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusForbidden, r.Code, "body=%s", r.Body.String())

		// Its own registration keeps the UUID it already held.
		got, err := regy.FindByNodeUUID(own.UUID)
		assert.NoError(t, err)
		if assert.NotNil(t, got) {
			assert.Equal(t, own.ClientID, got.ClientID)
		}
	})
	t.Run("OwnNodeUUIDAccepted", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-uuid-self", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))
		nr, err := regy.RotateSecret(n.UUID)
		assert.NoError(t, err)

		// This is what a node reports on every start.
		token := oauthNodeAccessToken(t, app, router, conf, nr.ClientID, nr.ClientSecret)
		body := `{"NodeName":"pp-uuid-self","NodeUUID":"` + n.UUID + `"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
		assert.Equal(t, n.UUID, gjson.Get(r.Body.String(), "Node.UUID").String())
		assert.Equal(t, nr.ClientID, gjson.Get(r.Body.String(), "Node.ClientID").String())
	})
	t.Run("UnclaimedNodeUUIDAccepted", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-uuid-repin", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))
		nr, err := regy.RotateSecret(n.UUID)
		assert.NoError(t, err)

		// A node may move its own registration to a UUID no other node holds.
		token := oauthNodeAccessToken(t, app, router, conf, nr.ClientID, nr.ClientSecret)
		newUUID := rnd.UUIDv7()
		body := `{"NodeName":"pp-uuid-repin","NodeUUID":"` + newUUID + `"}`
		hook := captureAuditLog(t)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
		assert.Equal(t, newUUID, gjson.Get(r.Body.String(), "Node.UUID").String())

		// The change is audited with the node's address, e.g. for a node that cannot keep its UUID.
		var audited bool
		for _, entry := range hook.AllEntries() {
			if strings.Contains(entry.Message, "pp-uuid-repin › change uuid old "+n.UUID+" new "+newUUID) {
				audited = true
				msg := strings.TrimPrefix(entry.Message, event.AuditPrefix)
				assert.NotEmpty(t, event.AuditIP(strings.Split(msg, event.MessageSep)), entry.Message)
			}
		}
		assert.True(t, audited, "expected an audit entry for the UUID change")

		got, err := regy.FindByNodeUUID(newUUID)
		assert.NoError(t, err)
		if assert.NotNil(t, got) {
			assert.Equal(t, n.ClientID, got.ClientID)
		}
	})
	t.Run("AdvertiseUrlHttpAllowed", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// http scheme is allowed for cluster-internal traffic, even on public hostnames.
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-03","AdvertiseUrl":"http://example.com"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
	})
	t.Run("GoodAdvertiseUrlAccepted", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// https is allowed for public host
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-04","AdvertiseUrl":"https://example.com"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)

		// http is allowed for localhost
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-04b","AdvertiseUrl":"http://localhost:2342"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)
	})
	t.Run("SiteUrlValidation", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Reject http SiteUrl for public host
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-05","SiteUrl":"http://example.com"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusBadRequest, r.Code)

		// Accept https SiteUrl
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-06","SiteUrl":"https://photos.example.com"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)

		// Accept a SiteUrl with a base path
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-06b","SiteUrl":"https://app.example.com/i/pp-node-06b/"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code, r.Body.String())
		cleanupRegisterProvisioning(t, conf, r)

		// Reject a SiteUrl with user info, a query or a fragment
		for _, site := range []string{"https://user:secret@photos.example.com", "https://photos.example.com/?a=b", "https://photos.example.com/#frag"} {
			r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-06c","SiteUrl":"`+site+`"}`, cluster.ExampleJoinToken)
			assert.Equal(t, http.StatusBadRequest, r.Code, "site=%q", site)
		}
	})
	t.Run("NormalizeName", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Mixed separators and case should normalize to DNS label
		body := `{"NodeName":"My.Node/Name:Prod"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n, err := regy.FindByName("my-node-name-prod")
		assert.NoError(t, err)
		if assert.NotNil(t, n) {
			assert.Equal(t, "my-node-name-prod", n.Name)
		}
	})
	t.Run("BadName", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Empty nodeName → 400
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":""}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("RotateSecretPersistsAndRespondsOK", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Pre-create a node so the handler takes the existing-node path and rotates the secret before
		// the database ensure. No other test uses its name, and it is not the Monitoring fixture,
		// whose secret the OAuth tests in this package rely on.
		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-rotate-secret", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))
		nodeUUID := n.UUID
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(nodeUUID) })
		n, err = regy.RotateSecret(nodeUUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, n) {
			return
		}

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		body := `{"NodeName":"pp-rotate-secret","RotateSecret":true}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code)
		cleanupRegisterProvisioning(t, conf, r)

		// Secret should have rotated and been persisted even though DB ensure failed.
		n2, err := regy.FindByNodeUUID(nodeUUID)
		assert.NoError(t, err)
		// With client-backed registry, plaintext secret is not persisted; only rotation timestamp is updated.
		if assert.NotNil(t, n2) {
			assert.NotEmpty(t, n2.RotatedAt)
		}
	})
	t.Run("RotateSecretRequiresMatchingNodeClientCredentials", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		victim := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-victim", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(victim))
		victim, err = regy.RotateSecret(victim.UUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, victim) {
			return
		}

		attacker := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-attacker", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(attacker))
		attacker, err = regy.RotateSecret(attacker.UUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, attacker) {
			return
		}

		// Using another node's valid access token must not authorize rotating the victim.
		token := oauthNodeAccessToken(t, app, router, conf, attacker.ClientID, attacker.ClientSecret)
		body := `{"NodeName":"pp-victim","RotateSecret":true}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusConflict, r.Code)
		assert.NotContains(t, r.Body.String(), "\"ClientSecret\"")
		assert.NotContains(t, r.Body.String(), "\"Password\"")
	})
	t.Run("ExistingNodeMutationRequiresWriteScope", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		node := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-scope-check", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(node))
		node, err = regy.RotateSecret(node.UUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, node) {
			return
		}

		client := entity.FindClientByUID(node.ClientID)
		if assert.NotNil(t, client) {
			client.SetScope("metrics")
			assert.NoError(t, client.Save())
		}

		// Tokens that do not include cluster permissions must be denied.
		token := oauthNodeAccessToken(t, app, router, conf, node.ClientID, node.ClientSecret)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-scope-check","SiteUrl":"https://scope.example.com"}`, token)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("RotateDatabaseWithJoinTokenReturnsConflict", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{Name: "pp-node-db-rotate", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-db-rotate","RotateDatabase":true}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusConflict, r.Code)
	})
	t.Run("ExistingNodeSiteUrlPersistsAndRespondsOK", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Pre-create node in registry so handler goes through existing-node path.
		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-node-02", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))

		n, err = regy.RotateSecret(n.UUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, n) {
			return
		}

		// Provisioner is independent; endpoint should respond 200 and persist metadata.
		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-02","SiteUrl":"https://Photos.Example.COM"}`, token)
		assert.Equal(t, http.StatusOK, r.Code)
		cleanupRegisterProvisioning(t, conf, r)

		// Ensure normalized/persisted SiteUrl.
		n2, err := regy.FindByName("pp-node-02")
		assert.NoError(t, err)
		assert.Equal(t, "https://photos.example.com", n2.SiteUrl)
	})
	t.Run("ExistingNodeReportsProvisioningServer", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		origHost, origPort := provisioner.DatabaseHost, provisioner.DatabasePort
		t.Cleanup(func() { provisioner.DatabaseHost, provisioner.DatabasePort = origHost, origPort })
		provisioner.DatabaseHost, provisioner.DatabasePort = "provision-db", 3307

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-node-db-host", Role: cluster.RoleInstance}}
		n.Database = &cluster.NodeDatabase{Name: "cluster_dhost", User: "cluster_uhost", Driver: "mysql"}
		assert.NoError(t, regy.Put(n))
		n, err = regy.RotateSecret(n.UUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, n) {
			return
		}

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-db-host"}`, token)
		assert.Equal(t, http.StatusOK, r.Code)
		body := r.Body.String()
		assert.Equal(t, "cluster_dhost", gjson.Get(body, "Database.Name").String())
		assert.Equal(t, "provision-db", gjson.Get(body, "Database.Host").String())
		assert.Equal(t, int64(3307), gjson.Get(body, "Database.Port").Int())
		assert.Equal(t, "", gjson.Get(body, "Database.Password").String())
	})
	t.Run("ExistingNodeWithoutRotateDoesNotProvisionDatabase", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		// If provisioning is called unexpectedly, this invalid DSN should cause a 409.
		conf.Options().DatabaseProvisionDSN = "invalid-dsn"
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-node-no-provision", Role: cluster.RoleInstance}}
		assert.NoError(t, regy.Put(n))
		n, err = regy.RotateSecret(n.UUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, n) {
			return
		}

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-no-provision","SiteUrl":"https://photos.example.com"}`, token)
		assert.Equal(t, http.StatusOK, r.Code)
		body := r.Body.String()
		assert.False(t, gjson.Get(body, "AlreadyProvisioned").Bool())
		assert.Equal(t, "", gjson.Get(body, "Database.Name").String())
		assert.Equal(t, "", gjson.Get(body, "Database.User").String())
	})
	t.Run("AssignNodeUUIDWhenMissing", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		// Register without nodeUUID; server should assign one (UUID v7 preferred).
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-node-uuid"}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		cleanupRegisterProvisioning(t, conf, r)

		// Response must include Node.UUID and the client identifier the node persists.
		body := r.Body.String()
		assert.NotEmpty(t, gjson.Get(body, "Node.UUID").String())
		assert.NotEmpty(t, gjson.Get(body, "Node.ClientID").String())

		// Verify it is persisted in the registry
		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		n, err := regy.FindByName("pp-node-uuid")
		assert.NoError(t, err)
		if assert.NotNil(t, n) {
			assert.NotEmpty(t, n.UUID)
		}
	})
	t.Run("ThemeHintProvided", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		themeDir := conf.PortalThemePath()
		assert.NoError(t, os.MkdirAll(themeDir, fs.ModeDir))
		assert.NoError(t, os.WriteFile(filepath.Join(themeDir, fs.AppJsFile), []byte("// app\n"), fs.ModeFile))
		assert.NoError(t, os.WriteFile(filepath.Join(themeDir, fs.VersionTxtFile), []byte(" 2.0.0\n"), fs.ModeFile))
		t.Cleanup(func() { _ = os.RemoveAll(themeDir) })

		body := `{"NodeName":"pp-node-theme","Theme":"1.0.0"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusCreated, r.Code)
		assert.Equal(t, "2.0.0", gjson.Get(r.Body.String(), "Theme").String())
		cleanupRegisterProvisioning(t, conf, r)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		assert.NoError(t, err)
		node, err := regy.FindByName("pp-node-theme")
		assert.NoError(t, err)
		if assert.NotNil(t, node) {
			assert.Equal(t, "1.0.0", node.Theme)
		}

		node, err = regy.RotateSecret(node.UUID)
		if !assert.NoError(t, err) || !assert.NotNil(t, node) {
			return
		}
		token := oauthNodeAccessToken(t, app, router, conf, node.ClientID, node.ClientSecret)

		body = `{"NodeName":"pp-node-theme","Theme":"2.0.0"}`
		r2 := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r2.Code)
		assert.Equal(t, "2.0.0", gjson.Get(r2.Body.String(), "Theme").String())
		cleanupRegisterProvisioning(t, conf, r2)
	})
}

func cleanupRegisterProvisioning(t *testing.T, conf *config.Config, r *httptest.ResponseRecorder) {
	t.Helper()

	if r.Code != http.StatusOK && r.Code != http.StatusCreated {
		return
	}

	var resp cluster.RegisterResponse
	if err := json.Unmarshal(r.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal register response: %v", err)
	}

	if !resp.AlreadyProvisioned {
		return
	}

	name := resp.Database.Name
	user := resp.Database.User

	if conf != nil && (name == "" || user == "") && resp.Node.Name != "" && resp.Node.UUID != "" {
		genName, genUser, _ := provisioner.GenerateCredentials(conf, resp.Node.UUID, resp.Node.Name)
		if name == "" {
			name = genName
		}
		if user == "" {
			user = genUser
		}
	}

	if name == "" && user == "" {
		return
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := provisioner.DropCredentials(ctx, name, user); err != nil {
			t.Fatalf("drop credentials for %s/%s: %v", name, user, err)
		}
	})
}

func AuthenticatedRequestWithBodyAndIP(r http.Handler, method, path, body string, authToken string, clientIP string) *httptest.ResponseRecorder {
	reader := strings.NewReader(body)
	req, _ := http.NewRequest(method, path, reader)
	req.RemoteAddr = clientIP + ":12345"
	header.SetAuthorization(req, authToken)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	return w
}

func oauthNodeAccessToken(t testing.TB, app http.Handler, router *gin.RouterGroup, conf *config.Config, clientID, clientSecret string) string {
	return oauthNodeAccessTokenWithScope(t, app, router, conf, clientID, clientSecret, "cluster")
}

func oauthNodeAccessTokenWithScope(t testing.TB, app http.Handler, router *gin.RouterGroup, conf *config.Config, clientID, clientSecret, scope string) string {
	t.Helper()

	prevAuthMode := conf.AuthMode()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() {
		conf.SetAuthMode(prevAuthMode)
	})

	OAuthToken(router)

	data := url.Values{
		"grant_type":    {authn.GrantClientCredentials.String()},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"scope":         {scope},
	}

	req, _ := http.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(data.Encode()))
	req.Header.Add(header.ContentType, header.ContentTypeForm)

	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code, "oauth token request failed: %s", w.Body.String())

	return gjson.Get(w.Body.String(), "access_token").String()
}

// TestClusterNodesRegister_RateLimit checks that each request takes one token and the limit applies once they are used.
func TestClusterNodesRegister_RateLimit(t *testing.T) {
	app, router, conf := NewApiTest()
	enablePortalAPIs(t, conf)
	ClusterNodesRegister(router)

	origLimit := limiter.Auth
	t.Cleanup(func() { limiter.Auth = origLimit })
	limiter.Auth = limiter.NewLimit(rate.Every(24*time.Hour), 3)

	for range 3 {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":""}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	}

	hook := captureAuditLog(t)
	event.ResetRateLimitWarnings()
	t.Cleanup(event.ResetRateLimitWarnings)

	for range 2 {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":""}`)
		assert.Equal(t, http.StatusTooManyRequests, r.Code)
	}

	// The first refusal is audited as a warning, and the next one within the interval at debug level.
	entries := hook.AllEntries()
	require.Len(t, entries, 2)
	assert.Equal(t, logrus.WarnLevel, entries[0].Level)
	assert.True(t, strings.HasSuffix(entries[0].Message, "cluster register › rate limit exceeded"), entries[0].Message)
	assert.Equal(t, logrus.DebugLevel, entries[1].Level)
}

// TestBuildPortalLoginURL covers the browser-facing Portal login URL reported
// to nodes at registration: SiteUrl origin + login route, with an absolute
// custom LoginUri returned as-is.
func TestBuildPortalLoginURL(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		_, _, conf := NewApiTest()
		prevSite, prevLogin := conf.Options().SiteUrl, conf.Options().LoginUri
		t.Cleanup(func() { conf.Options().SiteUrl, conf.Options().LoginUri = prevSite, prevLogin })

		conf.Options().SiteUrl = "https://app.example.com/"
		conf.Options().LoginUri = ""
		assert.Equal(t, "https://app.example.com"+conf.LoginUri(), buildPortalLoginURL(conf))
	})
	t.Run("AbsoluteLoginUri", func(t *testing.T) {
		_, _, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		prevLogin := conf.Options().LoginUri
		t.Cleanup(func() {
			conf.Options().LoginUri = prevLogin
			conf.SetAuthMode(config.AuthModePublic)
		})

		conf.Options().LoginUri = "https://sso.example.com/login"
		assert.Equal(t, "https://sso.example.com/login", buildPortalLoginURL(conf))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.Equal(t, "", buildPortalLoginURL(nil))
	})
}

func TestBuildPortalOIDCIssuer(t *testing.T) {
	c := config.NewMinimalTestConfig(t.TempDir())

	for _, tc := range []struct{ name, siteUrl, issuer, want string }{
		{"SiteUrl", "https://portal.example.com", "", "https://portal.example.com/"},
		{"CustomWithSlash", "https://portal.example.com/", "https://login.example.com/", "https://login.example.com/"},
		{"CustomWithoutSlash", "https://portal.example.com/", "https://login.example.com", "https://login.example.com"},
		{"HttpSiteUrl", "http://portal.example.com/", "", ""},
		{"UnusableCustom", "https://portal.example.com/", "https://login.example.com/?tenant=1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.Options().SiteUrl, c.Options().PortalOIDCIssuer = tc.siteUrl, tc.issuer
			assert.Equal(t, tc.want, buildPortalOIDCIssuer(c))

			if tc.want != "" {
				assert.Equal(t, wellknown.NewPortalOpenIDConfiguration(c).Issuer, buildPortalOIDCIssuer(c), "must equal the issuer in discovery")
			}
		})
	}
	t.Run("Nil", func(t *testing.T) {
		assert.Empty(t, buildPortalOIDCIssuer(nil))
	})
}

// TestClusterNodesRegister_PortalOIDCIssuer checks the issuer in the responses to a first join and to a joined node.
func TestClusterNodesRegister_PortalOIDCIssuer(t *testing.T) {
	app, router, conf := NewApiTest()
	enablePortalAPIs(t, conf)
	prevSite, prevIssuer, prevToken := conf.Options().SiteUrl, conf.Options().PortalOIDCIssuer, conf.Options().JoinToken
	t.Cleanup(func() {
		conf.Options().SiteUrl, conf.Options().PortalOIDCIssuer, conf.Options().JoinToken = prevSite, prevIssuer, prevToken
	})
	conf.Options().JoinToken = cluster.ExampleJoinToken
	conf.Options().SiteUrl = "https://portal.example.com/"
	conf.Options().PortalOIDCIssuer = "https://login.example.com"
	ClusterNodesRegister(router)

	regy, err := reg.NewClientRegistryWithConfig(conf)
	require.NoError(t, err)

	nodeUUID := rnd.UUIDv7()
	t.Cleanup(func() { _ = regy.DeleteAllByUUID(nodeUUID) })

	const uri = "/api/v1/cluster/nodes/register"
	body := `{"NodeName":"pp-oidc-issuer","NodeUUID":"` + nodeUUID + `"}`

	r := AuthenticatedRequestWithBody(app, http.MethodPost, uri, body, cluster.ExampleJoinToken)
	require.Equal(t, http.StatusCreated, r.Code, r.Body.String())
	cleanupRegisterProvisioning(t, conf, r)
	assert.Equal(t, "https://login.example.com", gjson.Get(r.Body.String(), "PortalOIDCIssuer").String())

	token := oauthNodeAccessToken(t, app, router, conf, gjson.Get(r.Body.String(), "Node.ClientID").String(), gjson.Get(r.Body.String(), "Secrets.ClientSecret").String())

	for issuer, want := range map[string]string{
		"":                           "https://portal.example.com/",
		"https://login.example.com":  "https://login.example.com",
		"https://login.example.com/": "https://login.example.com/",
		"http://login.example.com/":  "",
	} {
		conf.Options().PortalOIDCIssuer = issuer
		r = AuthenticatedRequestWithBody(app, http.MethodPost, uri, body, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, want, gjson.Get(r.Body.String(), "PortalOIDCIssuer").String(), issuer)
		assert.Equal(t, want != "", gjson.Get(r.Body.String(), "PortalOIDCIssuer").Exists(), issuer)
	}
}

// TestSanitizeAllowGroupRoles validates the lenient registration-time mapping
// sanitizer: malformed keys and non-federatable roles are dropped, not errors.
func TestSanitizeAllowGroupRoles(t *testing.T) {
	t.Run("AcceptsAllInstanceRoles", func(t *testing.T) {
		out := sanitizeAllowGroupRoles(map[string]string{
			"g-admin": "admin", "g-manager": "manager", "g-user": "user",
			"g-contributor": "contributor", "g-viewer": "viewer", "g-guest": "guest",
		})
		assert.Equal(t, map[string]string{
			"g-admin": "admin", "g-manager": "manager", "g-user": "user",
			"g-contributor": "contributor", "g-viewer": "viewer", "g-guest": "guest",
		}, out)
	})
	t.Run("DropsInvalidEntries", func(t *testing.T) {
		out := sanitizeAllowGroupRoles(map[string]string{"a": "cluster_admin", "b": "visitor", "c": "bogus", "   ": "admin"})
		assert.Nil(t, out)
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Nil(t, sanitizeAllowGroupRoles(nil))
	})
}

func TestNodeUUIDClaimedBy(t *testing.T) {
	c := config.TestConfig()
	regy, err := reg.NewClientRegistryWithConfig(c)
	assert.NoError(t, err)

	n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-claimed", Role: cluster.RoleInstance}}
	assert.NoError(t, regy.Create(n))

	t.Run("DifferentClient", func(t *testing.T) {
		assert.True(t, nodeUUIDClaimedBy(n.UUID, rnd.GenerateUID(entity.ClientUID)))
	})
	t.Run("OwnClient", func(t *testing.T) {
		assert.False(t, nodeUUIDClaimedBy(n.UUID, n.ClientID))
	})
	t.Run("Unregistered", func(t *testing.T) {
		assert.False(t, nodeUUIDClaimedBy(rnd.UUIDv7(), ""))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.False(t, nodeUUIDClaimedBy("", ""))
	})
	t.Run("RetiredRecord", func(t *testing.T) {
		// A deleted registration keeps its UUID, so the identifier is still reported as
		// claimed by the record that holds it.
		retired := entity.NewClient()
		retired.ClientName = "pp-claimed-retired"
		retired.NodeUUID = rnd.UUIDv7()
		assert.NoError(t, retired.Create())
		assert.NoError(t, retired.Delete())

		assert.True(t, nodeUUIDClaimedBy(retired.NodeUUID, ""))
		assert.True(t, nodeUUIDClaimedBy(retired.NodeUUID, rnd.GenerateUID(entity.ClientUID)))
		assert.False(t, nodeUUIDClaimedBy(retired.NodeUUID, retired.ClientUID))
	})
	t.Run("DuplicateRecords", func(t *testing.T) {
		// The column is not unique, so a second record sharing the UUID must still be seen
		// even when the newest one belongs to the caller.
		dup := entity.NewClient()
		dup.ClientName = "pp-claimed-dup"
		dup.NodeUUID = n.UUID
		assert.NoError(t, dup.Create())
		t.Cleanup(func() { assert.NoError(t, dup.Delete()) })

		assert.True(t, nodeUUIDClaimedBy(n.UUID, n.ClientID))
		assert.True(t, nodeUUIDClaimedBy(n.UUID, dup.ClientUID))
	})
}

func TestRegisterUUIDConflictError(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		uuid := rnd.UUIDv7()
		assert.Contains(t, registerUUIDConflictError(uuid), uuid)
		assert.Contains(t, registerUUIDConflictError(uuid), "already registered")
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Contains(t, registerUUIDConflictError(""), "already registered")
	})
}

func TestRegisterProvisionError(t *testing.T) {
	t.Run("UnsupportedDriver", func(t *testing.T) {
		code, reason := registerProvisionError(fmt.Errorf("%w: sqlite3", provisioner.ErrUnsupportedDriver))
		assert.Equal(t, http.StatusConflict, code)
		assert.Equal(t, "database auto-provisioning is not supported by the portal database configuration", reason)
	})
	t.Run("NotConfigured", func(t *testing.T) {
		code, reason := registerProvisionError(provisioner.ErrNotConfigured)
		assert.Equal(t, http.StatusConflict, code)
		assert.Equal(t, "database auto-provisioning is not configured on the portal", reason)
	})
	t.Run("Failed", func(t *testing.T) {
		code, reason := registerProvisionError(errors.New("connection failed"))
		assert.Equal(t, http.StatusServiceUnavailable, code)
		assert.Equal(t, "database provisioning failed; check the portal logs", reason)
	})
}

// TestClusterNodesRegister_ProvisionErrors checks the status and reason returned when database provisioning fails.
func TestClusterNodesRegister_ProvisionErrors(t *testing.T) {
	// failProvisioning points the provisioner at an account that cannot log in.
	failProvisioning := func(t *testing.T) {
		driver, dsnValue := provisioner.DatabaseDriver, provisioner.ProvisionDSN
		t.Cleanup(func() { provisioner.DatabaseDriver, provisioner.ProvisionDSN = driver, dsnValue })

		cfg, err := mysql.ParseDSN(dsnValue)
		require.NoError(t, err)

		cfg.User, cfg.Passwd, cfg.Timeout = "pp-provision-test", "not-the-password", 2*time.Second
		provisioner.DatabaseDriver, provisioner.ProvisionDSN = "mysql", cfg.FormatDSN()
	}

	// assertUnavailable checks the status and body of a failed provisioning.
	assertUnavailable := func(t *testing.T, r *httptest.ResponseRecorder) {
		assert.Equal(t, http.StatusServiceUnavailable, r.Code, "body=%s", r.Body.String())
		assert.JSONEq(t, `{"error":"database provisioning failed; check the portal logs"}`, r.Body.String())
	}

	t.Run("FirstJoin", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)
		failProvisioning(t)

		nodeUUID := rnd.UUIDv7()
		body := `{"NodeName":"pp-provision-join","NodeUUID":"` + nodeUUID + `","RotateDatabase":true}`

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assertUnavailable(t, r)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)
		_, err = regy.FindByName("pp-provision-join")
		assert.Error(t, err, "a failed provisioning must not register the node")
		assert.Empty(t, entity.FindClientsByNodeUUID(nodeUUID), "the node uuid must remain free")

		// A retry with the same identifiers reaches provisioning again.
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
		assertUnavailable(t, r)
	})
	t.Run("RotateDatabase", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-provision-rotate", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Put(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		n, err = regy.RotateSecret(n.UUID)
		require.NoError(t, err)

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		failProvisioning(t)

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-provision-rotate","RotateDatabase":true}`, token)
		assertUnavailable(t, r)

		stored, err := regy.FindByName("pp-provision-rotate")
		require.NoError(t, err)
		assert.True(t, stored.Database == nil || stored.Database.Name == "", "database fields must stay unset")
	})
	t.Run("RotateSecretAndDatabase", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-provision-secret", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Put(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		n, err = regy.RotateSecret(n.UUID)
		require.NoError(t, err)

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		failProvisioning(t)

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-provision-secret","RotateSecret":true,"RotateDatabase":true}`, token)
		assertUnavailable(t, r)

		client := entity.FindClientByUID(n.ClientID)
		if assert.NotNil(t, client) {
			assert.True(t, client.VerifySecret(n.ClientSecret), "the current secret must stay valid")
		}
	})
	t.Run("UnsupportedDriver", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		driver := provisioner.DatabaseDriver
		t.Cleanup(func() { provisioner.DatabaseDriver = driver })
		provisioner.DatabaseDriver = "sqlite3"

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-provision-driver","RotateDatabase":true}`, cluster.ExampleJoinToken)
		assert.Equal(t, http.StatusConflict, r.Code)
		assert.JSONEq(t, `{"error":"database auto-provisioning is not supported by the portal database configuration"}`, r.Body.String())

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)
		_, err = regy.FindByName("pp-provision-driver")
		assert.Error(t, err, "the node must not be registered")
	})
}

// TestClusterNodesRegister_IncompleteDatabase checks that a node whose database could not be fully provisioned
// is registered with it, and completes it with a later rotation.
func TestClusterNodesRegister_IncompleteDatabase(t *testing.T) {
	// failAfterCreate makes provisioning fail after the database was created, and returns a func that undoes it.
	failAfterCreate := func(t *testing.T) func() {
		orig := provisioner.ProvisionProxyDSN
		t.Cleanup(func() { provisioner.ProvisionProxyDSN = orig })
		provisioner.ProvisionProxyDSN = "admin:pa?ss=word@tcp(127.0.0.1:6032)"

		return func() { provisioner.ProvisionProxyDSN = orig }
	}

	// dropDatabase removes the provisioned database of a node once the test ends.
	dropDatabase := func(t *testing.T, conf *config.Config, nodeUUID, nodeName string) {
		dbName, dbUser, _ := provisioner.GenerateCredentials(conf, nodeUUID, nodeName)
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = provisioner.DropCredentials(ctx, dbName, dbUser)
		})
	}

	t.Run("FirstJoin", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		if _, err := provisioner.GetDB(context.Background()); err != nil {
			t.Skip("provisioning database is unavailable")
		}

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)

		nodeUUID := rnd.UUIDv7()
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(nodeUUID) })
		dropDatabase(t, conf, nodeUUID, "pp-incomplete-join")
		restore := failAfterCreate(t)

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-incomplete-join","NodeUUID":"`+nodeUUID+`","RotateDatabase":true}`, cluster.ExampleJoinToken)
		require.Equal(t, http.StatusCreated, r.Code, "body=%s", r.Body.String())

		body := r.Body.String()
		secret := gjson.Get(body, "Secrets.ClientSecret").String()
		assert.NotEmpty(t, secret)
		assert.True(t, gjson.Get(body, "Database.Incomplete").Bool())
		assert.Empty(t, gjson.Get(body, "Database.Name").String())
		assert.Empty(t, gjson.Get(body, "Database.User").String())
		assert.Empty(t, gjson.Get(body, "Database.Password").String())
		assert.Empty(t, gjson.Get(body, "Database.DSN").String())
		assert.False(t, gjson.Get(body, "AlreadyProvisioned").Bool())

		n, err := regy.FindByName("pp-incomplete-join")
		require.NoError(t, err)

		dbName, dbUser, _ := provisioner.GenerateCredentials(conf, nodeUUID, "pp-incomplete-join")
		if assert.NotNil(t, n.Database) {
			assert.Equal(t, dbName, n.Database.Name)
			assert.Equal(t, dbUser, n.Database.User)
			assert.Empty(t, n.Database.RotatedAt)
		}

		// Once the cause is resolved, the node completes the database with its own credentials.
		restore()
		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, secret)
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-incomplete-join","RotateDatabase":true}`, token)
		require.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())

		body = r.Body.String()
		assert.False(t, gjson.Get(body, "Database.Incomplete").Bool())
		assert.Equal(t, dbName, gjson.Get(body, "Database.Name").String())
		assert.NotEmpty(t, gjson.Get(body, "Database.Password").String())
		assert.True(t, gjson.Get(body, "AlreadyProvisioned").Bool())

		rotatedAt := gjson.Get(body, "Database.RotatedAt").String()
		assert.NotEmpty(t, rotatedAt)

		stored, err := regy.FindByName("pp-incomplete-join")
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, rotatedAt, stored.Database.RotatedAt)
		}
	})
	t.Run("ExistingNode", func(t *testing.T) {
		app, router, conf := NewApiTest()
		enablePortalAPIs(t, conf)
		conf.Options().JoinToken = cluster.ExampleJoinToken
		ClusterNodesRegister(router)

		if _, err := provisioner.GetDB(context.Background()); err != nil {
			t.Skip("provisioning database is unavailable")
		}

		regy, err := reg.NewClientRegistryWithConfig(conf)
		require.NoError(t, err)

		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-incomplete-node", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Put(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		dropDatabase(t, conf, n.UUID, n.Name)
		n, err = regy.RotateSecret(n.UUID)
		require.NoError(t, err)

		token := oauthNodeAccessToken(t, app, router, conf, n.ClientID, n.ClientSecret)
		failAfterCreate(t)

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", `{"NodeName":"pp-incomplete-node","RotateDatabase":true}`, token)
		assert.Equal(t, http.StatusServiceUnavailable, r.Code, "body=%s", r.Body.String())

		stored, err := regy.FindByName("pp-incomplete-node")
		require.NoError(t, err)

		dbName, dbUser, _ := provisioner.GenerateCredentials(conf, n.UUID, n.Name)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, dbName, stored.Database.Name)
			assert.Equal(t, dbUser, stored.Database.User)
		}
	})
}

func TestCreateJoiningNode(t *testing.T) {
	conf := get.Config()
	regy, err := reg.NewClientRegistryWithConfig(conf)
	require.NoError(t, err)

	driver, dsnValue := provisioner.DatabaseDriver, provisioner.ProvisionDSN
	t.Cleanup(func() { provisioner.DatabaseDriver, provisioner.ProvisionDSN = driver, dsnValue })

	// newNode returns a joining node that is removed when the test ends.
	newNode := func(t *testing.T, name string) *reg.Node {
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: name, Role: cluster.RoleInstance}}
		n.ClientSecret = rnd.ClientSecret()
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		return n
	}

	t.Run("WithDatabase", func(t *testing.T) {
		provisioner.DatabaseDriver, provisioner.ProvisionDSN = "MariaDB", "root:secret@tcp(127.0.0.1:1)/photoprism"
		n := newNode(t, "pp-joining-db")

		require.NoError(t, createJoiningNode(conf, regy, n, true))

		dbName, dbUser, _ := provisioner.GenerateCredentials(conf, n.UUID, n.Name)
		stored, err := regy.FindByNodeUUID(n.UUID)
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, dbName, stored.Database.Name)
			assert.Equal(t, dbUser, stored.Database.User)
			assert.Equal(t, "mariadb", stored.Database.Driver)
			assert.Empty(t, stored.Database.RotatedAt)
		}
	})
	t.Run("WithoutDatabase", func(t *testing.T) {
		n := newNode(t, "pp-joining-nodb")

		require.NoError(t, createJoiningNode(conf, regy, n, false))

		stored, err := regy.FindByNodeUUID(n.UUID)
		require.NoError(t, err)
		assert.True(t, stored.Database == nil || stored.Database.Name == "")
	})
	t.Run("UnsupportedDriver", func(t *testing.T) {
		provisioner.DatabaseDriver, provisioner.ProvisionDSN = "sqlite3", "root:secret@tcp(127.0.0.1:1)/photoprism"
		n := newNode(t, "pp-joining-driver")

		assert.ErrorIs(t, createJoiningNode(conf, regy, n, true), provisioner.ErrUnsupportedDriver)
		assert.Empty(t, entity.FindClientsByNodeUUID(n.UUID), "no record may be created")
	})
	t.Run("NotConfigured", func(t *testing.T) {
		provisioner.DatabaseDriver, provisioner.ProvisionDSN = "mysql", ""
		n := newNode(t, "pp-joining-dsn")

		assert.ErrorIs(t, createJoiningNode(conf, regy, n, true), provisioner.ErrNotConfigured)
		assert.Empty(t, entity.FindClientsByNodeUUID(n.UUID), "no record may be created")
	})
	t.Run("ExistingUUID", func(t *testing.T) {
		first := newNode(t, "pp-joining-first")
		require.NoError(t, createJoiningNode(conf, regy, first, false))

		second := newNode(t, "pp-joining-second")
		second.UUID = first.UUID

		assert.ErrorIs(t, createJoiningNode(conf, regy, second, false), reg.ErrIdentifierMismatch)
	})
}

func TestPersistJoinedDatabase(t *testing.T) {
	conf := get.Config()
	regy, err := reg.NewClientRegistryWithConfig(conf)
	require.NoError(t, err)

	t.Run("Success", func(t *testing.T) {
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-persist-joined", Role: cluster.RoleInstance}}
		n.ClientSecret = rnd.ClientSecret()
		n.Database = &cluster.NodeDatabase{Name: "cluster_djoined", User: "cluster_ujoined", Driver: "mysql"}
		require.NoError(t, regy.Create(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })

		secret := n.ClientSecret
		n.Database.RotatedAt = nowRFC3339()
		persistJoinedDatabase("127.0.0.1", regy, n)

		assert.Equal(t, secret, n.ClientSecret)

		stored, err := regy.FindByName(n.Name)
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, n.Database.RotatedAt, stored.Database.RotatedAt)
		}

		client := entity.FindClientByUID(n.ClientID)
		if assert.NotNil(t, client) {
			assert.True(t, client.VerifySecret(secret))
		}
	})
	t.Run("Error", func(t *testing.T) {
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-persist-joined-a", Role: cluster.RoleInstance}}
		other := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-persist-joined-b", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Create(n))
		require.NoError(t, regy.Create(other))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID); _ = regy.DeleteAllByUUID(other.UUID) })

		// A client ID of another record makes the update fail, and neither record changes.
		n.ClientID = other.ClientID
		n.Database = &cluster.NodeDatabase{Name: "cluster_dmismatch", User: "cluster_umismatch", RotatedAt: nowRFC3339()}
		persistJoinedDatabase("127.0.0.1", regy, n)

		for _, uuid := range []string{n.UUID, other.UUID} {
			stored, err := regy.FindByNodeUUID(uuid)
			require.NoError(t, err)
			assert.True(t, stored.Database == nil || stored.Database.Name == "", uuid)
		}
	})
}

func TestPurgeJoinedNode(t *testing.T) {
	conf := get.Config()
	regy, err := reg.NewClientRegistryWithConfig(conf)
	require.NoError(t, err)

	t.Run("Success", func(t *testing.T) {
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-purge-joined", Role: cluster.RoleInstance}}
		require.NoError(t, regy.Create(n))

		client := entity.FindClientByUID(n.ClientID)
		require.NotNil(t, client)
		_, err := client.NewSecret()
		require.NoError(t, err)
		sess := entity.NewSession(3600, 0)
		sess.SetClient(client)
		require.NoError(t, sess.Save())

		purgeJoinedNode("127.0.0.1", n)

		assert.Empty(t, entity.FindClientsByNodeUUID(n.UUID))
		assert.Nil(t, entity.FindPassword(n.ClientID))
		_, sessErr := entity.FindSession(sess.ID)
		assert.Error(t, sessErr)
		_, err = regy.FindByName(n.Name)
		assert.Error(t, err)
	})
	t.Run("UnknownClient", func(t *testing.T) {
		assert.NotPanics(t, func() {
			purgeJoinedNode("127.0.0.1", &reg.Node{Node: cluster.Node{Name: "pp-purge-unknown", ClientID: "cs5gfen1bgxz0000"}})
		})
	})
	t.Run("Nil", func(t *testing.T) {
		assert.NotPanics(t, func() { purgeJoinedNode("127.0.0.1", nil) })
	})
}

func TestRecordIncompleteDatabase(t *testing.T) {
	conf := get.Config()
	regy, err := reg.NewClientRegistryWithConfig(conf)
	require.NoError(t, err)

	creds := provisioner.Credentials{Name: "cluster_dincomplete", User: "cluster_uincomplete", Driver: "mysql"}
	incomplete := fmt.Errorf("%w: grant failed", provisioner.ErrIncomplete)

	// newNode registers a node without a database.
	newNode := func(t *testing.T, name string) *reg.Node {
		n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: name, Role: cluster.RoleInstance}}
		require.NoError(t, regy.Put(n))
		t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })
		return n
	}

	t.Run("Success", func(t *testing.T) {
		n := newNode(t, "pp-record-incomplete")
		recordIncompleteDatabase("127.0.0.1", regy, n, creds, incomplete)

		stored, err := regy.FindByName(n.Name)
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, creds.Name, stored.Database.Name)
			assert.Equal(t, creds.User, stored.Database.User)
		}
	})
	t.Run("OtherError", func(t *testing.T) {
		n := newNode(t, "pp-record-other")
		recordIncompleteDatabase("127.0.0.1", regy, n, creds, errors.New("connection failed"))

		stored, err := regy.FindByName(n.Name)
		require.NoError(t, err)
		assert.True(t, stored.Database == nil || stored.Database.Name == "")
	})
	t.Run("KeepsRecorded", func(t *testing.T) {
		n := newNode(t, "pp-record-keep")
		n.Database = &cluster.NodeDatabase{Name: "cluster_dexisting", User: "cluster_uexisting"}
		require.NoError(t, regy.Put(n))

		recordIncompleteDatabase("127.0.0.1", regy, n, creds, incomplete)

		stored, err := regy.FindByName(n.Name)
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, "cluster_dexisting", stored.Database.Name)
		}
	})
	t.Run("NilNode", func(t *testing.T) {
		assert.NotPanics(t, func() { recordIncompleteDatabase("127.0.0.1", regy, nil, creds, incomplete) })
	})
}

// TestClusterNodesRegister_GroupConfig covers the declarative per-node group
// config: a registration declares the policy, an admin PATCH pins it against
// re-registration, and clearing the admin override lets the declared config
// repopulate on the next registration.
func TestClusterNodesRegister_GroupConfig(t *testing.T) {
	app, router, conf := NewApiTest()
	enablePortalAPIs(t, conf)
	conf.Options().JoinToken = cluster.ExampleJoinToken
	ClusterNodesRegister(router)
	ClusterUpdateNode(router)

	groupData := func(uuid string) *entity.ClientData {
		client := entity.FindClientByNodeUUID(uuid)
		if client == nil {
			t.Fatalf("client for node %s not found", uuid)
		}
		return client.GetData()
	}

	// A new node declares its group config at join; invalid roles are dropped.
	activityLog := activitytest.Start(t)
	body := `{"NodeName":"pp-groups","AllowGroups":["Media-Acme-Viewer"],"AllowGroupRoles":{"Media-Acme-Admin":"admin","Bad":"cluster_admin"},"GroupsFullView":true}`
	r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, cluster.ExampleJoinToken)
	assert.Equal(t, http.StatusCreated, r.Code, "body=%s", r.Body.String())
	joined := activityLog.One(activity.ChannelAccount, activity.ActionClient)
	assert.Equal(t, []any{"create", "pp-groups", "token"}, []any{joined.Values["op"], joined.Values["client"], joined.Source})
	assert.NotContains(t, joined.JSON(), cluster.ExampleJoinToken)
	cleanupRegisterProvisioning(t, conf, r)

	regy, err := reg.NewClientRegistryWithConfig(conf)
	assert.NoError(t, err)
	n, err := regy.FindByName("pp-groups")
	assert.NoError(t, err)

	t.Run("DeclaredAtJoin", func(t *testing.T) {
		data := groupData(n.UUID)
		assert.Equal(t, []string{"media-acme-viewer"}, data.AllowGroups)
		assert.Equal(t, map[string]string{"media-acme-admin": "admin"}, data.AllowGroupRoles, "non-federatable roles must be dropped")
		assert.True(t, data.GroupsFullView)
		assert.Equal(t, entity.ClientGroupsSrcNode, data.GroupsSrc)
	})

	// Subsequent registrations need the node's own OAuth credentials, and the
	// admin PATCH calls need a session since the token helper switches the
	// test config to password-auth mode.
	nr, err := regy.RotateSecret(n.UUID)
	assert.NoError(t, err)
	token := oauthNodeAccessToken(t, app, router, conf, nr.ClientID, nr.ClientSecret)
	adminToken := AuthenticateAdmin(app, router)

	t.Run("RedeclaredOnReRegister", func(t *testing.T) {
		body := `{"NodeName":"pp-groups","AllowGroups":["Media-Acme-User"]}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
		cleanupRegisterProvisioning(t, conf, r)

		data := groupData(n.UUID)
		assert.Equal(t, []string{"media-acme-user"}, data.AllowGroups)

		// The groups that have access are recorded with their values, and an instance that repeats them is not.
		activityLog.Events()
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, activityLog.Events())
		assert.Empty(t, data.AllowGroupRoles, "a declaration replaces the config wholesale")
		assert.False(t, data.GroupsFullView)
	})
	t.Run("AdminOverrideSurvivesReRegister", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, http.MethodPatch, "/api/v1/cluster/nodes/"+n.UUID,
			`{"AllowGroups":["media-acme-pinned"],"AllowGroupRoles":{"media-acme-pinned":"guest"}}`, adminToken)
		assert.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())

		e := activityLog.One(activity.ChannelAccount, activity.ActionClient)
		assert.Equal(t, []any{"admin", "update"}, []any{e.UserName, e.Values["op"]})
		assert.Equal(t, map[string]any{"old": []any{"media-acme-user"}, "new": []any{"media-acme-pinned"}}, e.Targets[n.ClientID]["allowGroups"])

		body := `{"NodeName":"pp-groups","AllowGroups":["Media-Acme-User"],"GroupsFullView":true}`
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
		cleanupRegisterProvisioning(t, conf, r)

		data := groupData(n.UUID)
		assert.Equal(t, []string{"media-acme-pinned"}, data.AllowGroups, "re-registration must not clobber an admin override")
		assert.Equal(t, map[string]string{"media-acme-pinned": "guest"}, data.AllowGroupRoles)
		assert.False(t, data.GroupsFullView)
		assert.Equal(t, entity.ClientGroupsSrcManual, data.GroupsSrc)
	})
	t.Run("ClearedOverrideRepopulates", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, http.MethodPatch, "/api/v1/cluster/nodes/"+n.UUID,
			`{"AllowGroups":[],"AllowGroupRoles":{},"GroupsFullView":false}`, adminToken)
		assert.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
		assert.Equal(t, "", groupData(n.UUID).GroupsSrc, "a fully cleared manual config must un-pin")

		body := `{"NodeName":"pp-groups","AllowGroups":["Media-Acme-User"]}`
		r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
		cleanupRegisterProvisioning(t, conf, r)

		data := groupData(n.UUID)
		assert.Equal(t, []string{"media-acme-user"}, data.AllowGroups)
		assert.Equal(t, entity.ClientGroupsSrcNode, data.GroupsSrc)
	})
	t.Run("DefaultRole", func(t *testing.T) {
		register := func(body string) *entity.ClientData {
			r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
			require.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
			cleanupRegisterProvisioning(t, conf, r)
			return groupData(n.UUID)
		}
		patch := func(body string) int {
			return AuthenticatedRequestWithBody(app, http.MethodPatch, "/api/v1/cluster/nodes/"+n.UUID, body, adminToken).Code
		}

		declaration := `{"NodeName":"pp-groups","AllowGroups":["Media-Acme-Admin"],"AllowGroupRoles":{"Media-Acme-Admin":"admin"},"DefaultRoleGroups":["Media-Acme"]}`
		roles := map[string]string{"media-acme-admin": "admin", "media-acme": "default"}
		data := register(declaration)
		assert.Equal(t, []string{"media-acme-admin", "media-acme"}, data.AllowGroups)
		assert.Equal(t, roles, data.AllowGroupRoles)
		assert.Equal(t, entity.ClientGroupsSrcNode, data.GroupsSrc)

		// An admin can send the stored map back, but not add the keyword to another group.
		assert.Equal(t, http.StatusBadRequest, patch(`{"AllowGroupRoles":{"media-acme-admin":"default","media-acme":"default"}}`))
		assert.Equal(t, http.StatusBadRequest, patch(`{"AllowGroupRoles":{"media-other":"default"}}`))
		assert.Equal(t, roles, groupData(n.UUID).AllowGroupRoles)
		require.Equal(t, http.StatusOK, patch(`{"AllowGroupRoles":{"media-acme-admin":"manager","media-acme":"default"}}`))
		roles["media-acme-admin"] = "manager"
		assert.Equal(t, roles, groupData(n.UUID).AllowGroupRoles)
		assert.Equal(t, entity.ClientGroupsSrcManual, groupData(n.UUID).GroupsSrc)

		// The pinned config stays while the instance declares the group with the keyword.
		data = register(declaration)
		assert.Equal(t, []string{"media-acme-admin", "media-acme"}, data.AllowGroups)
		assert.Equal(t, roles, data.AllowGroupRoles)

		// Without the declaration, only this mapping is removed.
		data = register(`{"NodeName":"pp-groups","AllowGroups":["Media-Acme"]}`)
		assert.Equal(t, []string{"media-acme-admin"}, data.AllowGroups)
		assert.Equal(t, map[string]string{"media-acme-admin": "manager"}, data.AllowGroupRoles)
		assert.Equal(t, entity.ClientGroupsSrcManual, data.GroupsSrc)

		// The config is still pinned, so declaring the group again does not restore it.
		assert.Equal(t, []string{"media-acme-admin"}, register(declaration).AllowGroups)

		require.Equal(t, http.StatusOK, patch(`{"AllowGroups":[],"AllowGroupRoles":{},"GroupsFullView":false}`))
		assert.Equal(t, []string{"media-acme-user"}, register(`{"NodeName":"pp-groups","AllowGroups":["Media-Acme-User"]}`).AllowGroups)
	})
	t.Run("EmptyDeclarationClears", func(t *testing.T) {
		body := `{"NodeName":"pp-groups"}`
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/cluster/nodes/register", body, token)
		assert.Equal(t, http.StatusOK, r.Code, "body=%s", r.Body.String())
		cleanupRegisterProvisioning(t, conf, r)

		data := groupData(n.UUID)
		assert.Empty(t, data.AllowGroups, "an instance that stops declaring a config clears it")
		assert.Equal(t, "", data.GroupsSrc)
	})
}

func TestApplyRequestGroupConfig(t *testing.T) {
	apply := func(req cluster.RegisterRequest) *reg.Node {
		n := &reg.Node{}
		applyRequestGroupConfig(n, &req)
		assert.Equal(t, entity.ClientGroupsSrcNode, n.GroupsSrc)
		return n
	}

	t.Run("DefaultRoleGroups", func(t *testing.T) {
		n := apply(cluster.RegisterRequest{
			AllowGroups:       []string{"Media-Acme-Admin"},
			AllowGroupRoles:   map[string]string{"Media-Acme-Admin": "admin"},
			DefaultRoleGroups: []string{" Media-Acme ", "media-acme", ""},
		})
		assert.Equal(t, []string{"media-acme-admin", "media-acme"}, n.AllowGroups)
		assert.Equal(t, map[string]string{"media-acme-admin": "admin", "media-acme": "default"}, n.AllowGroupRoles)
	})
	t.Run("OnlyDefaultRoleGroups", func(t *testing.T) {
		n := apply(cluster.RegisterRequest{DefaultRoleGroups: []string{"Media-Acme"}})
		assert.Equal(t, []string{"media-acme"}, n.AllowGroups)
		assert.Equal(t, map[string]string{"media-acme": "default"}, n.AllowGroupRoles)
	})
	t.Run("SpecificRoleWins", func(t *testing.T) {
		n := apply(cluster.RegisterRequest{
			AllowGroups:       []string{"media-acme"},
			AllowGroupRoles:   map[string]string{"MEDIA-ACME": "guest"},
			DefaultRoleGroups: []string{"media-acme"},
		})
		assert.Equal(t, []string{"media-acme"}, n.AllowGroups)
		assert.Equal(t, map[string]string{"media-acme": "guest"}, n.AllowGroupRoles)
	})
	t.Run("SpecificRoleNotAdmitted", func(t *testing.T) {
		// A role alone admits nobody, so the group must not be added either.
		n := apply(cluster.RegisterRequest{
			AllowGroupRoles:   map[string]string{"media-acme": "admin"},
			DefaultRoleGroups: []string{"media-acme"},
		})
		assert.Nil(t, n.AllowGroups)
		assert.Equal(t, map[string]string{"media-acme": "admin"}, n.AllowGroupRoles)
	})
	t.Run("NotInAllowGroupRoles", func(t *testing.T) {
		n := apply(cluster.RegisterRequest{AllowGroupRoles: map[string]string{"media-acme": "default"}})
		assert.Nil(t, n.AllowGroups)
		assert.Nil(t, n.AllowGroupRoles)
	})
	t.Run("None", func(t *testing.T) {
		n := apply(cluster.RegisterRequest{})
		assert.Nil(t, n.AllowGroups)
		assert.Nil(t, n.AllowGroupRoles)
	})
}

// TestValidateAdvertiseURL ensures the validator accepts HTTP and HTTPS for advertise URLs.
func TestValidateAdvertiseURL(t *testing.T) {
	cases := []struct {
		u  string
		ok bool
	}{
		{"https://example.com", true},
		{"http://example.com", true},
		{"http://localhost:2342", true},
		{"http://photoprism.default.svc", true},
		{"http://photoprism.default.svc.cluster.local", true},
		{"http://photoprism.internal", true},
		{"https://127.0.0.1", true},
		{"ftp://example.com", false},
		{"https://", false},
		{"", false},
	}
	for _, c := range cases {
		if got := validateAdvertiseURL(c.u); got != c.ok {
			t.Fatalf("validateAdvertiseURL(%q) = %v, want %v", c.u, got, c.ok)
		}
	}
}

// TestValidateSiteURL enforces HTTPS for non-local site URLs.
func TestValidateSiteURL(t *testing.T) {
	cases := []struct {
		u  string
		ok bool
	}{
		{"https://photos.example.com", true},
		{"http://photos.example.com", false},
		{"http://127.0.0.1:2342", true},
		{"http://127.0.0.2:2342", true},
		{"http://[::1]:2342", true},
		{"http://[0:0:0:0:0:0:0:1]:2342", true},
		{"http://[::ffff:127.0.0.1]:2342", true},
		{"http://[2001:db8::1]:2342", false},
		{"mailto:me@example.com", false},
		{"://bad", false},
		{"https://app.example.com/i/pro-1/", true},
		{"http://localhost:2342/", true},
		{"http://photoprism.internal:2342", true},
		{"https://:443/", false},
		{"http://photoprism.default.svc:2342/photos", true},
		{"https://user:secret@photos.example.com", false},
		{"https://user@photos.example.com", false},
		{"https://@photos.example.com", false},
		{"https://photos.example.com/#frag", false},
		{"https://photos.example.com/#", false},
		{"https://photos.example.com/?a=b", false},
		{"https://photos.example.com/?", false},
	}
	for _, c := range cases {
		if got := validateSiteURL(c.u); got != c.ok {
			t.Fatalf("validateSiteURL(%q) = %v, want %v", c.u, got, c.ok)
		}
	}
}

// TestValidateClusterURL_DerivedCallback checks that the OIDC callback an instance derives from an accepted
// site URL is itself an accepted callback.
func TestValidateClusterURL_DerivedCallback(t *testing.T) {
	sites := []string{
		"https://photos.example.com",
		"https://photos.example.com/",
		"https://app.example.com/i/pro-1/",
		"https://app.example.com:8443/photos",
		"http://127.0.0.1:2342",
		"http://[::1]:2342/",
		"http://photoprism.default.svc.cluster.local/i/pro-2",
	}

	for _, site := range sites {
		require.True(t, validateSiteURL(site), "site=%q", site)

		derived, err := oidc.RedirectURL(site)
		require.NoError(t, err)
		assert.True(t, validateRedirectURI(derived), "derived=%q", derived)
	}
}

func TestValidateClusterURL(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.True(t, validateClusterURL(" https://photos.example.com/base/ ", false))
		assert.True(t, validateClusterURL("https://photos.example.com/cb?tenant=a", true))
		assert.True(t, validateClusterURL("http://photoprism.default.svc:2342/", false))
	})
	t.Run("Query", func(t *testing.T) {
		assert.False(t, validateClusterURL("https://photos.example.com/cb?tenant=a", false))
		assert.False(t, validateClusterURL("https://photos.example.com/cb?", false))
		assert.True(t, validateClusterURL("https://photos.example.com/cb?", true))
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, u := range []string{"", "/relative", "https://", "https://:443/", "ftp://photos.example.com",
			"http://photos.example.com", "https://user@photos.example.com", "https://photos.example.com/#"} {
			assert.False(t, validateClusterURL(u, true), "u=%q", u)
		}
	})
}

func TestClusterJoinTokenValid(t *testing.T) {
	newContext := func(token string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/cluster/nodes/register", nil)

		if token != "" {
			header.SetAuthorization(c.Request, token)
		}

		return c
	}

	t.Run("Success", func(t *testing.T) {
		assert.True(t, clusterJoinTokenValid(newContext(cluster.ExampleJoinToken), " "+cluster.ExampleJoinToken+" "))
	})
	t.Run("WrongToken", func(t *testing.T) {
		assert.False(t, clusterJoinTokenValid(newContext("invalid-join-token"), cluster.ExampleJoinToken))
	})
	t.Run("MissingToken", func(t *testing.T) {
		assert.False(t, clusterJoinTokenValid(newContext(""), cluster.ExampleJoinToken))
	})
	t.Run("NotConfigured", func(t *testing.T) {
		assert.False(t, clusterJoinTokenValid(newContext(cluster.ExampleJoinToken), ""))
		assert.False(t, clusterJoinTokenValid(newContext(""), ""))
	})
}
