package commands

import (
	"context"
	"fmt"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/photoprism/backup"
	"github.com/photoprism/photoprism/pkg/fs"
)

const backupDescription = `A custom filename for the database backup (or - to send the backup to stdout) can optionally be passed as argument.
The --database flag can be omitted in this case. When using Docker, please run the docker command with the -T flag
to prevent log messages from being sent to stdout. If nothing else is specified, the database and album backup paths
will be automatically determined based on the current configuration. When no filename is passed, older database backups
are removed according to --retain, and backups of earlier days are compressed as .sql.gz files.
A filename that is passed is written uncompressed, whatever its extension.

Backups to stdout (-) bypass the insufficient storage check, so dumps can be streamed even when the local storage is full.
A backup file is replaced only once the new dump is complete. The filename must not be a symbolic link, even with --force,
so use - rather than /dev/stdout to send the backup to stdout.

A database backup can only be restored into the same kind of database it was created from.`

// BackupCommand configures the command name, flags, and action.
var BackupCommand = &cli.Command{
	Name:        "backup",
	Description: backupDescription,
	Usage:       "Creates an index database backup and/or album YAML backup files",
	ArgsUsage:   "[filename]",
	Flags:       backupFlags,
	Action:      backupAction,
}

var backupFlags = []cli.Flag{
	&cli.BoolFlag{
		Name:    "force",
		Aliases: []string{"f"},
		Usage:   "replaces the index database backup file, if it exists",
	},
	&cli.BoolFlag{
		Name:    "albums",
		Aliases: []string{"a"},
		Usage:   "creates YAML files to back up album metadata (in the standard backup path if no other path is specified)",
	},
	&cli.PathFlag{
		Name:      "albums-path",
		Usage:     "custom album backup `PATH`",
		TakesFile: true,
	},
	&cli.BoolFlag{
		Name:    "database",
		Aliases: []string{"index", "i"},
		Usage:   "creates an index database backup (in the backup path with the date and time (UTC) as filename if no filename is passed, or sent to stdout if - is passed as filename)",
	},
	&cli.PathFlag{
		Name:      "database-path",
		Aliases:   []string{"index-path"},
		Usage:     "custom database backup `PATH`",
		TakesFile: true,
	},
	&cli.IntFlag{
		Name:        "retain",
		Aliases:     []string{"r"},
		Usage:       "keeps the `NUMBER` newest database backups, the newest of each of the last NUMBER days with backups, and all of the latest day, compressing backups of earlier days (-1 keeps all, 0 changes none)",
		DefaultText: "global value",
	},
}

// backupRetain returns the number of newest database backups and recent days with backups to keep. The command flag is an override,
// so an unset flag takes the configured value that defaults.yml, options.yml and the environment
// also set, rather than the flag's own zero value.
func backupRetain(ctx *cli.Context, configured int) int {
	if ctx.IsSet("retain") {
		return ctx.Int("retain")
	}

	return configured
}

// backupAction creates a database backup.
func backupAction(ctx *cli.Context) error {
	// Use command argument as backup file name.
	fileName := ctx.Args().First()
	databasePath := absPathArg(ctx.String("database-path"))
	backupDatabase := ctx.Bool("database") || fileName != "" || databasePath != ""
	albumsPath := absPathArg(ctx.String("albums-path"))
	backupAlbums := ctx.Bool("albums") || albumsPath != ""
	force := ctx.Bool("force")

	if !backupDatabase && !backupAlbums {
		return cli.ShowSubcommandHelp(ctx)
	}

	start := time.Now()

	conf, err := InitConfig(ctx)

	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err != nil {
		return cli.Exit(err, 1)
	}

	defer conf.Shutdown()

	retain := backupRetain(ctx, conf.BackupRetain())

	if backupDatabase {
		if err = backupIndex(conf, databasePath, fileName, force, retain); err != nil {
			return err
		}
	}

	if backupAlbums {
		if !fs.PathWritable(albumsPath) {
			if albumsPath != "" {
				log.Warnf("backup: specified albums backup path is not writable, using default directory instead")
			}

			albumsPath = conf.BackupAlbumsPath()
		}

		if count, backupErr := backup.Albums(albumsPath, true); backupErr != nil {
			return cli.Exit(backupErr, 1)
		} else {
			log.Infof("backup: saved %s", english.Plural(count, "album backup", "album backups"))
		}
	}

	elapsed := time.Since(start)

	log.Infof("completed in %s", elapsed)

	return nil
}

// backupIndex creates an index database backup in fileName, or in the backup path with the date and time
// as filename if fileName is empty, and sends it to stdout if fileName is -.
func backupIndex(conf *config.Config, databasePath, fileName string, force bool, retain int) error {
	if fileName == "" {
		if !fs.PathWritable(databasePath) {
			if databasePath != "" {
				log.Warnf("backup: specified database backup path is not writable, using default directory instead")
			}

			databasePath = conf.BackupDatabasePath()
		}
	} else {
		retain = 0
	}

	if err := backup.Database(databasePath, fileName, fileName == "-", force, retain); err != nil {
		return cli.Exit(fmt.Errorf("failed to create database backup: %w", err), 1)
	}

	return nil
}
