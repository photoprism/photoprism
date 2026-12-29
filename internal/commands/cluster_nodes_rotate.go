package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/internal/service/cluster/provisioner"
	reg "github.com/photoprism/photoprism/internal/service/cluster/registry"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/txt"
	"github.com/photoprism/photoprism/pkg/txt/report"
)

// provisionerTimeout bounds a local database credential rotation, and exceeds what
// provisioner.EnsureCredentials budgets across its statements.
const provisionerTimeout = 90 * time.Second

var (
	rotateDatabaseFlag = &cli.BoolFlag{Name: "database", Aliases: []string{"db"}, Usage: "rotate DB credentials"}
	rotateSecretFlag   = &cli.BoolFlag{Name: "secret", Usage: "rotate node secret and revoke its access tokens"}
	rotatePortalURL    = &LocalStringFlag{&cli.StringFlag{Name: "portal-url", Usage: "Portal base `URL` *deprecated*, has no effect", Hidden: true}}
	rotatePortalTok    = &LocalStringFlag{&cli.StringFlag{Name: "join-token", Usage: "Portal access `TOKEN` *deprecated*, has no effect", Hidden: true}}
)

// errRotatePortalOnly refers an instance to the commands that rotate and save its own credentials.
var errRotatePortalOnly = errors.New(`node rotation is only available on a Portal node, to rotate the credentials of this instance, run "photoprism cluster register --rotate-secret --write-config" (secret) or "photoprism cluster register --rotate --write-config" (database)`)

// ClusterNodesRotateCommand rotates a node's credentials through the registry of a Portal.
var ClusterNodesRotateCommand = &cli.Command{
	Name:      "rotate",
	Usage:     "Rotates the database credentials and/or secret of a node",
	ArgsUsage: "<id|name>",
	Flags: append([]cli.Flag{
		DryRunFlag("preview rotation without replacing any credentials"),
		rotateDatabaseFlag,
		rotateSecretFlag,
		rotatePortalURL,
		rotatePortalTok,
		YesFlag(),
	}, report.CliFlags...),
	Hidden: true, // Required for cluster-management only.
	Action: clusterNodesRotateAction,
}

// rotateNodeInRegistry rotates a node's secret and database credentials through the local
// registry, and reports the result with the operator exposure policy. The Portal-only fields
// of a register response (JWKS and login URLs, the theme hint) do not apply here.
func rotateNodeInRegistry(conf *config.Config, name string, rotateDatabase, rotateSecret bool) (cluster.RegisterResponse, error) {
	resp := cluster.RegisterResponse{UUID: conf.ClusterUUID(), ClusterCIDR: conf.ClusterCIDR()}

	regy, err := reg.NewClientRegistryWithConfig(conf)

	if err != nil {
		return resp, cli.Exit(err, 1)
	}

	n, err := regy.FindByName(name)

	if err != nil || n == nil {
		return resp, cli.Exit(fmt.Errorf("node %s is not registered", clean.LogQuote(name)), 3)
	}

	// The registry shares its name space with ordinary OAuth clients, so only a node
	// registration is eligible.
	if role := cluster.NormalizeNodeRole(n.Role); n.UUID == "" || (role != cluster.RoleInstance && role != cluster.RoleService) {
		return resp, cli.Exit(fmt.Errorf("%s is not a cluster node", clean.LogQuote(name)), 3)
	}

	defer activity.TrackClient(ActivityActor(), n.ClientID).Record(0)

	// The secret is rotated first, so it is replaced even if the database step fails.
	if rotateSecret {
		rotated, rotateErr := regy.RotateSecretByClientID(n.ClientID)

		if rotateErr != nil {
			return resp, cli.Exit(fmt.Errorf("failed to rotate the secret of node %s: %w", clean.LogQuote(name), rotateErr), 1)
		}

		resp.Secrets = &cluster.RegisterSecrets{ClientSecret: rotated.ClientSecret, RotatedAt: rotated.RotatedAt}
		n = rotated
		n.ClientSecret = ""
	}

	var dbErr, saveErr error

	if rotateDatabase {
		ctx, cancel := context.WithTimeout(context.Background(), provisionerTimeout)
		defer cancel()

		creds, _, credsErr := provisioner.EnsureCredentials(ctx, conf, n.UUID, n.Name, true)

		if credsErr != nil {
			dbErr = credsErr

			// A database that exists is recorded, so removing the node also removes it.
			if errors.Is(credsErr, provisioner.ErrIncomplete) {
				if _, recordErr := regy.RecordDatabase(n, cluster.NodeDatabase{Name: creds.Name, User: creds.User, Driver: creds.Driver}); recordErr != nil {
					event.SystemWarn([]string{"cluster", "failed to record database %s of node %s", "%s"}, clean.Log(creds.Name), clean.LogQuote(name), clean.ErrorFull(recordErr))
				}
			}
		} else {
			if n.Database == nil {
				n.Database = &cluster.NodeDatabase{}
			}

			n.Database.Name, n.Database.User, n.Database.Driver, n.Database.RotatedAt = creds.Name, creds.User, creds.Driver, creds.RotatedAt

			// The new password is already in effect, so it is reported even if the registry update fails.
			resp.Database.Password, resp.Database.DSN, resp.Database.RotatedAt = creds.Password, creds.DSN, creds.RotatedAt
			saveErr = regy.Put(n)
		}
	}

	if n.Database != nil {
		driver := n.Database.Driver

		if driver == "" {
			driver = provisioner.DatabaseDriver
		}

		resp.Database.Driver, resp.Database.Host, resp.Database.Port = driver, provisioner.DatabaseHost, provisioner.DatabasePort
		resp.Database.Name, resp.Database.User = n.Database.Name, n.Database.User

		if resp.Database.RotatedAt == "" {
			resp.Database.RotatedAt = n.Database.RotatedAt
		}
	}

	resp.Node = reg.BuildClusterNode(*n, reg.NodeOptsForOperator())
	resp.AlreadyRegistered = true
	resp.AlreadyProvisioned = n.Database != nil && n.Database.Name != ""

	switch {
	case saveErr != nil:
		return resp, cli.Exit(fmt.Errorf("rotated the database credentials of node %s, but failed to save them in the registry: %w", clean.LogQuote(name), saveErr), 1)
	case dbErr == nil:
		return resp, nil
	}

	code := 1

	if errors.Is(dbErr, provisioner.ErrUnsupportedDriver) {
		code = 2
	}

	if resp.Secrets != nil {
		return resp, cli.Exit(fmt.Errorf("rotated the secret of node %s, but failed to rotate its database credentials: %w", clean.LogQuote(name), dbErr), code)
	}

	return resp, cli.Exit(dbErr, code)
}

// clusterNodesRotateAction rotates the credentials of a registered node.
func clusterNodesRotateAction(ctx *cli.Context) error {
	// An instance is refused before its config is initialized, so it does not need a working database.
	if !config.NewConfig(ctx).Portal() {
		return cli.Exit(errRotatePortalOnly, 2)
	}

	return CallWithDependencies(ctx, clusterNodesRotate(ctx))
}

// clusterNodesRotate returns the action that rotates the secret or database credentials of a node.
func clusterNodesRotate(ctx *cli.Context) func(conf *config.Config) error {
	return func(conf *config.Config) error {
		key := ctx.Args().First()
		if key == "" {
			return cli.Exit(fmt.Errorf("node id or name is required"), 2)
		}

		// Resolve the name by node UUID, then by client ID, then by normalized name.
		name := clean.DNSLabel(key)
		if r, err := reg.NewClientRegistryWithConfig(conf); err == nil {
			if n, err := r.FindByNodeUUID(key); err == nil && n != nil {
				name = n.Name
			} else if n, err := r.FindByClientID(key); err == nil && n != nil {
				name = n.Name
			} else if n, err := r.FindByName(clean.DNSLabel(key)); err == nil && n != nil {
				name = n.Name
			}
		}
		if name == "" {
			return cli.Exit(fmt.Errorf("invalid node identifier"), 2)
		}

		// Default: rotate DB only if no flag given (safer default)
		rotateDatabase := ctx.Bool("database") || (!ctx.IsSet("database") && !ctx.IsSet("secret"))
		rotateSecret := ctx.Bool("secret")

		if !rotateDatabase && !rotateSecret {
			return cli.Exit(fmt.Errorf("nothing to rotate (use --database or --secret)"), 2)
		}

		if ctx.Bool("dry-run") {
			target := clean.LogQuote(name)
			if target == "" {
				target = "(unnamed node)"
			}
			var what []string
			if rotateDatabase {
				what = append(what, "database credentials")
			}
			if rotateSecret {
				what = append(what, "node secret")
			}
			log.Infof("dry-run: would rotate %s for %s in the local registry", txt.JoinAnd(what), target)
			return nil
		}

		confirmed := RunNonInteractively(ctx.Bool("yes"))
		if !confirmed {
			var what string
			switch {
			case rotateDatabase && rotateSecret:
				what = "DB credentials and node secret"
			case rotateDatabase:
				what = "DB credentials"
			case rotateSecret:
				what = "node secret"
			}
			if proceed, confirmErr := ConfirmAction(false, fmt.Sprintf("Rotate %s for %s", what, clean.LogQuote(name))); confirmErr != nil {
				return confirmErr
			} else if !proceed {
				log.Infof("rotation canceled for %s", clean.LogQuote(name))
				return nil
			}
		}

		resp, err := rotateNodeInRegistry(conf, name, rotateDatabase, rotateSecret)

		return finishNodeRotation(ctx, conf, resp, err, rotateDatabase)
	}
}

// finishNodeRotation audits and prints the credentials a rotation issued, and returns err.
// Issued credentials are reported even if a later step failed, since the previous ones are no longer valid.
func finishNodeRotation(ctx *cli.Context, conf *config.Config, resp cluster.RegisterResponse, err error, rotateDatabase bool) error {
	secretRotated := resp.Secrets != nil && resp.Secrets.ClientSecret != ""
	dbRotated := rotateDatabase && (err == nil || resp.Database.Password != "")

	if err != nil && !secretRotated && !dbRotated {
		return err
	}

	nodeID := resp.Node.UUID
	if nodeID == "" {
		nodeID = resp.Node.Name
	}

	rotatedParts := make([]string, 0, 2)
	if dbRotated {
		rotatedParts = append(rotatedParts, "database")
	}
	if secretRotated {
		rotatedParts = append(rotatedParts, "secret")
	}

	detail := strings.Join(rotatedParts, ", ")

	who := clusterAuditWho(ctx, conf)
	segments := []string{
		string(acl.ResourceCluster),
		"rotate node", "%s",
	}
	args := []any{clean.Log(nodeID)}
	if detail != "" {
		segments = append(segments, "%s")
		args = append(args, clean.Log(detail))
	}
	segments = append(segments, status.Succeeded)

	event.AuditInfo(append(who, segments...), args...)

	printRotateResult(ctx, resp)

	return err
}

// printRotateResult prints the rotated node and any credentials that will not be shown again.
func printRotateResult(ctx *cli.Context, resp cluster.RegisterResponse) {
	if ctx.Bool("json") {
		jb, _ := report.MarshalJSON(resp)
		fmt.Println(string(jb))
		return
	}

	cols := []string{"UUID", "ClientID", "Name", "Role", "DB Driver", "DB Name", "DB User", "Host", "Port"}
	rows := [][]string{{resp.Node.UUID, resp.Node.ClientID, resp.Node.Name, resp.Node.Role, resp.Database.Driver, resp.Database.Name, resp.Database.User, resp.Database.Host, fmt.Sprintf("%d", resp.Database.Port)}}
	out, _ := report.RenderFormat(rows, cols, report.CliFormat(ctx))
	fmt.Printf("\n%s\n", out)

	if (resp.Secrets != nil && resp.Secrets.ClientSecret != "") || resp.Database.Password != "" {
		fmt.Println("PLEASE WRITE DOWN THE FOLLOWING CREDENTIALS; THEY WILL NOT BE SHOWN AGAIN:")
		switch {
		case resp.Secrets != nil && resp.Secrets.ClientSecret != "" && resp.Database.Password != "":
			fmt.Printf("\n%s\n", report.Credentials("Node Client Secret", resp.Secrets.ClientSecret, "DB Password", resp.Database.Password))
		case resp.Secrets != nil && resp.Secrets.ClientSecret != "":
			fmt.Printf("\n%s\n", report.Credentials("Node Client Secret", resp.Secrets.ClientSecret, "", ""))
		case resp.Database.Password != "":
			fmt.Printf("\n%s\n", report.Credentials("DB User", resp.Database.User, "DB Password", resp.Database.Password))
		}
		if resp.Database.DSN != "" {
			fmt.Printf("DSN: %s\n", clean.Display(resp.Database.DSN))
		}
	}
}
