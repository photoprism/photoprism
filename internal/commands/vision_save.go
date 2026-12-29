package commands

import (
	"fmt"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// visionSaveFlags specifies the available command flags.
var visionSaveFlags = []cli.Flag{
	&cli.BoolFlag{
		Name:    "force",
		Aliases: []string{"f"},
		Usage:   "replaces an existing vision.yml file",
	},
}

// VisionSaveCommand writes the model configuration to vision.yml.
var VisionSaveCommand = &cli.Command{
	Name:   "save",
	Usage:  "Create a vision.yml file with the default configuration, if it doesn't exist yet",
	Flags:  visionSaveFlags,
	Action: visionSaveAction,
}

// visionSaveAction writes the vision model configuration to vision.yml.
func visionSaveAction(ctx *cli.Context) error {
	return CallWithDependencies(ctx, func(conf *config.Config) error {
		force := ctx.Bool("force")

		fileName := conf.VisionYaml()

		if !force && fs.FileExistsNotEmpty(fileName) {
			return fmt.Errorf("%s already exists", clean.Log(fileName))
		}

		if err := vision.Config.Save(fileName); err != nil {
			return err
		}

		RecordConfig(conf, activity.ActionOptions, status.Succeeded, map[string]any{"keys": []string{"vision.yml"}})

		return nil
	})
}
