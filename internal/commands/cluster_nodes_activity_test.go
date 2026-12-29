package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/service/cluster"
	reg "github.com/photoprism/photoprism/internal/service/cluster/registry"
)

// TestClusterNodes_Activity checks what the commands that change a cluster node record.
func TestClusterNodes_Activity(t *testing.T) {
	c := setPortalForTest(t)
	requireTestDb(t)

	regy, err := reg.NewClientRegistryWithConfig(c)
	require.NoError(t, err)

	n := createTestNode(t, regy, "pp-activity", cluster.RoleInstance)
	node, err := regy.FindByNodeUUID(n.UUID)
	require.NoError(t, err)

	log := activitytest.Start(t)

	// run runs a command and returns its only entry.
	run := func(cmd *cli.Command, args ...string) activitytest.Event {
		require.NoError(t, cmd.Action(newCommandContext(t, cmd, args...)))
		reopenConnection()
		return log.One(activity.ChannelAccount, activity.ActionClient)
	}

	e := run(ClusterNodesModCommand, "--display-name=Activity", "--yes", "pp-activity")
	assert.Equal(t, []any{"cli", "update", "pp-activity"}, []any{e.Source, e.Values["op"], e.Values["client"]})
	assert.Equal(t, map[string]any{"DisplayName": map[string]any{"changed": true}}, e.Targets[node.ClientID])

	_, err = runPortalRotate("--secret", "--db=false", "--yes", "pp-activity")
	require.NoError(t, err)
	reopenConnection()
	e = log.One(activity.ChannelAccount, activity.ActionClient)
	assert.Contains(t, e.Targets[node.ClientID], "ClientSecret")

	e = run(ClusterNodesRemoveCommand, "--yes", "pp-activity")
	assert.Equal(t, []any{"delete", "pp-activity"}, []any{e.Values["op"], e.Values["client"]})
}
