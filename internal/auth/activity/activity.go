/*
Package activity records who did what: uploads, downloads, changes, deletions, sign-ins, and account changes.
It does nothing until an edition configures it, and never delays or fails the request that records an action.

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
package activity

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// Options configures recording.
type Options struct {
	Signer    func(create bool) (Signer, error) // Opens the key, and creates it only if create is true.
	KeysPath  string                            // Folder of the head file.
	Retention time.Duration                     // Entries are kept forever if it is not positive.
	ReadOnly  bool                              // Named in the start entry, while entity.KeepTables keeps the tables.
}

// Signer signs the canonical bytes of an entry.
type Signer interface {
	Sign(data []byte) []byte
	KeyID() string
}

// current is the recorder set by Configure, or nil if recording is off.
var current atomic.Pointer[recorder]

// Configure switches recording on without writing anything. It does not affect a server that already records.
func Configure(opt Options) {
	if r := current.Load(); r != nil && r.running() {
		return
	}

	current.Store(newRecorder(opt))
	event.SetSessionRecorder(recordSession)
}

// Disable switches recording off, for tests of other packages.
func Disable() {
	Close(0)
	event.SetSessionRecorder(nil)
	current.Store(nil)
}

// Enabled reports whether recording was switched on.
func Enabled() bool {
	return current.Load() != nil
}

// Start starts the writer of a server, so that Record does not wait for the database, records the start, and checks the
// existing entries in the background. After an error, which CurrentStatus reports as well, the writer tries again.
func Start() error {
	if r := current.Load(); r != nil {
		return r.start()
	}

	return nil
}

// Record records an action, and does nothing unless recording was switched on. A server queues it, while a command
// writes it before Record returns, so it must not be called within a transaction.
func Record(e Entry) {
	r := current.Load()

	if r == nil {
		return
	}

	defer func() {
		if err := recover(); err != nil {
			event.SystemError([]string{"audit", "failed to record %s/%s", "%s"},
				clean.Log(string(e.Channel)), clean.Log(string(e.Action)), clean.Log(fmt.Sprint(err)))
		}
	}()

	r.record(newItem(e))
}

// Close writes the queued entries, records the stop, and stops the writer. Entries that are not written before the
// timeout are lost.
func Close(timeout time.Duration) {
	if r := current.Load(); r != nil {
		r.close(timeout)
	}
}

// CurrentStatus returns the current recording status.
func CurrentStatus() Status {
	if r := current.Load(); r != nil {
		return r.currentStatus()
	}

	return Status{}
}
