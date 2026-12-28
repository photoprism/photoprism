package commands

import (
	"context"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

// CleanUpCommand configures the command name, flags, and action.
var CleanUpCommand = &cli.Command{
	Name:   "cleanup",
	Usage:  "Removes orphaned index entries, sidecar and thumbnail files",
	Flags:  cleanUpFlags,
	Action: cleanUpAction,
}

var cleanUpFlags = []cli.Flag{
	DryRunFlag("performs a dry run that doesn't actually remove anything"),
}

// cleanUpAction removes orphaned index entries, sidecar and thumbnail files.
func cleanUpAction(ctx *cli.Context) error {
	cleanupStart := time.Now()

	conf, err := InitConfig(ctx)

	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err != nil {
		return err
	}

	conf.InitDb()
	defer conf.Shutdown()

	if conf.ReadOnly() {
		log.Infof("config: enabled read-only mode")
	}

	w := get.CleanUp()

	opt := photoprism.CleanUpOptions{
		Dry:   ctx.Bool("dry-run"),
		Actor: ActivityActor(),
	}

	// Start cleanup worker.
	if thumbnails, orphans, sidecars, err := w.Start(opt); err != nil {
		return err
	} else if opt.Dry {
		// Sidecar files are found only by a real run.
		if thumbnails+orphans > 0 {
			log.Infof("would remove %s and delete %s from cache in %s", english.Plural(orphans, "index entry", "index entries"), english.Plural(thumbnails, "file", "files"), time.Since(cleanupStart))
		}
	} else if total := thumbnails + sidecars; total > 0 {
		log.Infof("removed %s in %s", english.Plural(total, "file", "files"), time.Since(cleanupStart))
	}

	return nil
}
