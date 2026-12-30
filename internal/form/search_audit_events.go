package form

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
)

const (
	// AuditEventsCount is the default number of audit events that a search returns.
	AuditEventsCount = 100
	// MaxAuditEventsCount is the maximum number of audit events that a search returns.
	MaxAuditEventsCount = 500
)

var (
	// auditEventAction matches the token of an action.
	auditEventAction = regexp.MustCompile(`^[a-z_]{1,32}$`)
	// auditEventUID matches the UID of an item, or its type and ID if it has none, e.g. camera/12.
	auditEventUID = regexp.MustCompile(`^([a-z]+/)?[A-Za-z0-9_-]{1,42}$`)
)

// SearchAuditEvents represents a search for audit events. Empty fields are not a filter.
type SearchAuditEvents struct {
	Count   int    `form:"count"`   // Maximum number of results, see Validate.
	Before  uint   `form:"before"`  // Only entries with a smaller ID, to continue after the last one of a previous search.
	User    string `form:"user"`    // UID or username of the account that acted.
	Client  string `form:"client"`  // UID of an OAuth client, or name of a client or app password.
	Source  string `form:"source"`  // See activity.Sources.
	Channel string `form:"channel"` // One or more of activity.Channels, separated by commas, each optionally with an action, e.g. webdav/upload.
	Action  string `form:"action"`
	Outcome string `form:"outcome"` // See activity.Outcomes.
	IP      string `form:"ip"`
	UID     string `form:"uid"`   // Affected item. A picture includes its files.
	Path    string `form:"path"`  // Part of the path or of the name of a file, in any letter case.
	After   string `form:"after"` // Date or time, included.
	Until   string `form:"until"` // Date or time, not included.
}

// Validate normalizes the values and returns an error if one of them is not possible, so that a typing error does not
// look like a search without results.
func (f *SearchAuditEvents) Validate() error {
	switch {
	case f.Count <= 0:
		f.Count = AuditEventsCount
	case f.Count > MaxAuditEventsCount:
		f.Count = MaxAuditEventsCount
	}

	for _, s := range []*string{&f.User, &f.Client, &f.Source, &f.Channel, &f.Action, &f.Outcome, &f.IP, &f.UID, &f.Path, &f.After, &f.Until} {
		if *s = strings.TrimSpace(*s); len(*s) > 1024 || !utf8.ValidString(*s) || strings.ContainsRune(*s, 0) {
			return fmt.Errorf("invalid value %s", clean.LogQuote(*s))
		}
	}

	channels := f.Channels()

	if f.Channel != "" && len(channels) == 0 {
		return fmt.Errorf("unknown channel %s", clean.LogQuote(f.Channel))
	}

	for _, name := range channels {
		channel, action, found := strings.Cut(name, "/")

		if !slices.Contains(activity.Channels, activity.Channel(channel)) {
			return fmt.Errorf("unknown channel %s", clean.LogQuote(name))
		} else if found && !auditEventAction.MatchString(action) {
			return fmt.Errorf("invalid action %s", clean.LogQuote(name))
		}
	}

	if f.Source != "" && !slices.Contains(activity.Sources, f.Source) {
		return fmt.Errorf("unknown source %s", clean.LogQuote(f.Source))
	} else if f.Outcome != "" && !slices.Contains(activity.Outcomes, f.Outcome) {
		return fmt.Errorf("unknown outcome %s", clean.LogQuote(f.Outcome))
	} else if f.Action != "" && !auditEventAction.MatchString(f.Action) {
		return fmt.Errorf("invalid action %s", clean.LogQuote(f.Action))
	} else if f.UID != "" && !auditEventUID.MatchString(f.UID) {
		return fmt.Errorf("invalid uid %s", clean.LogQuote(f.UID))
	}

	if f.IP != "" {
		ip, err := header.ParseIP(f.IP)

		if err != nil {
			return fmt.Errorf("invalid ip address %s", clean.LogQuote(f.IP))
		}

		f.IP = ip
	}

	after, until, err := f.Period()

	if err != nil {
		return err
	} else if !after.IsZero() && !until.IsZero() && !after.Before(until) {
		return fmt.Errorf("the period ends before it starts")
	}

	return nil
}

// Channels returns the channels, which can include an action, or nil if there is no filter.
func (f *SearchAuditEvents) Channels() (result []string) {
	for s := range strings.SplitSeq(f.Channel, ",") {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(result, s) {
			result = append(result, s)
		}
	}

	return result
}

// Period returns the time range in UTC, in which a zero time is no limit.
func (f *SearchAuditEvents) Period() (after, until time.Time, err error) {
	if after, err = auditEventTime(f.After); err != nil {
		return after, until, err
	}

	until, err = auditEventTime(f.Until)

	return after, until, err
}

// auditEventTime parses a date, which starts at midnight UTC, or a time with a time zone.
func auditEventTime(s string) (t time.Time, err error) {
	if s == "" {
		return t, nil
	} else if t, err = time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	} else if t, err = time.Parse(time.RFC3339, s); err != nil {
		return t, fmt.Errorf("invalid time %s, use a format like 2026-12-29 or 2026-12-29T10:15:00Z", clean.LogQuote(s))
	}

	return t.UTC(), nil
}
