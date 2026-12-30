package activity

import (
	"maps"
	"strings"
	"time"

	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/txt/clip"
)

const (
	// eventOverhead is the estimated memory an event uses besides its path, message, data, and targets.
	eventOverhead = 4096
	// targetOverhead is the estimated memory a target uses besides its changes.
	targetOverhead = 160
	// maxEventBytes is the size above which the values of the changed fields are left out.
	maxEventBytes = 32 << 20
)

// Event is an entry in the form in which it is passed on. It must be created by NewEvent, which limits the size of texts
// and sanitizes them for display, except for Fields and the values in Changes, which may hold invisible characters.
// ForwardedFor is not verified. The lists may be shared with other receivers, so they must not be changed.
type Event struct {
	Actor
	Time     time.Time // UTC, with fractions of a second.
	OwnerUID string
	Channel  Channel
	Action   Action
	Outcome  string
	Status   int
	Severity level.Severity
	Path     string
	Message  string
	Data     string // JSON object, or empty.
	Targets  []EventTarget
	Size     int // Estimated memory in bytes.
}

// EventTarget is an affected item of an event, which names each item once.
type EventTarget struct {
	UID     string
	Changes string   // JSON object with the changed fields, or empty.
	Fields  []string // Names of the changed fields as they were passed, not sanitized.
}

// NewEvent converts an entry, so that the values it refers to can change afterwards. Every text fits its column in
// entity.AuditEvent, since a database that shortens it would invalidate the signature.
func NewEvent(e Entry) Event {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}

	if e.Severity == 0 {
		e.Severity = level.Info
	}

	result := Event{
		Actor:    cleanActor(e.Actor),
		Time:     e.Time.UTC(),
		OwnerUID: cleanBytes(e.OwnerUID, 42),
		Channel:  Channel(cleanBytes(string(e.Channel), 32)),
		Action:   Action(cleanBytes(string(e.Action), 32)),
		Outcome:  cleanBytes(e.Outcome, 32),
		Status:   min(max(e.Status, 0), 999),
		Severity: e.Severity,
		Path:     strings.Clone(clean.ClipMiddle(clean.Display(e.Path), 1024)),
		Message:  strings.Clone(clean.ClipMiddle(clean.Display(e.Message), 2048)),
		Data:     encodeData(e.Data, 4096),
		Targets:  newEventTargets(e.Targets),
	}

	result.Size = eventOverhead + len(result.Path) + len(result.Message) + len(result.Data)

	for _, t := range result.Targets {
		result.Size += targetOverhead + len(t.Changes)
	}

	if result.Size > maxEventBytes {
		result.omitValues()
	}

	return result
}

// omitValues keeps only the names of the changed fields where this saves memory.
func (e *Event) omitValues() {
	for i, t := range e.Targets {
		if omitted := OmittedChanges(t.Fields); len(omitted) < len(t.Changes) {
			e.Targets[i].Changes = omitted
			e.Size -= len(t.Changes) - len(omitted)
		}
	}
}

// cleanActor returns the actor with sanitized values.
func cleanActor(a Actor) Actor {
	return Actor{
		UserUID:      cleanBytes(a.UserUID, 42),
		UserName:     cleanText(a.UserName, 200),
		UserRole:     cleanText(a.UserRole, 64),
		ClientUID:    cleanBytes(a.ClientUID, 42),
		ClientName:   cleanText(a.ClientName, 200),
		AuthProvider: cleanBytes(a.AuthProvider, 128),
		AuthMethod:   cleanBytes(a.AuthMethod, 128),
		SessionRef:   cleanBytes(a.SessionRef, 16),
		Source:       cleanBytes(a.Source, 16),
		Endpoint:     cleanBytes(a.Endpoint, 255),
		ClientIP:     cleanText(a.ClientIP, 64),
		RemoteAddr:   cleanText(a.RemoteAddr, 64),
		ForwardedFor: cleanForwarded(a.ForwardedFor, 255),
		UserAgent:    cleanText(a.UserAgent, 512),
	}
}

// newEventTargets converts the targets of an entry, merging those with the same UID, e.g. several files of a picture.
func newEventTargets(list []Target) []EventTarget {
	if len(list) == 0 {
		return nil
	}

	index := make(map[string]int, len(list))
	merged := make([]Target, 0, len(list))

	for _, t := range list {
		uid := cleanBytes(t.UID, 42)

		if uid == "" {
			continue
		} else if i, ok := index[uid]; ok {
			merged[i].Changes = mergeChanges(merged[i].Changes, t.Changes)
			continue
		}

		index[uid] = len(merged)
		merged = append(merged, Target{UID: uid, Changes: t.Changes})
	}

	result := make([]EventTarget, len(merged))

	for i, t := range merged {
		result[i] = EventTarget{UID: t.UID, Changes: encodeChanges(t.Changes), Fields: t.Changes.Fields()}
	}

	return result
}

// mergeChanges returns the changes of a followed by those of b, without modifying either.
func mergeChanges(a, b changes.Changes) changes.Changes {
	if len(a) == 0 {
		return b
	} else if len(b) == 0 {
		return a
	}

	result := maps.Clone(a)

	for name, c := range b {
		if first, ok := result[name]; ok {
			c.Old, c.OldSrc, c.Secret = first.Old, first.OldSrc, c.Secret || first.Secret
			c.Names = mergeNames(first.Names, c.Names)
		}

		result[name] = c
	}

	return result
}

// mergeNames returns the names in both maps, without modifying either.
func mergeNames(a, b map[string]string) map[string]string {
	if len(a) == 0 {
		return b
	}

	result := maps.Clone(a)
	maps.Copy(result, b)

	return result
}

// cleanText sanitizes a value for a column whose size is measured in characters. The result is a copy, as a part of a
// long value, such as a request header, would keep all of it in memory.
func cleanText(s string, size int) string {
	return strings.Clone(clean.DisplayRunes(s, size))
}

// cleanForwarded sanitizes a list of forwarded addresses. A long one keeps its end, where proxies add the address of
// the client that sent the request to them.
func cleanForwarded(s string, size int) string {
	return strings.Clone(strings.TrimSpace(clip.Middle(clean.Display(clip.Ends(s, 8*size)), size, 4*size/5)))
}

// cleanBytes sanitizes a value for a column whose size is measured in bytes.
func cleanBytes(s string, size int) string {
	return strings.Clone(clip.Bytes(clean.DisplayRunes(s, size), size))
}
