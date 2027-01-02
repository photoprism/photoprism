/*
Package audit stores the actions that package activity reports in audit_events, as a chain of signed entries, and checks
and removes them. It does nothing until an edition configures it, and never delays or fails the request that it records.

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
package audit

import (
	"sync/atomic"
	"time"

	"github.com/photoprism/photoprism/internal/event/activity"
)

// Options configures recording.
type Options struct {
	Signer    func(create bool) (Signer, error) // Opens the key, and creates it only if create is true.
	KeysPath  string                            // Folder of the head file.
	Retention time.Duration                     // Entries are kept forever if it is not positive.
	ReadOnly  bool                              // Named in the start entry, while entity.KeepTables keeps the tables.
	Disabled  bool                              // Nothing is recorded, but existing entries can be checked and expire.
}

// Signer signs the canonical bytes of an entry.
type Signer interface {
	Sign(data []byte) []byte
	KeyID() string
}

// current is the recorder set by Configure, or nil if recording is off.
var current atomic.Pointer[recorder]

// Configure switches recording on, unless it is disabled, without writing anything. It does not affect a server that
// already records.
func Configure(opt Options) {
	if r := current.Load(); r != nil && r.running() {
		return
	}

	current.Store(newRecorder(opt))

	if opt.Disabled {
		activity.SetRecorder(nil)
	} else {
		activity.SetRecorder(record)
	}
}

// Disable switches recording off, for tests of other packages.
func Disable() {
	Close(0)
	activity.SetRecorder(nil)
	current.Store(nil)
}

// Enabled reports whether actions are stored. Use activity.Enabled to find out whether they have to be reported.
func Enabled() bool {
	return enabled() != nil
}

// Configured reports whether existing entries can be checked and expire, also while recording is disabled.
func Configured() bool {
	return current.Load() != nil
}

// Disabled reports whether recording is disabled by the options.
func Disabled() bool {
	r := current.Load()
	return r != nil && r.opt.Disabled
}

// enabled returns the recorder, or nil if recording is off.
func enabled() *recorder {
	if r := current.Load(); r != nil && !r.opt.Disabled {
		return r
	}

	return nil
}

// Start starts the writer of a server, so that activity.Record does not wait for the database, records the start, and
// runs Daily in the background. After an error, which CurrentStatus reports as well, the writer tries again.
func Start() error {
	if r := enabled(); r != nil {
		return r.start()
	}

	return nil
}

// record stores an action. A server queues it, while a command writes it before the function returns.
func record(e activity.Event) {
	if r := enabled(); r != nil {
		r.record(eventItem(e))
	}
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
	if r := enabled(); r != nil {
		return r.currentStatus()
	}

	return Status{}
}
