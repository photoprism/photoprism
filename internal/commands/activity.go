package commands

import (
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/activity"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// ActivityActor returns the actor of the actions that a command records, which has no user or session.
func ActivityActor() activity.Actor {
	return activity.Actor{Source: activity.SourceCLI}
}

// countRows returns the number of rows in the table of the model that a reset removes, including deleted ones, or 0 if
// activity is not recorded.
func countRows(db *gorm.DB, model any, where ...any) (count int64) {
	if !activity.Enabled() || !db.Migrator().HasTable(model) {
		return 0
	}

	stmt := db.Unscoped().Model(model)

	if len(where) > 0 {
		stmt = stmt.Where(where[0], where[1:]...)
	}

	if err := stmt.Count(&count).Error; err != nil {
		log.Warnf("audit: %s (count removed rows)", clean.Error(err))
	}

	return count
}

// CountUsers returns the number of accounts that a reset removes, except those of the system.
func CountUsers(db *gorm.DB) int64 {
	return countRows(db, &entity.User{}, "id > 0")
}

// RecordUsersReset records that the specified number of accounts was removed with their sessions, app passwords, passcodes,
// and clients.
func RecordUsersReset(count int64) {
	activity.Record(activity.Entry{
		Actor:   ActivityActor(),
		Channel: activity.ChannelAccount,
		Action:  activity.ActionDelete,
		Outcome: status.Succeeded,
		Data:    map[string]any{"op": string(activity.ActionReset), "count": count},
	})
}

// RecordIndexReset records that the specified number of accounts and pictures was removed from the index, if the audit
// tables were kept. Otherwise, the audit log starts again with an entry about the reset.
func RecordIndexReset(accounts, pictures int64) {
	RecordUsersReset(accounts)

	activity.Record(activity.Entry{
		Actor:   ActivityActor(),
		Channel: activity.ChannelDelete,
		Action:  activity.ActionDelete,
		Outcome: status.Succeeded,
		Data:    map[string]any{"op": string(activity.ActionReset), "count": pictures},
	})
}

// recordAccessReset records that the specified number of clients or sessions was removed, with all app passwords,
// access tokens, and connected apps.
func recordAccessReset(kind string, count int64) {
	activity.Record(activity.NewClientEntry(ActivityActor(), activity.ActionReset, "", map[string]any{"kind": kind, "count": count}))
}
