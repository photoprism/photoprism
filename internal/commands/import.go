package commands

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

// ImportCommand configures the command name, flags, and action.
var ImportCommand = &cli.Command{
	Name:      "mv",
	Aliases:   []string{"import"},
	Usage:     "Moves media files to originals",
	ArgsUsage: "[source]",
	Flags: []cli.Flag{
		&cli.StringFlag{
			Name:    "dest",
			Aliases: []string{"d"},
			Usage:   "relative originals `PATH` in which new files should be imported",
		},
	},
	Action: importAction,
}

// importAction moves photos to originals path. Default import path is used if no path argument provided
func importAction(ctx *cli.Context) error {
	start := time.Now()

	conf, err := InitConfig(ctx)

	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err != nil {
		return cli.Exit(err, 1)
	}

	// very if copy directory exist and is writable
	if conf.ReadOnly() {
		return cli.Exit(config.ErrReadOnly, 2)
	}

	conf.InitDb()
	defer conf.Shutdown()

	// get cli first argument
	sourcePath := strings.TrimSpace(ctx.Args().First())

	if sourcePath == "" {
		sourcePath = conf.ImportPath()
	} else {
		abs, pathErr := filepath.Abs(sourcePath)

		if pathErr != nil {
			return cli.Exit(pathErr, 2)
		}

		sourcePath = abs
	}

	if err := get.Import().CheckPath(sourcePath); err != nil {
		return cli.Exit(err, 2)
	}

	var destFolder string

	if ctx.IsSet("dest") {
		destFolder, err = sanitizeDestinationArg(ctx.String("dest"))
		if err != nil {
			return cli.Exit(err, 2)
		}
	} else {
		destFolder = conf.ImportDest()
	}

	log.Infof("moving media files from %s to %s", sourcePath, filepath.Join(conf.OriginalsPath(), destFolder))

	w := get.Import()
	opt := photoprism.ImportOptionsMove(sourcePath, destFolder)

	imported, importErr := w.RunRecorded(opt, activity.Entry{Actor: ActivityActor(), Action: activity.ActionImport, Data: map[string]any{"source": sourcePath}})

	if errors.Is(importErr, photoprism.ErrFaceMigration) {
		return faceMigrationExit("import", conf)
	}

	elapsed := time.Since(start)

	log.Infof("library: imported %s in %s", english.Plural(imported.Processed(), "file", "files"), elapsed)

	return nil
}
