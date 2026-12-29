package commands

import (
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// ConnectCommand configures the command name, flags, and action.
var ConnectCommand = &cli.Command{
	Name:      "connect",
	Usage:     "Connects your membership account",
	ArgsUsage: "[activation code]",
	Action:    connectAction,
}

// connectAction connects your membership account.
func connectAction(ctx *cli.Context) error {
	return CallWithDependencies(ctx, func(conf *config.Config) error {
		token := ctx.Args().First()

		// Fail if no code was provided.
		if token == "" {
			return ShowUsageError(ctx)
		}

		// Renew API keys with token.
		if err := conf.RenewApiKeysWithToken(token); err != nil {
			return err
		}

		RecordConfig(conf, activity.ActionActivate, status.Succeeded, map[string]any{"service": "hub"})

		log.Infof("successfully connected your account")

		return nil
	})
}
