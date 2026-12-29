package commands

import (
	"context"
	"errors"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism/backup"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

const restoreDescription = `A custom filename for the database backup (or - to read the backup from stdin) can optionally be passed as argument.
The --database flag can be omitted in this case. If nothing else is specified, the database and album backup paths
will be automatically determined based on the current configuration.

A database backup can only be restored into the same kind of database it was created from.
Backups compressed as .sql.gz are restored as well; pass the filename with .gz to restore one of them by name.

A database restore brings back the accounts, passwords, 2FA keys, sessions, app passwords, client credentials,
and app connections stored in the backup. Anything revoked or changed since then must be revoked or changed again,
for example with "photoprism auth reset", which ends all sessions, app passwords, and app connections, or with
"photoprism auth rm", "photoprism clients mod --regenerate", "photoprism passwd" (which also ends the user's app
connections), and "photoprism users mod". A single app connection can be removed in the web interface.`

// RestoreCommand configures the command name, flags, and action.
var RestoreCommand = &cli.Command{
	Name:        "restore",
	Description: restoreDescription,
	Usage:       "Restores the index database and/or album metadata from a backup",
	ArgsUsage:   "[filename]",
	Flags:       restoreFlags,
	Action:      restoreAction,
}

var restoreFlags = []cli.Flag{
	&cli.BoolFlag{
		Name:    "force",
		Aliases: []string{"f"},
		Usage:   "replace the index database with the backup, if it already exists",
	},
	&cli.BoolFlag{
		Name:    "albums",
		Aliases: []string{"a"},
		Usage:   "restore albums from the YAML backup files found in the album backup path",
	},
	&cli.StringFlag{
		Name:  "albums-path",
		Usage: "custom album backup `PATH`",
	},
	&cli.BoolFlag{
		Name:    "database",
		Aliases: []string{"index", "i"},
		Usage:   "restore the index database from the specified file (stdin if - is passed as filename), or the most recent backup found in the database backup path",
	},
	&cli.StringFlag{
		Name:    "database-path",
		Aliases: []string{"index-path"},
		Usage:   "custom database backup `PATH`",
	},
}

// restoreAction restores a database backup.
func restoreAction(ctx *cli.Context) error {
	if err := rejectEmptyFlags(ctx, "database-path", "albums-path"); err != nil {
		return err
	}

	// Use command argument as backup file name.
	databaseFile := ctx.Args().First()
	databasePath := absPathArg(ctx.String("database-path"))
	restoreDatabase := ctx.Bool("database") || databaseFile != "" || databasePath != ""
	force := ctx.Bool("force")
	albumsPath := absPathArg(ctx.String("albums-path"))
	albumsRequested := ctx.Bool("albums") || albumsPath != ""

	if !restoreDatabase && !albumsRequested {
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

	// Restore database from backup dump?
	if !restoreDatabase {
		// Do nothing.
	} else if err = backup.RestoreDatabase(databasePath, databaseFile, databaseFile == "-", force); err != nil {
		return cli.Exit(err, 1)
	}

	if err = migrateRestoredIndex(conf); err != nil {
		return err
	}

	// Restore albums from YAML backup files?
	if albumsRequested {
		get.SetConfig(conf)

		if albumsPath == "" {
			albumsPath = conf.BackupAlbumsPath()
		}

		if !fs.PathExists(albumsPath) {
			log.Warnf("restore: failed to open %s, album backups cannot be restored", clean.Log(albumsPath))
		} else {
			log.Infof("restore: restoring album backups from %s", clean.Log(albumsPath))

			if count, restoreErr := backup.RestoreAlbums(albumsPath, true); restoreErr != nil {
				return cli.Exit(restoreErr, 1)
			} else {
				recordAlbumsRestored(count)
				log.Infof("restore: restored %s from YAML files", english.Plural(count, "album", "albums"))
			}
		}
	}

	elapsed := time.Since(start)

	log.Infof("completed in %s", elapsed)

	return nil
}

// migrateRestoredIndex migrates the schema of the index database after a restore. A restored schema that
// cannot be migrated stops the command; other migration errors are logged.
func migrateRestoredIndex(conf *config.Config) error {
	log.Infoln("restore: migrating index database schema")

	conf.RegisterDb()

	if err := conf.MigrateDb(false, nil); errors.Is(err, entity.ErrPostgresSchemaUnsupported) {
		return cli.Exit(err, 1)
	}

	// Record which entries of the audit log the restore has removed, if any.
	activity.Flush()

	return nil
}
