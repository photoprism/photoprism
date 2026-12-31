package query

import (
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// auditEventsWindow is the number of latest audit events that are searched in the order of their IDs first.
const auditEventsWindow = 20000

// AuditEvents finds audit events, the latest ones first. The form must have been validated. The entries have no targets,
// and neither their signatures nor the values they contain were checked, see audit.CheckEntries.
func AuditEvents(f form.SearchAuditEvents) (result entity.AuditEvents, err error) {
	result = entity.AuditEvents{}
	stmt, err := auditEventsFilter(f)

	if err != nil {
		return result, err
	}

	// Limit the IDs, so that a period in the past does not cause all later entries to be read. The IDs of entries within
	// the period can include others if the clock was changed, so that the time is a condition as well.
	first, last, err := auditEventsRange(f)

	if err != nil || last == 0 {
		return result, err
	}

	// The search has two steps, as no single query is fast in all cases, e.g. on MariaDB. Reading along the primary key
	// is fast if the latest entries match, but reads the whole table if few or none do. Sorting the matches of an index
	// is fast for few, but slow if e.g. one account has nearly all entries. So the latest entries are read first.
	from := first

	if last-first > auditEventsWindow {
		from = last - auditEventsWindow
	}

	if err = stmt.Where("id BETWEEN ? AND ?", from, last).Order("id DESC").Limit(f.Count).Find(&result).Error; err != nil {
		return entity.AuditEvents{}, err
	} else if len(result) >= f.Count || from == first {
		return result, nil
	}

	// Then the matches among all others are sorted. With "id + 0" instead of "id", the database cannot use the primary key
	// for the order, which it would otherwise prefer to the index on the filter because of the limit.
	var rest entity.AuditEvents

	if err = stmt.Where("id BETWEEN ? AND ?", first, from-1).Order("id + 0 DESC").Limit(f.Count - len(result)).Find(&rest).Error; err != nil {
		return entity.AuditEvents{}, err
	}

	return append(result, rest...), nil
}

// AuditEvent returns the audit event with the ID, or gorm.ErrRecordNotFound if there is none.
func AuditEvent(id uint) (result entity.AuditEvent, err error) {
	err = UnscopedDb().Where("id = ?", id).Take(&result).Error

	return result, err
}

// auditEventsRange returns the first and last ID that the search can find, or 0 if there is none.
func auditEventsRange(f form.SearchAuditEvents) (first, last uint, err error) {
	after, until, err := f.Period()

	if err != nil {
		return 0, 0, err
	}

	stmt := UnscopedDb().Model(&entity.AuditEvent{}).Select("COALESCE(MIN(id), 0) AS first, COALESCE(MAX(id), 0) AS last")

	if !after.IsZero() {
		stmt = stmt.Where("event_time >= ?", after)
	}

	if !until.IsZero() {
		stmt = stmt.Where("event_time < ?", until)
	}

	var found struct{ First, Last uint }

	if err = stmt.Scan(&found).Error; err != nil {
		return 0, 0, err
	}

	if f.Before > 0 && f.Before <= found.Last {
		found.Last = f.Before - 1
	}

	if found.Last < found.First {
		return 0, 0, nil
	}

	return found.First, found.Last, nil
}

// auditEventsFilter returns a statement with the conditions of the search, which can be used several times.
func auditEventsFilter(f form.SearchAuditEvents) (*gorm.DB, error) {
	stmt := UnscopedDb().Model(&entity.AuditEvent{})

	if f.User != "" {
		uids, err := auditEventsUser(f.User)

		if err != nil {
			return nil, err
		} else if len(uids) > 0 {
			stmt = stmt.Where("user_uid IN ?", uids)
		} else {
			// The account does not exist anymore. Usernames are recorded in lowercase.
			stmt = stmt.Where("user_name = ?", strings.ToLower(f.User))
		}
	}

	if rnd.IsUID(f.Client, entity.ClientUID) {
		stmt = stmt.Where("client_uid = ?", f.Client)
	} else if f.Client != "" {
		stmt = stmt.Where("client_name = ?", f.Client)
	}

	if cond, args := auditEventsChannels(f.Channels()); cond != "" {
		stmt = stmt.Where(cond, args...)
	}

	for _, c := range []struct{ col, value string }{
		{"action", f.Action}, {"source", f.Source}, {"outcome", f.Outcome}, {"client_ip", f.IP},
	} {
		if c.value != "" {
			stmt = stmt.Where(c.col+" = ?", c.value)
		}
	}

	if f.UID != "" {
		uids := []string{f.UID}

		if rnd.IsUID(f.UID, entity.PhotoUID) {
			var files []string

			if err := UnscopedDb().Model(&entity.File{}).Where("photo_uid = ?", f.UID).Pluck("file_uid", &files).Error; err != nil {
				return nil, err
			}

			uids = append(uids, files...)
		}

		// A join would return an entry several times, and removing duplicates is slow, as the rows are wide.
		stmt = stmt.Where("id IN (?)", UnscopedDb().Model(&entity.AuditEventTarget{}).Select("event_id").Where("target_uid IN ?", uids))
	}

	if f.Path != "" {
		cond, args, err := auditEventsFile(DbDialect(), f.Path)

		if err != nil {
			return nil, err
		}

		stmt = stmt.Where(cond, args...)
	}

	after, until, err := f.Period()

	if err != nil {
		return nil, err
	}

	if !after.IsZero() {
		stmt = stmt.Where("event_time >= ?", after)
	}

	if !until.IsZero() {
		stmt = stmt.Where("event_time < ?", until)
	}

	return stmt.Session(&gorm.Session{}), nil
}

// auditEventsFile returns a condition for entries whose path contains the name, or that have it in a list of files. In
// such a list, every name starts with its root folder, which is a slash for originals.
func auditEventsFile(dialect, name string) (cond string, args []any, err error) {
	b, err := activity.EncodeJSON(name)

	if err != nil {
		return "", nil, err
	}

	cond, args = search.PathLike(dialect, "path"), []any{"%" + clean.SqlLike(name) + "%"}

	if prefix := strings.TrimPrefix(name, entity.RootOriginals); prefix != name && prefix != "" {
		cond, args = cond+" OR "+search.PathLike(dialect, "path"), append(args, clean.SqlLike(prefix)+"%")
	}

	// A quote and a bracket have to follow, which excludes other details, unless their text has a bracket after another one.
	text := clean.SqlLike(string(b[1 : len(b)-1]))

	if dialect == dsn.DialectPostgreSQL {
		// The column has bytes there, which are compared in an escaped form that every value has, also one that is no text.
		cond += ` OR encode(data, 'escape') ILIKE ('%"files":[%' || encode(convert_to(CAST(? AS text), 'UTF8'), 'escape') || '%"%]%') ESCAPE '` + clean.SqlLikeEscape + "'"
		return "(" + cond + ")", append(args, text), nil
	}

	return "(" + cond + " OR " + search.PathLike(dialect, "data") + ")", append(args, `%"files":[%`+text+`%"%]%`), nil
}

// auditEventsChannels returns the condition for channels, of which each can include an action, e.g. webdav/upload.
func auditEventsChannels(names []string) (cond string, args []any) {
	var conds, channels []string

	for _, name := range names {
		if channel, action, found := strings.Cut(name, "/"); found {
			conds = append(conds, "(channel = ? AND action = ?)")
			args = append(args, channel, action)
		} else {
			channels = append(channels, name)
		}
	}

	if len(channels) > 0 {
		conds = append(conds, "channel IN ?")
		args = append(args, channels)
	}

	if len(conds) == 0 {
		return "", nil
	}

	return "(" + strings.Join(conds, " OR ") + ")", args
}

// auditEventsUser returns the UIDs for a UID or username, also of deleted accounts, so that entries from before a rename
// are found as well. A username can look like a UID.
func auditEventsUser(name string) (uids []string, err error) {
	if err = UnscopedDb().Model(&entity.User{}).Where("user_name = ?", clean.Username(name)).Where("user_name <> ''").Pluck("user_uid", &uids).Error; err != nil {
		return nil, err
	} else if rnd.IsUID(name, entity.UserUID) && !slices.Contains(uids, name) {
		uids = append(uids, name)
	}

	return uids, nil
}

// AuditEventAccount represents an account that has audit events.
type AuditEventAccount struct {
	UID  string `json:"UID"`
	Name string `json:"Name"`
}

// AuditEventAccounts returns the accounts that have audit events with their current username, or else the last recorded
// one, sorted by name. The entries are not read except for the names of removed accounts, only the index on the account.
func AuditEventAccounts() (result []AuditEventAccount, err error) {
	result = []AuditEventAccount{}

	var uids []string

	if err = UnscopedDb().Model(&entity.AuditEvent{}).Where("user_uid > ''").Distinct().Order("user_uid").Pluck("user_uid", &uids).Error; err != nil {
		return result, err
	}

	names := make(map[string]string, len(uids))

	for part := range slices.Chunk(uids, BatchSize()) {
		var users []struct{ UserUID, UserName string }

		if err = UnscopedDb().Model(&entity.User{}).Select("user_uid", "user_name").Where("user_uid IN ?", part).Scan(&users).Error; err != nil {
			return result, err
		}

		for _, u := range users {
			names[u.UserUID] = u.UserName
		}
	}

	for _, uid := range uids {
		if names[uid] == "" {
			var found []string

			if err = UnscopedDb().Model(&entity.AuditEvent{}).Where("user_uid = ?", uid).Order("event_time DESC").Limit(1).Pluck("user_name", &found).Error; err != nil {
				return result, err
			} else if len(found) > 0 {
				names[uid] = found[0]
			}
		}

		result = append(result, AuditEventAccount{UID: uid, Name: names[uid]})
	}

	slices.SortStableFunc(result, func(a, b AuditEventAccount) int { return strings.Compare(a.Name, b.Name) })

	return result, nil
}

// AuditEventClients returns the names of the OAuth clients and app passwords that have audit events. The names are
// chosen by the account holders, so that several accounts can have the same.
func AuditEventClients() (result []string, err error) {
	result = []string{}
	err = UnscopedDb().Model(&entity.AuditEvent{}).Where("client_name > ''").Distinct().Order("client_name").Pluck("client_name", &result).Error

	return result, err
}

// AuditEventTargets returns those of the items that are named by an audit event.
func AuditEventTargets(uids []string) (result []string, err error) {
	for chunk := range slices.Chunk(uids, BatchSize()) {
		var found []string

		if err = UnscopedDb().Model(&entity.AuditEventTarget{}).Distinct("target_uid").Where("target_uid IN (?)", chunk).Pluck("target_uid", &found).Error; err != nil {
			return result, err
		}

		result = append(result, found...)
	}

	return result, nil
}

// AuditEventDeletions returns the IDs of the audit events about the permanent deletion of the items, or of files of a
// picture, for each UID that has any, the latest ones first.
func AuditEventDeletions(uids []string) (result map[string][]uint, err error) {
	result = make(map[string][]uint)

	for chunk := range slices.Chunk(uids, BatchSize()) {
		var rows []struct {
			TargetUID string
			ID        uint
		}

		if err = UnscopedDb().Table(entity.AuditEventTarget{}.TableName()+" t").Select("t.target_uid, e.id").
			Joins("JOIN "+entity.AuditEvent{}.TableName()+" e ON e.id = t.event_id").
			Where("t.target_uid IN (?) AND e.channel = ? AND e.action = ?", chunk, activity.ChannelDelete, activity.ActionDelete).
			Order("e.id DESC").Scan(&rows).Error; err != nil {
			return nil, err
		}

		for _, row := range rows {
			result[row.TargetUID] = append(result[row.TargetUID], row.ID)
		}
	}

	return result, nil
}
