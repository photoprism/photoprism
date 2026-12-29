package commands

import (
	"context"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/log/status"
)

const databaseBackupDescription = `A custom filename for the backup (or - to send the backup to stdout) can optionally be passed as argument.
If nothing else is specified, the backup is saved in the database backup path with the date and time (UTC) as filename.
A path specified with --path is created if needed, and the command fails if it cannot be written.
A relative filename is saved in the path specified with --path, if any, and older backups are only removed
according to --retain when no filename is passed. Backups of earlier days are then compressed as .sql.gz files.
A filename that is passed is written uncompressed, whatever its extension.
When using Docker, please run the docker command with the -T flag to prevent log messages from being sent to stdout.

Backups to stdout (-) bypass the insufficient storage check, so dumps can be streamed even when the local storage is full.
A backup file is replaced only once the new dump is complete. The filename must not be a symbolic link, even with --force,
so use - rather than /dev/stdout to send the backup to stdout.

A backup can only be restored into the same kind of database it was created from.`

// DatabaseBackupCommand configures the command name, flags, and action.
var DatabaseBackupCommand = &cli.Command{
	Name:        "backup",
	Description: databaseBackupDescription,
	Usage:       "Creates an index database backup",
	ArgsUsage:   "[filename]",
	Flags: append([]cli.Flag{
		ForceFlag("replaces the backup file, if it exists"),
		&cli.IntFlag{
			Name:        "retain",
			Aliases:     []string{"r"},
			Usage:       "keeps the `NUMBER` newest database backups, the newest of each of the last NUMBER days with backups, and all of the latest day, compressing backups of earlier days (-1 keeps all, 0 changes none)",
			DefaultText: "global value",
		},
	}, databasePathFlags()...),
	Action: databaseBackupAction,
}

// databaseBackupAction creates an index database backup.
func databaseBackupAction(ctx *cli.Context) error {
	path, fileName, err := databaseBackupArgs(ctx)

	if err != nil {
		return err
	}

	start := time.Now()

	conf, err := InitConfig(ctx)

	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err != nil {
		return cli.Exit(err, 1)
	}

	defer conf.Shutdown()

	// A path that was specified is created and must be writable.
	if path != "" && fileName == "" {
		if err = ensureBackupPath(path); err != nil {
			return err
		}
	}

	if err = backupIndex(path, fileName, ctx.Bool("force"), backupRetain(ctx, conf.BackupRetain())); err != nil {
		return err
	}

	RecordConfig(conf, activity.ActionBackup, status.Succeeded, nil)

	log.Infof("completed in %s", time.Since(start))

	return nil
}
