package commands

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// ActivityActor returns the actor of the actions that a command records, which has no user or session.
func ActivityActor() activity.Actor {
	return activity.Actor{Source: activity.SourceCLI}
}

// countRows returns the number of rows in the table of the model that a reset removes, including deleted ones, or 0 if
// activity is not recorded or they cannot be counted.
func countRows(db *gorm.DB, model any, where ...any) int64 {
	count, err := tryCountRows(db, model, where...)

	if err != nil {
		log.Warnf("audit: %s (count removed rows)", clean.Error(err))
	}

	return count
}

// tryCountRows is countRows with the error.
func tryCountRows(db *gorm.DB, model any, where ...any) (count int64, err error) {
	if !activity.Enabled() || !db.Migrator().HasTable(model) {
		return 0, nil
	}

	stmt := db.Unscoped().Model(model)

	if len(where) > 0 {
		stmt = stmt.Where(where[0], where[1:]...)
	}

	err = stmt.Count(&count).Error

	return count, err
}

// connectActivity connects to the index database if activity is recorded. A command that does not need the database
// otherwise calls it before it changes anything, so that an unavailable one delays the change rather than its result.
func connectActivity(conf *config.Config) {
	if audit.Enabled() {
		conf.RegisterDb()
	}
}

// RecordConfig records a change to the configuration or its keys, or an export of the database. The data never contains
// values, as they can be credentials.
func RecordConfig(conf *config.Config, action activity.Action, outcome string, data map[string]any) {
	if !activity.Enabled() {
		return
	}

	// Another connection may have been registered since then, e.g. that of a transfer target.
	if audit.Enabled() && conf.DbIfConnected() != nil {
		conf.RegisterDb()
	}

	activity.Record(activity.Entry{Actor: ActivityActor(), Channel: activity.ChannelConfig, Action: action, Outcome: outcome, Data: data})
}

// recordOptions runs a function that can change the stored options, and records the names of the changed ones.
func recordOptions(conf *config.Config, update func() error) error {
	if !activity.Enabled() {
		return update()
	}

	before := conf.StoredOptions()
	err := update()

	if keys := config.ChangedKeys(before, conf.StoredOptions()); len(keys) > 0 {
		RecordConfig(conf, activity.ActionOptions, status.Succeeded, map[string]any{"keys": keys})
	}

	return err
}

// trackPhotosWith remembers the state of the pictures with the value in the column, e.g. those of a camera.
func trackPhotosWith(column string, value uint) *photoprism.PhotoTracker {
	return photoprism.TrackFoundPhotos(ActivityActor(), photoprism.PhotoDetails, func() (uids []string, err error) {
		err = entity.UnscopedDb().Model(&entity.Photo{}).Where(column+" = ?", value).Order("id").Pluck("photo_uid", &uids).Error
		return uids, err
	})
}

// maxPeopleNames is the size of the names that fit into the data of an entry with other values.
const maxPeopleNames = 3000

// peopleReset compares the people and named faces before and after a reset. It is nil if activity is not recorded.
type peopleReset struct {
	people        map[string]string
	named, marked int64
	err           error
}

// trackPeople returns the state before a reset.
func trackPeople() *peopleReset {
	if !activity.Enabled() {
		return nil
	}

	r := &peopleReset{people: make(map[string]string)}

	var rows []struct{ SubjUID, SubjName string }

	r.err = entity.UnscopedDb().Model(&entity.Subject{}).Where("subj_type = ? AND deleted_at IS NULL", entity.SubjPerson).
		Select("subj_uid, subj_name").Scan(&rows).Error

	for _, row := range rows {
		r.people[row.SubjUID] = clean.Display(row.SubjName)
	}

	var markedErr, namedErr error

	r.marked, markedErr = tryCountRows(entity.UnscopedDb(), &entity.Marker{}, "marker_type = ?", entity.MarkerFace)
	r.named, namedErr = tryCountRows(entity.UnscopedDb(), &entity.Marker{}, "marker_type = ? AND subj_uid <> ''", entity.MarkerFace)
	r.err = errors.Join(r.err, markedErr, namedErr)

	return r
}

// record records what a reset has removed, with the names of the people, which cannot be looked up afterwards.
func (r *peopleReset) record() {
	if r == nil {
		return
	}

	after := trackPeople()

	if after == nil {
		return
	}

	e := activity.Entry{
		Actor:   ActivityActor(),
		Channel: activity.ChannelSubject,
		Action:  activity.ActionUpdate,
		Outcome: status.Succeeded,
		Data:    map[string]any{"op": string(activity.ActionReset)},
	}

	if err := errors.Join(r.err, after.err); err != nil {
		log.Warnf("audit: %s (compare people)", clean.Error(err))
		activity.Record(activity.Undetermined(e))
		return
	}

	var names []string
	size, removed := 0, 0

	for _, uid := range slices.SortedFunc(maps.Keys(r.people), func(a, b string) int { return strings.Compare(r.people[a], r.people[b]) }) {
		if _, found := after.people[uid]; found {
			continue
		} else if removed++; size+len(r.people[uid]) < maxPeopleNames {
			names = append(names, r.people[uid])
			size += len(r.people[uid]) + 3
		}
	}

	if removed == 0 && r.named == after.named && r.marked == after.marked {
		return
	}

	e.Data["people"], e.Data["names"] = removed, names
	e.Data["faces"], e.Data["namedFaces"] = max(r.marked-after.marked, 0), max(r.named-after.named, 0)

	activity.Record(e)
}

// generatedData counts the captions and labels from a source before a reset. It is nil if activity is not recorded.
type generatedData struct {
	source           string
	captions, labels int64
	err              error
}

// trackGenerated returns the number of captions and labels from the source, or from the default source if it is empty.
func trackGenerated(source string) *generatedData {
	if !activity.Enabled() {
		return nil
	}

	g := &generatedData{source: clean.ShortTypeLower(source)}

	if g.source == "" {
		g.source = vision.DefaultSrc
	}

	var captionsErr, labelsErr error

	g.captions, captionsErr = tryCountRows(entity.UnscopedDb(), &entity.Photo{}, "caption_src = ?", g.source)
	g.labels, labelsErr = tryCountRows(entity.UnscopedDb(), &entity.PhotoLabel{}, "label_src = ?", g.source)
	g.err = errors.Join(captionsErr, labelsErr)

	return g
}

// record records how many captions and labels a reset has removed.
func (g *generatedData) record(models []string) {
	if g == nil {
		return
	}

	after := trackGenerated(g.source)

	if after == nil {
		return
	} else if err := errors.Join(g.err, after.err); err != nil {
		log.Warnf("audit: %s (compare generated data)", clean.Error(err))
		photoprism.RecordPhotoReset(ActivityActor(), map[string]any{"models": models, "source": g.source}, err)
		return
	} else if g.captions == after.captions && g.labels == after.labels {
		return
	}

	photoprism.RecordPhotoReset(ActivityActor(), map[string]any{
		"models": models, "source": g.source,
		"captions": max(g.captions-after.captions, 0), "labels": max(g.labels-after.labels, 0),
	}, nil)
}

// recordAlbumsRestored records that albums were restored from YAML files, which does not tell what has changed.
func recordAlbumsRestored(count int) {
	if count > 0 {
		activity.Record(activity.Entry{
			Actor:   ActivityActor(),
			Channel: activity.ChannelAlbum,
			Action:  activity.ActionUpdate,
			Outcome: status.Succeeded,
			Data:    map[string]any{"op": string(activity.ActionRestore), "count": count},
		})
	}
}

// trackVideo remembers the files of a picture before a video is replaced, unless the result is a sidecar file.
func trackVideo(photoUID string, sidecar bool) *photoprism.PhotoTracker {
	if sidecar {
		return nil
	}

	return photoprism.TrackPhotos(ActivityActor(), photoprism.PhotoFiles, photoUID)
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

// ResetActivity removes the recorded activity and then the rows of the other models. Unless recording is off, the log
// starts again with an entry that names the last one, also if one of the other models fails.
func ResetActivity(db *gorm.DB, models ...any) (err error) {
	models = append([]any{&entity.AuditEvent{}, &entity.AuditEventTarget{}, &entity.AuditEventHead{}}, models...)
	replaced := audit.Replace(activity.ActionReset)

	defer func() {
		replaced(err)
		audit.Flush()
	}()

	for _, m := range models {
		if err = db.Migrator().DropTable(m); err != nil {
			return err
		} else if err = entity.CreateTable(db, m); err != nil {
			return err
		}
	}

	return entity.CreateAuditEventHead(db)
}
