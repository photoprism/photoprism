package commands

import (
	"fmt"

	"github.com/dustin/go-humanize/english"
	"github.com/sirupsen/logrus"
	"github.com/urfave/cli/v2"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
)

// UsersResetDescription explains the effect of the users reset command.
const UsersResetDescription = "This command recreates the session and user management database tables so that they are compatible with the current version. Should you experience login problems, for example after an upgrade from an earlier version or a development preview, we recommend that you first try the \"photoprism auth reset --yes\" command to see if it solves the issue. Note that all account passwords, sessions, access tokens, app passwords, 2FA passcodes, and user shares are deleted as well, and so are the client applications registered to users and their secrets."

// UsersResetCommand configures the command name, flags, and action.
var UsersResetCommand = &cli.Command{
	Name:        "reset",
	Usage:       "Removes all registered user accounts",
	Description: UsersResetDescription,
	Flags: []cli.Flag{
		&cli.BoolFlag{
			Name:    "trace",
			Aliases: []string{"t"},
			Usage:   "shows trace logs for debugging",
		},
		YesFlag(),
	},
	Action: usersResetAction,
}

// usersResetAction drops and recreates the user management database tables.
func usersResetAction(ctx *cli.Context) error {
	return CallWithDependencies(ctx, func(conf *config.Config) error {
		if proceed, err := ConfirmAction(ctx.Bool("yes"), "Remove all user accounts, sessions, access tokens, app passwords, 2FA passcodes, user shares, and the client applications registered to them with their secrets?"); err != nil {
			return err
		} else if !proceed {
			log.Infof("no user accounts were removed")
			return nil
		}

		if ctx.Bool("trace") {
			log.SetLevel(logrus.TraceLevel)
			log.Infoln("reset: enabled trace mode")
		}

		db := conf.Db()

		// Before the account tables are dropped, since it looks the accounts up there.
		if err := LogDeleteUserPasswords(db); err != nil {
			return cli.Exit(err, 1)
		}

		count := CountUsers(db)

		// Drop existing user management tables.
		if err := db.Migrator().DropTable(&entity.User{}, &entity.UserDetails{}, &entity.UserSettings{}, &entity.UserShare{}, &entity.Passcode{}, &entity.Session{}); err != nil {
			return cli.Exit(err, 1)
		}

		// The accounts are gone, even if a later step fails.
		defer RecordUsersReset(count)

		// Re-create auth_users.
		if err := entity.CreateTable(db, &entity.User{}); err != nil {
			return cli.Exit(err, 1)
		}

		// Re-create auth_users_details.
		if err := entity.CreateTable(db, &entity.UserDetails{}); err != nil {
			return cli.Exit(err, 1)
		}

		// Re-create auth_users_settings.
		if err := entity.CreateTable(db, &entity.UserSettings{}); err != nil {
			return cli.Exit(err, 1)
		}

		// Re-create auth_users_shares.
		if err := entity.CreateTable(db, &entity.UserShare{}); err != nil {
			return cli.Exit(err, 1)
		}

		// Re-create passcodes.
		if err := entity.CreateTable(db, &entity.Passcode{}); err != nil {
			return cli.Exit(err, 1)
		}

		// Re-create auth_sessions.
		if err := entity.CreateTable(db, &entity.Session{}); err != nil {
			return cli.Exit(err, 1)
		}

		// Re-create auth_grants and auth_codes.
		if err := ResetAppGrants(db); err != nil {
			return cli.Exit(err, 1)
		}

		if err := LogDeleteUserClients(db); err != nil {
			return cli.Exit(err, 1)
		}

		log.Infof("the user database has been recreated and is now in a clean state")

		return nil
	})
}

// DeleteUserPasswords deletes the passwords of all user accounts, including soft-deleted ones, and
// keeps the client secrets stored in the same table.
func DeleteUserPasswords(db *gorm.DB) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("database not connected")
	} else if !db.Migrator().HasTable(&entity.User{}) || !db.Migrator().HasTable(&entity.Password{}) {
		return 0, nil
	}

	res := db.Exec(fmt.Sprintf("DELETE FROM %s WHERE uid IN (SELECT user_uid FROM %s)",
		entity.Password{}.TableName(), entity.User{}.TableName()))

	return res.RowsAffected, res.Error
}

// LogDeleteUserPasswords deletes the passwords of all user accounts and logs how many were deleted.
func LogDeleteUserPasswords(db *gorm.DB) error {
	deleted, err := DeleteUserPasswords(db)

	if err != nil {
		return err
	}

	log.Infof("deleted %s", english.Plural(int(deleted), "account password", "account passwords"))

	return nil
}

// DeleteUserClients deletes the client applications registered to a user account, including
// soft-deleted ones, together with their secrets, and returns how many of each were deleted.
func DeleteUserClients(db *gorm.DB) (clients, secrets int64, err error) {
	if db == nil {
		return 0, 0, fmt.Errorf("database not connected")
	} else if !db.Migrator().HasTable(&entity.Client{}) {
		return 0, 0, nil
	}

	// Delete the secrets of these clients, including deleted ones, before the clients themselves.
	if db.Migrator().HasTable(&entity.Password{}) {
		uids := db.Unscoped().Model(&entity.Client{}).Select("client_uid").Where("user_uid <> ''")
		res := db.Where("uid IN (?)", uids).Delete(&entity.Password{})

		if res.Error != nil {
			return 0, 0, res.Error
		}

		secrets = res.RowsAffected
	}

	res := db.Unscoped().Where("user_uid <> ''").Delete(&entity.Client{})

	return res.RowsAffected, secrets, res.Error
}

// LogDeleteUserClients deletes the client applications registered to a user account and logs
// how many were deleted.
func LogDeleteUserClients(db *gorm.DB) error {
	clients, secrets, err := DeleteUserClients(db)

	if err != nil {
		return err
	}

	log.Infof("deleted %s and %s", english.Plural(int(clients), "client application", "client applications"),
		english.Plural(int(secrets), "client secret", "client secrets"))

	return nil
}
