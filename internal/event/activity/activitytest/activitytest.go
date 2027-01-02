/*
Package activitytest records activity in tests of other packages and returns what was written.

Copyright (c) 2018 - 2026 PhotoPrism UG. All rights reserved.

	This program is free software: you can redistribute it and/or modify
	it under Version 3 of the GNU Affero General Public License (the "AGPL"):
	<https://docs.photoprism.app/license/agpl>

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
	GNU Affero General Public License for more details.

	The AGPL is supplemented by our Trademark and Brand Guidelines,
	which describe how our Brand Assets may be used:
	<https://www.photoprism.app/trademark/>

Feel free to send an email to hello@photoprism.app if you have questions,
want to support our work, or just want to say hello.

Additional information can be found in our Developer Guide:
<https://docs.photoprism.app/developer-guide/>
*/
package activitytest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
)

// Log returns the entries recorded since Start.
type Log struct {
	t     *testing.T
	first uint
	opt   audit.Options
}

// Event is a recorded entry with its decoded JSON values.
type Event struct {
	entity.AuditEvent
	Values  map[string]any
	Targets map[string]map[string]any // Changed fields by the UID of the target.
}

// signer signs entries with a fixed key.
type signer struct{}

// Sign returns the signature of data.
func (signer) Sign(data []byte) []byte {
	h := hmac.New(sha256.New, []byte("test"))
	h.Write(data)

	return h.Sum(nil)
}

// KeyID returns the fingerprint of the key.
func (signer) KeyID() string { return "test" }

// OpenDb opens the test database of a package that needs no fixtures, with empty tables for the models and for audit
// events. The returned function closes it.
func OpenDb(models ...any) (closeDb func()) {
	conn := &entity.DbConn{Driver: os.Getenv("PHOTOPRISM_TEST_DRIVER"), Dsn: os.Getenv("PHOTOPRISM_TEST_DSN")}

	if conn.Dsn == "" || conn.Driver == "" || dsn.ParseDriver(conn.Driver) == dsn.DriverSQLite3 {
		conn = &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: ".activitytest.db"}
		_ = os.Remove(conn.Dsn)
	}

	conn.Dsn = entity.TestDbDSN(conn.Driver, conn.Dsn)
	entity.SetDbProvider(conn)

	for _, model := range append(models, &entity.AuditEvent{}, &entity.AuditEventTarget{}, &entity.AuditEventHead{}) {
		if err := errors.Join(conn.Db().Migrator().DropTable(model), entity.CreateTable(conn.Db(), model)); err != nil {
			panic(err)
		}
	}

	return func() {
		conn.Close()
		fs.PurgeTestDbFiles(".", false)
	}
}

// Start switches recording on until the test ends. Entries are written at once, as in a command. The tables are
// emptied, since the signed chain of an earlier test ends in another folder.
func Start(t *testing.T) *Log {
	t.Helper()

	keysPath := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(keysPath, fs.AuditKeyFile), []byte("test"), fs.ModeSecretFile))

	Reset(t)

	opt := audit.Options{KeysPath: keysPath, Signer: func(bool) (audit.Signer, error) { return signer{}, nil }}

	audit.Configure(opt)
	t.Cleanup(audit.Disable)

	return &Log{t: t, opt: opt}
}

// SetDisabled sets whether recording is disabled by the options, as in a command that is run with others.
func (l *Log) SetDisabled(disabled bool) {
	l.opt.Disabled = disabled
	audit.Configure(l.opt)
}

// Reset empties the tables, as in a new database.
func Reset(t *testing.T) {
	t.Helper()

	for _, m := range []any{&entity.AuditEventTarget{}, &entity.AuditEvent{}, &entity.AuditEventHead{}} {
		require.NoError(t, entity.UnscopedDb().Where("1 = 1").Delete(m).Error)
	}

	require.NoError(t, entity.CreateAuditEventHead(entity.UnscopedDb()))
}

// Events returns the entries since the last call in their order.
func (l *Log) Events() (result []Event) {
	l.t.Helper()

	var rows []entity.AuditEvent
	require.NoError(l.t, entity.UnscopedDb().Where("id > ?", l.first).Order("id").Find(&rows).Error)

	for _, row := range rows {
		// The outcomes that can be searched for include all that are recorded.
		if row.Outcome != "" {
			assert.Contains(l.t, activity.Outcomes, row.Outcome)
		}

		e := Event{AuditEvent: row, Values: decode(l.t, row.Data), Targets: make(map[string]map[string]any)}

		var targets []entity.AuditEventTarget
		require.NoError(l.t, entity.UnscopedDb().Where("event_id = ?", row.ID).Find(&targets).Error)

		for _, target := range targets {
			e.Targets[target.TargetUID] = decode(l.t, target.Changes)
		}

		l.first = row.ID
		result = append(result, e)
	}

	return result
}

// One returns the only entry since the last call and checks its channel and action.
func (l *Log) One(channel activity.Channel, action activity.Action) Event {
	l.t.Helper()

	events := l.Events()
	require.Len(l.t, events, 1, "events: %v", Names(events))
	assert.Equal(l.t, []string{string(channel) + "/" + string(action)}, Names(events))

	return events[0]
}

// Names returns the channels and actions of the entries, e.g. "session/login".
func Names(events []Event) (result []string) {
	for _, e := range events {
		result = append(result, e.Channel+"/"+e.Action)
	}

	return result
}

// JSON returns all values of the entry, to search them for secrets.
func (e Event) JSON() string {
	b, err := json.Marshal([]any{e.AuditEvent, string(e.Data), e.Targets})

	if err != nil {
		return err.Error()
	}

	return string(b)
}

// decode returns the members of a JSON object.
func decode(t *testing.T, data []byte) (result map[string]any) {
	t.Helper()

	if len(data) > 0 {
		require.NoError(t, json.Unmarshal(data, &result))
	}

	return result
}
