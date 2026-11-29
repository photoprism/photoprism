package commands

import (
	"strings"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/workers"
)

// VisionRunCommand configures the command name, flags, and action.
var VisionRunCommand = &cli.Command{
	Name:      "run",
	Usage:     "Runs one or more computer vision models on a set of pictures that match the specified search filters",
	ArgsUsage: "[filter]...",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "models",
			Aliases: []string{"m"},
			Usage:   "computer vision `MODELS` to run, e.g. caption, labels, nsfw, or face",
			Value:   "caption",
		},
		PicturesCountFlag(),
		VisionSourceFlag(entity.SrcAuto),
		&cli.BoolFlag{
			Name:    "force",
			Aliases: []string{"f"},
			Usage:   "replaces existing data if the model supports it and the source priority is equal or higher",
		},
		DryRunFlag("preview the run without executing any models"),
	},
	Action: visionRunAction,
}

// visionRunAction runs or previews computer vision models for pictures matching the search filters.
func visionRunAction(ctx *cli.Context) error {
	return CallWithDependencies(ctx, func(conf *config.Config) error {
		worker := workers.NewVision(conf)
		filter := strings.TrimSpace(strings.Join(ctx.Args().Slice(), " "))
		source, err := sanitizeVisionSource(ctx.String("source"))

		if err != nil {
			return cli.Exit(err.Error(), 1)
		}

		models := vision.ParseModelTypes(ctx.String("models"))

		if ctx.Bool("dry-run") {
			modelList := strings.Join(worker.RunnableModels(models, vision.RunManual), ",")
			if modelList == "" {
				modelList = "(none)"
			}
			log.Infof("dry-run: vision run would execute models [%s] with filter=%q (count=%d, source=%s, force=%v)", modelList, filter, ctx.Int("count"), string(source), ctx.Bool("force"))
			return nil
		}

		return worker.Start(
			filter,
			ctx.Int("count"),
			models,
			string(source),
			ctx.Bool("force"),
			vision.RunManual,
		)
	})
}
