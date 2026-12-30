package track

import (
	"maps"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// AccountTracker compares the stored state of an account before and after an action, whatever part of it was carried out.
// Record can be called again to record what has changed since, e.g. deferred for a request that fails later. It is nil
// while recording is off, which all methods accept.
type AccountTracker struct {
	Data     map[string]any // Values to be recorded in addition to the name.
	actor    activity.Actor
	user     *entity.User
	before   accountState
	detached int  // Number of accounts that were detached from the authentication ID before.
	unknown  bool // The account could not be read, so a comparison is not possible.
}

// accountState is what an account has stored, where the passwords and keys are only compared.
type accountState struct {
	exists, deleted    bool
	name               string
	form               form.User
	password, passcode string
}

// Account reads the stored state of the account, so that Record can tell what the action has changed.
func Account(actor activity.Actor, user *entity.User) *AccountTracker {
	if !activity.Enabled() || user == nil || !user.HasUID() {
		return nil
	}

	before, err := readAccount(user.UserUID)

	if err != nil {
		event.SystemError([]string{"audit", "read account %s", status.Error(err)}, clean.Log(user.UserUID))
	}

	return &AccountTracker{actor: actor, user: user, before: before, detached: len(user.DetachedAccounts()), unknown: err != nil}
}

// RecordNewAccount records that the account was created.
func RecordNewAccount(actor activity.Actor, user *entity.User, httpStatus int) {
	if activity.Enabled() && user != nil && user.HasUID() {
		(&AccountTracker{actor: actor, user: user}).Record(httpStatus)
	}
}

// Set adds a value to be recorded with the changes.
func (a *AccountTracker) Set(name string, value any) {
	if a == nil {
		return
	} else if a.Data == nil {
		a.Data = make(map[string]any)
	}

	a.Data[name] = value
}

// Record reads the account again and records what was changed since Account or the last call, with one entry for each
// action. If the account cannot be read, an entry tells that it may have been changed.
func (a *AccountTracker) Record(httpStatus int) {
	if a == nil {
		return
	}

	after, err := readAccount(a.user.UserUID)

	if err != nil {
		event.SystemError([]string{"audit", "read account %s", status.Error(err)}, clean.Log(a.user.UserUID))
	}

	if a.unknown || err != nil {
		a.recordUnknown(httpStatus)
		a.before, a.detached, a.unknown = after, len(a.user.DetachedAccounts()), err != nil
		return
	}

	defer func() { a.before, a.detached = after, len(a.user.DetachedAccounts()) }()

	// record adds an entry with the changes of the account.
	record := func(action activity.Action, c changes.Changes, other []activity.Target) {
		data := maps.Clone(a.Data)

		if data == nil {
			data = make(map[string]any)
		}

		if data["name"] = after.name; !after.exists {
			data["name"] = a.before.name
		}

		activity.Record(activity.Entry{
			Actor:    a.actor,
			OwnerUID: a.user.UserUID,
			Channel:  activity.ChannelAccount,
			Action:   action,
			Outcome:  status.Succeeded,
			Status:   httpStatus,
			Data:     data,
			Targets:  append([]activity.Target{{UID: a.user.UserUID, Changes: c}}, other...),
		})
	}

	existed, exists := a.before.exists && !a.before.deleted, after.exists && !after.deleted

	if a.before.exists && !after.exists || existed && !exists {
		record(activity.ActionDelete, nil, nil)
	}

	if !after.exists {
		return
	}

	c, err := changes.Compare(a.before.form, after.form, form.UserFields)

	if err != nil {
		event.SystemError([]string{"audit", "compare account %s", status.Error(err)}, clean.Log(a.user.UserUID))
	}

	if !a.before.exists {
		if c == nil {
			c = make(changes.Changes)
		}

		if after.password != "" {
			c["Password"] = changes.Change{Secret: true}
		}

		record(activity.ActionCreate, c, a.detachedAccounts())
		return
	} else if a.before.deleted && exists {
		record(activity.ActionRestore, nil, nil)
	}

	// Activating or removing a passcode also changes the method, which is one action.
	if a.before.passcode != after.passcode {
		if _, ok := c["AuthMethod"]; ok && len(c) == 1 {
			c["Passcode"] = changes.Change{Secret: true}
			record(activity.ActionPasscode, c, nil)
			c = nil
		} else {
			record(activity.ActionPasscode, changes.Changes{"Passcode": {Secret: true}}, nil)
		}
	}

	if detached := a.detachedAccounts(); len(c) > 0 || len(detached) > 0 {
		record(accountAction(c), c, detached)
	}

	if a.before.password != after.password {
		record(activity.ActionPassword, changes.Changes{"Password": {Secret: true}}, nil)
	}
}

// recordUnknown records that the account may have been changed, since the changes cannot be determined.
func (a *AccountTracker) recordUnknown(httpStatus int) {
	activity.Record(activity.Undetermined(activity.Entry{
		Actor:    a.actor,
		OwnerUID: a.user.UserUID,
		Channel:  activity.ChannelAccount,
		Action:   activity.ActionUpdate,
		Status:   httpStatus,
		Data:     map[string]any{"name": a.user.UserName},
		Targets:  []activity.Target{{UID: a.user.UserUID}},
	}))
}

// accountAction returns the action that describes the changes best.
func accountAction(c changes.Changes) activity.Action {
	if _, ok := c["Role"]; ok {
		return activity.ActionRole
	} else if _, ok = c["SuperAdmin"]; ok {
		return activity.ActionRole
	} else if _, ok = c["Name"]; ok {
		return activity.ActionRename
	}

	return activity.ActionUpdate
}

// detachedAccounts returns the accounts from which the action has removed the authentication ID of the account.
func (a *AccountTracker) detachedAccounts() (targets []activity.Target) {
	for _, uid := range a.user.DetachedAccounts()[a.detached:] {
		targets = append(targets, activity.Target{UID: uid, Changes: changes.Changes{
			"AuthID":       {Old: a.user.AuthID, New: ""},
			"AuthProvider": {Old: a.user.AuthProvider, New: authn.ProviderNone.String()},
		}})
	}

	return targets
}

// readAccount returns the stored state of an account, which does not exist if there is no error. It creates no missing
// rows, unlike the methods of the account.
func readAccount(uid string) (result accountState, err error) {
	var users []entity.User
	var details []entity.UserDetails
	var passwords []entity.Password
	var passcodes []entity.Passcode

	db := entity.UnscopedDb()

	if err = db.Where("user_uid = ?", uid).Limit(1).Find(&users).Error; err != nil || len(users) == 0 {
		return result, err
	} else if err = db.Where("user_uid = ?", uid).Limit(1).Find(&details).Error; err != nil {
		return result, err
	} else if err = db.Where("uid = ?", uid).Limit(1).Find(&passwords).Error; err != nil {
		return result, err
	} else if err = db.Where("uid = ? AND key_type = ?", uid, authn.KeyTOTP.String()).Limit(1).Find(&passcodes).Error; err != nil {
		return result, err
	}

	user := &users[0]

	if user.UserDetails = entity.NewUserDetails(uid); len(details) > 0 {
		user.UserDetails = &details[0]
	}

	if result.form, err = user.Form(); err != nil {
		return result, err
	}

	clearDefaults(result.form.UserDetails)

	result.exists, result.deleted, result.name = true, user.IsDeleted(), user.UserName

	if len(passwords) > 0 {
		result.password = passwords[0].Hash
	}

	if len(passcodes) > 0 {
		result.passcode = passcodes[0].KeyURL

		if t := passcodes[0].ActivatedAt; t != nil {
			result.passcode += " " + t.String()
		}
	}

	return result, nil
}

// clearDefaults replaces the database defaults of details that are not set, as they can also be stored as empty values.
func clearDefaults(details *form.UserDetails) {
	if details.UserCountry == entity.UnknownID {
		details.UserCountry = ""
	}

	if details.BirthYear == entity.UnknownYear {
		details.BirthYear = 0
	}

	if details.BirthMonth == entity.UnknownMonth {
		details.BirthMonth = 0
	}

	if details.BirthDay == entity.UnknownDay {
		details.BirthDay = 0
	}
}
