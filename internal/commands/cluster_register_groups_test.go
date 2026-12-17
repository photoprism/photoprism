package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/service/cluster"
)

// setGroupConfigForTest declares a group admission config for the local node during a test.
func setGroupConfigForTest(t *testing.T, conf *config.Config) {
	t.Helper()

	o := conf.Options()
	prevGroups, prevRoles, prevFullView := o.ClusterAllowGroups, o.ClusterAllowGroupRoles, o.ClusterGroupsFullView

	t.Cleanup(func() {
		o.ClusterAllowGroups, o.ClusterAllowGroupRoles, o.ClusterGroupsFullView = prevGroups, prevRoles, prevFullView
	})

	o.ClusterAllowGroups = []string{"Media-Acme"}
	o.ClusterAllowGroupRoles = []string{"Media-Acme-Admin=admin", "Media-All=default"}
	o.ClusterGroupsFullView = true
}

// assertGroupConfig checks that the request declares the config of setGroupConfigForTest.
func assertGroupConfig(t *testing.T, req cluster.RegisterRequest) {
	t.Helper()

	assert.Equal(t, []string{"media-acme", "media-acme-admin"}, req.AllowGroups)
	assert.Equal(t, map[string]string{"media-acme-admin": "admin"}, req.AllowGroupRoles)
	assert.Equal(t, []string{"media-all"}, req.DefaultRoleGroups)
	assert.True(t, req.GroupsFullView)
}

// newRegisterRecorder returns the URL of a Portal that records the last registration request.
func newRegisterRecorder(t *testing.T) (portalURL string, last *cluster.RegisterRequest) {
	t.Helper()

	last = &cluster.RegisterRequest{}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == portalRegisterPath {
			*last = cluster.RegisterRequest{}
			_ = json.NewDecoder(r.Body).Decode(last)
		}

		servePortalRequest(w, r)
	}))

	t.Cleanup(ts.Close)

	return ts.URL, last
}

func TestIsLocalNode(t *testing.T) {
	conf := get.Config()
	setNodeCredentials(t, conf, "pp-local-node", "", "")

	assert.True(t, isLocalNode(conf, "pp-local-node"))
	assert.True(t, isLocalNode(conf, "PP Local Node"))
	assert.False(t, isLocalNode(conf, "pp-local-node-2"))
	assert.False(t, isLocalNode(conf, "0198f2c4-7d3a-7c51-9b0e-5a1c2d3e4f60"))
	assert.False(t, isLocalNode(conf, ""))
}

func TestLocalNodeCredentials(t *testing.T) {
	conf := get.Config()

	// The secret file of the shared config folder takes precedence over the option.
	previousPath := conf.Options().ConfigPath
	t.Cleanup(func() { conf.Options().ConfigPath = previousPath })
	conf.Options().ConfigPath = t.TempDir()

	t.Run("Success", func(t *testing.T) {
		setNodeCredentials(t, conf, "pp-local-node", cluster.ExampleClientID, cluster.ExampleClientSecret+"\n")

		id, secret, ok := localNodeCredentials(conf, "pp-local-node")
		assert.True(t, ok)
		assert.Equal(t, cluster.ExampleClientID, id)
		assert.Equal(t, cluster.ExampleClientSecret, secret)
	})
	t.Run("OtherNode", func(t *testing.T) {
		setNodeCredentials(t, conf, "pp-local-node", cluster.ExampleClientID, cluster.ExampleClientSecret)

		id, secret, ok := localNodeCredentials(conf, "pp-other-node")
		assert.False(t, ok)
		assert.Empty(t, id)
		assert.Empty(t, secret)
	})
	t.Run("Incomplete", func(t *testing.T) {
		setNodeCredentials(t, conf, "pp-local-node", cluster.ExampleClientID, " \n")
		_, _, ok := localNodeCredentials(conf, "pp-local-node")
		assert.False(t, ok)

		setNodeCredentials(t, conf, "pp-local-node", "", cluster.ExampleClientSecret)
		_, _, ok = localNodeCredentials(conf, "pp-local-node")
		assert.False(t, ok)
	})
}

func TestDeclareLocalGroupConfig(t *testing.T) {
	conf := get.Config()
	setNodeCredentials(t, conf, "pp-local-node", "", "")
	setGroupConfigForTest(t, conf)

	t.Run("LocalInstance", func(t *testing.T) {
		req := cluster.RegisterRequest{NodeName: "pp-local-node", NodeRole: cluster.RoleInstance}
		declareLocalGroupConfig(conf, &req)
		assertGroupConfig(t, req)
	})
	t.Run("NormalizedName", func(t *testing.T) {
		req := cluster.RegisterRequest{NodeName: "PP Local Node", NodeRole: cluster.RoleInstance}
		declareLocalGroupConfig(conf, &req)
		assertGroupConfig(t, req)
	})
	t.Run("OtherName", func(t *testing.T) {
		req := cluster.RegisterRequest{NodeName: "pp-other-node", NodeRole: cluster.RoleInstance}
		declareLocalGroupConfig(conf, &req)
		assert.Equal(t, cluster.RegisterRequest{NodeName: "pp-other-node", NodeRole: cluster.RoleInstance}, req)
	})
	t.Run("NoName", func(t *testing.T) {
		req := cluster.RegisterRequest{NodeRole: cluster.RoleInstance}
		declareLocalGroupConfig(conf, &req)
		assert.Equal(t, cluster.RegisterRequest{NodeRole: cluster.RoleInstance}, req)
	})
	t.Run("Service", func(t *testing.T) {
		req := cluster.RegisterRequest{NodeName: "pp-local-node", NodeRole: cluster.RoleService}
		declareLocalGroupConfig(conf, &req)
		assert.Equal(t, cluster.RegisterRequest{NodeName: "pp-local-node", NodeRole: cluster.RoleService}, req)
	})
}

func TestClusterCommands_GroupConfig(t *testing.T) {
	conf := get.Config()
	setNodeCredentials(t, conf, "pp-local-node", cluster.ExampleClientID, cluster.ExampleClientSecret)
	portalURL, last := newRegisterRecorder(t)

	t.Run("NotDeclared", func(t *testing.T) {
		_, err := RunWithTestContext(ClusterRegisterCommand, []string{"register", "--portal-url=" + portalURL})
		require.NoError(t, err)
		assert.Equal(t, "pp-local-node", last.NodeName)
		assert.Nil(t, last.AllowGroups)
		assert.Nil(t, last.AllowGroupRoles)
		assert.Nil(t, last.DefaultRoleGroups)
		assert.False(t, last.GroupsFullView)
	})

	setGroupConfigForTest(t, conf)

	t.Run("Register", func(t *testing.T) {
		_, err := RunWithTestContext(ClusterRegisterCommand, []string{"register", "--portal-url=" + portalURL})
		require.NoError(t, err)
		assert.Equal(t, "pp-local-node", last.NodeName)
		assertGroupConfig(t, *last)
	})
	t.Run("RegisterDryRun", func(t *testing.T) {
		out, err := RunWithTestContext(ClusterRegisterCommand, []string{"register", "--dry-run", "--json", "--portal-url=" + portalURL})
		require.NoError(t, err)
		assert.Equal(t, `["media-acme","media-acme-admin"]`, gjson.Get(out, "Payload.AllowGroups|@ugly").Raw)
		assert.Equal(t, "admin", gjson.Get(out, "Payload.AllowGroupRoles.media-acme-admin").String())
		assert.Equal(t, `["media-all"]`, gjson.Get(out, "Payload.DefaultRoleGroups|@ugly").Raw)
		assert.True(t, gjson.Get(out, "Payload.GroupsFullView").Bool())
	})
	t.Run("RegisterOtherNode", func(t *testing.T) {
		_, err := RunWithTestContext(ClusterRegisterCommand, []string{"register", "--force", "--name", "pp-other-node", "--portal-url=" + portalURL, "--join-token=" + cluster.ExampleJoinToken})
		require.NoError(t, err)
		assert.Equal(t, "pp-other-node", last.NodeName)
		assert.Nil(t, last.AllowGroups)
		assert.Nil(t, last.AllowGroupRoles)
		assert.Nil(t, last.DefaultRoleGroups)
		assert.False(t, last.GroupsFullView)
	})
	t.Run("RegisterService", func(t *testing.T) {
		_, err := RunWithTestContext(ClusterRegisterCommand, []string{"register", "--role", "service", "--portal-url=" + portalURL})
		require.NoError(t, err)
		assert.Equal(t, cluster.RoleService, last.NodeRole)
		assert.Nil(t, last.AllowGroups)
		assert.Nil(t, last.AllowGroupRoles)
		assert.Nil(t, last.DefaultRoleGroups)
	})
	t.Run("RegisterRotateSecret", func(t *testing.T) {
		_, err := RunWithTestContext(ClusterRegisterCommand, []string{"register", "--rotate-secret", "--portal-url=" + portalURL})
		require.NoError(t, err)
		assert.True(t, last.RotateSecret)
		assertGroupConfig(t, *last)
	})
	t.Run("ObtainCredentials", func(t *testing.T) {
		id, secret, err := obtainClientCredentialsViaRegister(conf, portalURL, cluster.ExampleJoinToken)
		require.NoError(t, err)
		assert.Equal(t, cluster.ExampleClientID, id)
		assert.Equal(t, cluster.ExampleClientSecret, secret)
		assert.Equal(t, "pp-local-node", last.NodeName)
		assertGroupConfig(t, *last)
	})
}
