package commands

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/internal/service/cluster/provisioner"
	reg "github.com/photoprism/photoprism/internal/service/cluster/registry"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// createTestNode registers a node for the duration of a test and removes it afterwards.
func createTestNode(t *testing.T, regy *reg.ClientRegistry, name, role string) *reg.Node {
	t.Helper()

	n := &reg.Node{Node: cluster.Node{UUID: rnd.UUIDv7(), Name: name, Role: role}}
	assert.NoError(t, regy.Create(n))
	t.Cleanup(func() { _ = regy.DeleteAllByUUID(n.UUID) })

	return n
}

func TestRotateNodeInRegistry(t *testing.T) {
	conf := get.Config()

	regy, err := reg.NewClientRegistryWithConfig(conf)
	assert.NoError(t, err)

	t.Run("RotateSecret", func(t *testing.T) {
		n := createTestNode(t, regy, "pp-rotate-local", cluster.RoleInstance)
		before, err := regy.RotateSecret(n.UUID)
		assert.NoError(t, err)

		resp, err := rotateNodeInRegistry(conf, "pp-rotate-local", false, true)
		assert.NoError(t, err)
		assert.Equal(t, n.UUID, resp.Node.UUID)
		assert.Equal(t, before.ClientID, resp.Node.ClientID)
		assert.True(t, resp.AlreadyRegistered)

		// The reported secret is the one now stored, and the previous one no longer matches.
		if assert.NotNil(t, resp.Secrets) {
			assert.NotEmpty(t, resp.Secrets.ClientSecret)

			client := entity.FindClientByUID(before.ClientID)

			if assert.NotNil(t, client) {
				assert.True(t, client.VerifySecret(resp.Secrets.ClientSecret))
				assert.False(t, client.VerifySecret(before.ClientSecret))
			}
		}
	})
	t.Run("RotatesTheResolvedRecord", func(t *testing.T) {
		n := createTestNode(t, regy, "pp-rotate-target", cluster.RoleInstance)
		target, err := regy.RotateSecret(n.UUID)
		assert.NoError(t, err)

		// A second record sharing the UUID must not receive the new secret, as the rotation
		// addresses the record the name resolved to.
		other := entity.NewClient()
		other.ClientName = "pp-rotate-shadow"
		other.NodeUUID = n.UUID
		assert.NoError(t, other.Create())
		assert.NoError(t, other.SetSecret(cluster.ExampleClientSecret))
		t.Cleanup(func() { _ = other.Delete() })

		resp, err := rotateNodeInRegistry(conf, "pp-rotate-target", false, true)
		assert.NoError(t, err)
		assert.Equal(t, target.ClientID, resp.Node.ClientID)

		if assert.NotNil(t, resp.Secrets) {
			shadow := entity.FindClientByUID(other.ClientUID)

			if assert.NotNil(t, shadow) {
				assert.True(t, shadow.VerifySecret(cluster.ExampleClientSecret))
				assert.False(t, shadow.VerifySecret(resp.Secrets.ClientSecret))
			}
		}
	})
	t.Run("ReportsStoredDatabaseMetadata", func(t *testing.T) {
		n := createTestNode(t, regy, "pp-rotate-db", cluster.RoleInstance)
		n.Database = &cluster.NodeDatabase{Name: "cluster_dtest", User: "cluster_utest", Driver: "mysql", RotatedAt: "2026-09-10T00:00:00Z"}
		assert.NoError(t, regy.Put(n))

		origHost, origPort := provisioner.DatabaseHost, provisioner.DatabasePort
		t.Cleanup(func() { provisioner.DatabaseHost, provisioner.DatabasePort = origHost, origPort })
		provisioner.DatabaseHost, provisioner.DatabasePort = "provision-db", 3307

		// Rotating only the secret still reports what the record holds, as the HTTP path does.
		resp, err := rotateNodeInRegistry(conf, "pp-rotate-db", false, true)
		assert.NoError(t, err)
		assert.Equal(t, "provision-db", resp.Database.Host)
		assert.Equal(t, 3307, resp.Database.Port)
		assert.Equal(t, "cluster_dtest", resp.Database.Name)
		assert.Equal(t, "cluster_utest", resp.Database.User)
		assert.Equal(t, "mysql", resp.Database.Driver)
		assert.True(t, resp.AlreadyProvisioned)
		assert.Empty(t, resp.Database.Password, "a password is reported only when it is rotated")
	})
	t.Run("UnknownNode", func(t *testing.T) {
		_, err := rotateNodeInRegistry(conf, "pp-rotate-missing", false, true)

		if assert.Error(t, err) {
			var exitErr cli.ExitCoder
			assert.ErrorAs(t, err, &exitErr)
			assert.Equal(t, 3, exitErr.ExitCode())
		}
	})
	t.Run("NotANodeClient", func(t *testing.T) {
		// An ordinary OAuth client shares the name space and is not eligible.
		other := entity.NewClient()
		other.ClientName = "pp-rotate-plain"
		assert.NoError(t, other.Create())
		t.Cleanup(func() { _ = other.Delete() })

		_, err := rotateNodeInRegistry(conf, "pp-rotate-plain", false, true)

		if assert.Error(t, err) {
			var exitErr cli.ExitCoder
			assert.ErrorAs(t, err, &exitErr)
			assert.Equal(t, 3, exitErr.ExitCode())
		}
	})
	t.Run("NoRotationRequested", func(t *testing.T) {
		n := createTestNode(t, regy, "pp-rotate-none", cluster.RoleInstance)

		resp, err := rotateNodeInRegistry(conf, "pp-rotate-none", false, false)
		assert.NoError(t, err)
		assert.Nil(t, resp.Secrets)
		assert.Equal(t, n.UUID, resp.Node.UUID)

		// The operator view reports the client identifier so the table can print it.
		assert.NotEmpty(t, resp.Node.ClientID)
	})
}

// setPortalForTest makes the shared config a Portal for the duration of a test.
func setPortalForTest(t *testing.T) *config.Config {
	t.Helper()

	c := get.Config()
	prevEdition, prevRole := c.Options().Edition, c.Options().NodeRole

	t.Cleanup(func() {
		c.Options().Edition, c.Options().NodeRole = prevEdition, prevRole
	})

	c.Options().Edition, c.Options().NodeRole = config.Portal, cluster.RolePortal

	return c
}

// recordCoreConfig reports whether a command initialized its config without a database connection.
func recordCoreConfig(t *testing.T) *atomic.Bool {
	t.Helper()

	var core atomic.Bool

	initCoreConfig := InitCoreConfig
	t.Cleanup(func() { InitCoreConfig = initCoreConfig })

	InitCoreConfig = func(ctx *cli.Context, quiet bool) (*config.Config, error) {
		core.Store(true)
		return initCoreConfig(ctx, quiet)
	}

	return &core
}

// runPortalRotate runs the rotate command with the context of a Portal and returns its output.
func runPortalRotate(args ...string) (string, error) {
	args = append([]string{"rotate"}, args...)
	ctx := NewTestContext(args)
	ctx.App.Metadata["Edition"] = config.Portal

	return RunWithProvidedTestContext(ctx, ClusterNodesRotateCommand, args)
}

// TestClusterNodesRotate_NotPortal verifies that an instance is referred to the register command before
// the config is initialized, which a database connection or a request to the Portal needs.
func TestClusterNodesRotate_NotPortal(t *testing.T) {
	t.Setenv("PHOTOPRISM_CLI", "")

	initConfig, initCoreConfig := InitConfig, InitCoreConfig
	t.Cleanup(func() { InitConfig, InitCoreConfig = initConfig, initCoreConfig })

	unexpected := errors.New("config initialized")
	InitConfig = func(*cli.Context) (*config.Config, error) { return nil, unexpected }
	InitCoreConfig = func(*cli.Context, bool) (*config.Config, error) { return nil, unexpected }

	for name, args := range map[string][]string{
		"Default":         {"--yes", "pp-rotate-instance"},
		"Database":        {"--db", "--yes", "pp-rotate-instance"},
		"Secret":          {"--secret", "--yes", "pp-rotate-instance"},
		"DatabaseSecret":  {"--db", "--secret", "--yes", "pp-rotate-instance"},
		"NotConfirmed":    {"--secret", "pp-rotate-instance"},
		"DryRun":          {"--dry-run", "--secret", "pp-rotate-instance"},
		"NothingSelected": {"--db=false", "--secret=false", "pp-rotate-instance"},
		"NoIdentifier":    {"--secret"},
		"Json":            {"--json", "--secret", "--yes", "pp-rotate-instance"},
		"DeprecatedFlags": {"--portal-url=http://127.0.0.1:9", "--join-token=" + cluster.ExampleJoinToken, "--secret", "--yes", "pp-rotate-instance"},
	} {
		t.Run(name, func(t *testing.T) {
			err := ClusterNodesRotateCommand.Action(newCommandContext(t, ClusterNodesRotateCommand, args...))

			assertExitCode(t, err, 2)
			assert.ErrorIs(t, err, errRotatePortalOnly)
		})
	}

	t.Run("ReferredCommands", func(t *testing.T) {
		msg := errRotatePortalOnly.Error()

		assert.Contains(t, msg, "only available on a Portal node")
		assert.Contains(t, msg, `"photoprism cluster register --rotate-secret --write-config"`)
		assert.Contains(t, msg, `"photoprism cluster register --rotate --write-config"`)

		names := map[string]bool{}

		for _, f := range ClusterRegisterCommand.Flags {
			names["--"+f.Names()[0]] = true
		}

		for _, name := range regexp.MustCompile(`--[a-z-]+`).FindAllString(msg, -1) {
			assert.True(t, names[name], name)
		}
	})
}

// TestClusterNodesRotate_PortalDatabase verifies that a Portal rotates with a database connection.
func TestClusterNodesRotate_PortalDatabase(t *testing.T) {
	setPortalForTest(t)
	core := recordCoreConfig(t)

	_, err := runPortalRotate("--secret", "--yes", "pp-rotate-unknown")

	assertExitCode(t, err, 3)
	assert.False(t, core.Load())
}

// TestClusterNodesRotate_PortalIdentifiers verifies that a Portal finds a node by UUID, client ID and name.
func TestClusterNodesRotate_PortalIdentifiers(t *testing.T) {
	c := setPortalForTest(t)

	regy, err := reg.NewClientRegistryWithConfig(c)
	require.NoError(t, err)

	n := createTestNode(t, regy, "pp-rotate-ids", cluster.RoleInstance)
	node, err := regy.FindByNodeUUID(n.UUID)
	require.NoError(t, err)

	for name, key := range map[string]string{
		"NodeUUID": node.UUID,
		"ClientID": node.ClientID,
		"Name":     "pp-rotate-ids",
		"RawName":  "PP Rotate IDs",
	} {
		t.Run(name, func(t *testing.T) {
			out, runErr := runPortalRotate("--json", "--secret", "--yes", key)
			require.NoError(t, runErr)
			assert.Equal(t, node.UUID, gjson.Get(out, "Node.UUID").String())

			client := entity.FindClientByUID(node.ClientID)
			require.NotNil(t, client)
			assert.True(t, client.VerifySecret(gjson.Get(out, "Secrets.ClientSecret").String()))
		})
	}
	t.Run("DeprecatedFlags", func(t *testing.T) {
		out, runErr := runPortalRotate("--portal-url=http://127.0.0.1:9", "--join-token="+cluster.ExampleJoinToken, "--json", "--secret", "--yes", "pp-rotate-ids")
		require.NoError(t, runErr)
		assert.Equal(t, node.UUID, gjson.Get(out, "Node.UUID").String())
	})
}

// TestClusterNodesRotate_PortalSelection verifies which credentials a Portal rotates for the given flags.
func TestClusterNodesRotate_PortalSelection(t *testing.T) {
	c := setPortalForTest(t)

	regy, err := reg.NewClientRegistryWithConfig(c)
	require.NoError(t, err)

	driver := provisioner.DatabaseDriver
	t.Cleanup(func() { provisioner.DatabaseDriver = driver })
	provisioner.DatabaseDriver = "sqlite3"

	n := createTestNode(t, regy, "pp-rotate-select", cluster.RoleInstance)

	for _, tc := range []struct {
		name     string
		flags    []string
		dryRun   string
		database bool
		secret   bool
	}{
		{"Default", nil, "rotate database credentials for", true, false},
		{"Database", []string{"--db"}, "rotate database credentials for", true, false},
		{"Secret", []string{"--secret"}, "rotate node secret for", false, true},
		{"DatabaseSecret", []string{"--db", "--secret"}, "rotate database credentials and node secret for", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, rotErr := regy.RotateSecret(n.UUID)
			require.NoError(t, rotErr)

			secretRotated := func() bool {
				client := entity.FindClientByUID(before.ClientID)
				require.NotNil(t, client)
				return !client.VerifySecret(before.ClientSecret)
			}

			hook := captureCommandLog(t)

			_, runErr := runPortalRotate(append(slices.Clone(tc.flags), "--dry-run", "pp-rotate-select")...)
			require.NoError(t, runErr)
			assert.Contains(t, migrateLogMessages(hook), "dry-run: would "+tc.dryRun+" 'pp-rotate-select' in the local registry")
			assert.False(t, secretRotated())

			// The unsupported driver fails the database step, which shows that it was requested.
			_, runErr = runPortalRotate(append(slices.Clone(tc.flags), "--yes", "pp-rotate-select")...)

			if tc.database {
				assert.ErrorIs(t, runErr, provisioner.ErrUnsupportedDriver)
				assertExitCode(t, runErr, 2)
			} else {
				assert.NoError(t, runErr)
			}

			assert.Equal(t, tc.secret, secretRotated())
		})
	}
	t.Run("NothingSelected", func(t *testing.T) {
		for _, flag := range []string{"--yes", "--dry-run"} {
			_, runErr := runPortalRotate(flag, "--db=false", "--secret=false", "pp-rotate-select")

			assertExitCode(t, runErr, 2)
			assert.ErrorContains(t, runErr, "nothing to rotate")
		}
	})
	t.Run("NoIdentifier", func(t *testing.T) {
		_, runErr := runPortalRotate("--secret", "--yes")

		assertExitCode(t, runErr, 2)
		assert.ErrorContains(t, runErr, "node id or name is required")
	})
}

// TestClusterNodesRotate_Confirm verifies that a rotation asks for confirmation, exits with a usage error
// when it cannot ask, and replaces the secret once it is confirmed.
func TestClusterNodesRotate_Confirm(t *testing.T) {
	t.Setenv("PHOTOPRISM_CLI", "")

	c := setPortalForTest(t)

	regy, err := reg.NewClientRegistryWithConfig(c)
	require.NoError(t, err)

	n := createTestNode(t, regy, "pp-rotate-confirm", cluster.RoleInstance)
	before, err := regy.RotateSecret(n.UUID)
	require.NoError(t, err)

	secretUnchanged := func() bool {
		client := entity.FindClientByUID(before.ClientID)
		return client != nil && client.VerifySecret(before.ClientSecret)
	}

	t.Run("NoTerminal", func(t *testing.T) {
		_, runErr := runPortalRotate("--secret", "pp-rotate-confirm")

		assertExitCode(t, runErr, 2)
		assert.Contains(t, runErr.Error(), "--yes")
		assert.True(t, secretUnchanged())
	})
	t.Run("AnsweredNo", func(t *testing.T) {
		pipeResetAnswers(t, "n\n")

		_, runErr := runPortalRotate("--secret", "pp-rotate-confirm")

		assert.NoError(t, runErr)
		assert.True(t, secretUnchanged())
	})
	t.Run("AnsweredYes", func(t *testing.T) {
		pipeResetAnswers(t, "y\n")

		_, runErr := runPortalRotate("--secret", "pp-rotate-confirm")

		assert.NoError(t, runErr)
		assert.False(t, secretUnchanged())
	})
	t.Run("YesFlag", func(t *testing.T) {
		before2, rotErr := regy.RotateSecret(n.UUID)
		require.NoError(t, rotErr)

		_, runErr := runPortalRotate("--secret", "--yes", "pp-rotate-confirm")
		require.NoError(t, runErr)

		client := entity.FindClientByUID(before2.ClientID)
		if assert.NotNil(t, client) {
			assert.False(t, client.VerifySecret(before2.ClientSecret))
		}
	})
}

// TestRotateNodeInRegistry_DatabaseErrors checks the exit codes of a failed database credential rotation.
func TestRotateNodeInRegistry_DatabaseErrors(t *testing.T) {
	conf := get.Config()

	regy, err := reg.NewClientRegistryWithConfig(conf)
	require.NoError(t, err)

	// restoreProvisioner restores the provisioner settings a test case changes.
	restoreProvisioner := func(t *testing.T) {
		driver, dsn := provisioner.DatabaseDriver, provisioner.ProvisionDSN
		t.Cleanup(func() { provisioner.DatabaseDriver, provisioner.ProvisionDSN = driver, dsn })
	}

	t.Run("UnsupportedDriver", func(t *testing.T) {
		restoreProvisioner(t)
		provisioner.DatabaseDriver = "sqlite3"

		n := createTestNode(t, regy, "pp-rotate-driver", cluster.RoleInstance)

		_, err := rotateNodeInRegistry(conf, n.Name, true, false)

		require.Error(t, err)
		assert.ErrorIs(t, err, provisioner.ErrUnsupportedDriver)
		assert.Equal(t, 2, ExitCode(err))
	})
	t.Run("ProvisioningFailed", func(t *testing.T) {
		restoreProvisioner(t)
		provisioner.DatabaseDriver = "mysql"
		provisioner.ProvisionDSN = "root:photoprism@tcp(127.0.0.1:1)/photoprism?timeout=2s"

		n := createTestNode(t, regy, "pp-rotate-failed", cluster.RoleInstance)

		resp, err := rotateNodeInRegistry(conf, n.Name, true, false)

		// Remove the credentials if an open admin connection let the rotation succeed.
		if err == nil {
			t.Cleanup(func() { _ = provisioner.DropCredentials(context.Background(), resp.Database.Name, resp.Database.User) })
		}

		require.Error(t, err)
		assert.NotErrorIs(t, err, provisioner.ErrUnsupportedDriver)
		assert.Equal(t, 1, ExitCode(err))
	})
	t.Run("ProvisioningFailedRotatesSecret", func(t *testing.T) {
		restoreProvisioner(t)
		provisioner.DatabaseDriver = "mysql"
		provisioner.ProvisionDSN = "root:photoprism@tcp(127.0.0.1:1)/photoprism?timeout=2s"

		n := createTestNode(t, regy, "pp-rotate-partial", cluster.RoleInstance)
		before, err := regy.RotateSecret(n.UUID)
		require.NoError(t, err)

		resp, err := rotateNodeInRegistry(conf, n.Name, true, true)

		// Remove the credentials if an open admin connection let the rotation succeed.
		if err == nil {
			t.Cleanup(func() { _ = provisioner.DropCredentials(context.Background(), resp.Database.Name, resp.Database.User) })
		}

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Contains(t, err.Error(), "rotated the secret")
		assert.Empty(t, resp.Database.Password)

		if assert.NotNil(t, resp.Secrets) {
			client := entity.FindClientByUID(before.ClientID)
			if assert.NotNil(t, client) {
				assert.True(t, client.VerifySecret(resp.Secrets.ClientSecret))
				assert.False(t, client.VerifySecret(before.ClientSecret))
			}
		}
	})
	t.Run("IncompleteRecordsDatabase", func(t *testing.T) {
		restoreProvisioner(t)
		provisioner.DatabaseDriver = "mysql"

		if _, err := provisioner.GetDB(context.Background()); err != nil {
			t.Skip("provisioning database is unavailable")
		}

		proxyDSN := provisioner.ProvisionProxyDSN
		t.Cleanup(func() { provisioner.ProvisionProxyDSN = proxyDSN })

		n := createTestNode(t, regy, "pp-rotate-incomplete", cluster.RoleInstance)
		dbName, dbUser, _ := provisioner.GenerateCredentials(conf, n.UUID, n.Name)
		t.Cleanup(func() {
			provisioner.ProvisionProxyDSN = proxyDSN
			_ = provisioner.DropCredentials(context.Background(), dbName, dbUser)
		})

		provisioner.ProvisionProxyDSN = "admin:pa?ss=word@tcp(127.0.0.1:6032)"
		_, err := rotateNodeInRegistry(conf, n.Name, true, false)

		require.Error(t, err)
		assert.ErrorIs(t, err, provisioner.ErrIncomplete)

		stored, err := regy.FindByNodeUUID(n.UUID)
		require.NoError(t, err)
		if assert.NotNil(t, stored.Database) {
			assert.Equal(t, dbName, stored.Database.Name)
			assert.Equal(t, dbUser, stored.Database.User)
		}
	})
	t.Run("UnsupportedDriverRotatesSecret", func(t *testing.T) {
		restoreProvisioner(t)
		provisioner.DatabaseDriver = "sqlite3"

		n := createTestNode(t, regy, "pp-rotate-partial-driver", cluster.RoleInstance)

		resp, err := rotateNodeInRegistry(conf, n.Name, true, true)

		require.Error(t, err)
		assert.ErrorIs(t, err, provisioner.ErrUnsupportedDriver)
		assert.Equal(t, 2, ExitCode(err))
		assert.Equal(t, n.UUID, resp.Node.UUID)

		if assert.NotNil(t, resp.Secrets) {
			assert.NotEmpty(t, resp.Secrets.ClientSecret)
		}
	})
}

func TestPrintRotateResult(t *testing.T) {
	resp := cluster.RegisterResponse{
		Node:    cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-print", Role: cluster.RoleInstance},
		Secrets: &cluster.RegisterSecrets{ClientSecret: cluster.ExampleClientSecret},
	}

	withDatabase := resp
	withDatabase.Database = cluster.RegisterDatabase{
		Host: "mariadb", Port: 3306, Name: "cluster_dtest", User: "cluster_utest", Password: "db-password-example",
		DSN: "cluster_utest:dsn-password-example@tcp(mariadb:3306)/cluster_dtest?parseTime=true",
	}

	t.Run("Secret", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		printRotateResult(newCommandContext(t, ClusterNodesRotateCommand), resp)
		out := stdout()

		assert.Contains(t, out, "pp-print")
		assert.Contains(t, out, "WILL NOT BE SHOWN AGAIN")
		assert.Contains(t, out, cluster.ExampleClientSecret)
	})
	t.Run("Json", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		printRotateResult(newCommandContext(t, ClusterNodesRotateCommand, "--json"), resp)
		out := stdout()

		assert.Equal(t, cluster.ExampleClientSecret, gjson.Get(out, "Secrets.ClientSecret").String())
		assert.NotContains(t, out, "WILL NOT BE SHOWN AGAIN")
	})
	t.Run("SecretAndDatabase", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		printRotateResult(newCommandContext(t, ClusterNodesRotateCommand), withDatabase)
		out := stdout()

		assert.Contains(t, out, "WILL NOT BE SHOWN AGAIN")
		assert.Contains(t, out, "Node Client Secret")
		assert.Contains(t, out, cluster.ExampleClientSecret)
		assert.Contains(t, out, "DB Password")
		assert.Contains(t, out, "db-password-example")
		assert.Contains(t, out, "DSN: ")
	})
	t.Run("Database", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		printRotateResult(newCommandContext(t, ClusterNodesRotateCommand), cluster.RegisterResponse{Node: resp.Node, Database: withDatabase.Database})
		out := stdout()

		assert.Contains(t, out, "cluster_utest")
		assert.Contains(t, out, "db-password-example")
		assert.NotContains(t, out, "Node Client Secret")
	})
	t.Run("DatabaseJson", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		printRotateResult(newCommandContext(t, ClusterNodesRotateCommand, "--json"), withDatabase)
		out := stdout()

		assert.Equal(t, cluster.ExampleClientSecret, gjson.Get(out, "Secrets.ClientSecret").String())
		assert.Equal(t, "db-password-example", gjson.Get(out, "Database.Password").String())
		assert.Equal(t, withDatabase.Database.DSN, gjson.Get(out, "Database.DSN").String())
	})
	t.Run("NoCredentials", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		printRotateResult(newCommandContext(t, ClusterNodesRotateCommand), cluster.RegisterResponse{Node: resp.Node})
		out := stdout()

		assert.Contains(t, out, "pp-print")
		assert.NotContains(t, out, "WILL NOT BE SHOWN AGAIN")
	})
}

func TestFinishNodeRotation(t *testing.T) {
	conf := get.Config()
	node := cluster.Node{UUID: rnd.UUIDv7(), Name: "pp-finish", Role: cluster.RoleInstance}
	failed := cli.Exit(errors.New("database step failed"), 1)

	t.Run("SecretRotatedDatabaseFailed", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		resp := cluster.RegisterResponse{Node: node, Secrets: &cluster.RegisterSecrets{ClientSecret: cluster.ExampleClientSecret}}

		err := finishNodeRotation(newCommandContext(t, ClusterNodesRotateCommand), conf, resp, failed, true)

		assert.Same(t, failed, err)
		assert.Contains(t, stdout(), cluster.ExampleClientSecret)
	})
	t.Run("DatabaseRotatedNotSaved", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		resp := cluster.RegisterResponse{Node: node, Database: cluster.RegisterDatabase{User: "cluster_utest", Password: "db-password-example"}}

		err := finishNodeRotation(newCommandContext(t, ClusterNodesRotateCommand), conf, resp, failed, true)

		assert.Same(t, failed, err)
		assert.Contains(t, stdout(), "db-password-example")
	})
	t.Run("NothingIssued", func(t *testing.T) {
		stdout, _ := captureStdio(t)

		err := finishNodeRotation(newCommandContext(t, ClusterNodesRotateCommand), conf, cluster.RegisterResponse{Node: node}, failed, true)

		assert.Same(t, failed, err)
		assert.Empty(t, stdout())
	})
	t.Run("Success", func(t *testing.T) {
		stdout, _ := captureStdio(t)
		resp := cluster.RegisterResponse{Node: node, Secrets: &cluster.RegisterSecrets{ClientSecret: cluster.ExampleClientSecret}}

		hook := captureAuditLog(t)

		assert.NoError(t, finishNodeRotation(newCommandContext(t, ClusterNodesRotateCommand), conf, resp, nil, false))
		assert.Contains(t, stdout(), "pp-finish")
		assert.Contains(t, migrateLogMessages(hook), "rotate node \u203a "+node.UUID+" \u203a secret \u203a succeeded")
	})
}
