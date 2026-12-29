/*
Package activity reports who did what: uploads, downloads, changes, deletions, sign-ins, and account changes. It passes
each action on to the function set with SetRecorder, and does nothing without one. It does not use the message hub.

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

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// Recorder receives the actions that are reported. The action waits until it returns.
type Recorder func(e Event)

// recorder holds the function set by SetRecorder, or nil.
var recorder atomic.Pointer[Recorder]

// SetRecorder sets the function that receives all actions, including sign-ins, instead of the previous one. Passing nil
// removes it.
func SetRecorder(r Recorder) {
	if r == nil {
		event.SetSessionRecorder(nil)
		recorder.Store(nil)
		return
	}

	recorder.Store(&r)
	event.SetSessionRecorder(recordSession)
}

// Enabled reports whether actions are received, so that what is only needed to report them can be skipped otherwise.
func Enabled() bool {
	return recorder.Load() != nil
}

// Record reports an action, and does nothing if none is received. A command may write it to the database before Record
// returns, so it must not be called within a transaction.
func Record(e Entry) {
	r := recorder.Load()

	if r == nil {
		return
	}

	defer func() {
		if err := recover(); err != nil {
			event.SystemError([]string{"audit", "failed to record %s/%s", "%s"},
				clean.Log(string(e.Channel)), clean.Log(string(e.Action)), clean.Log(fmt.Sprint(err)))
		}
	}()

	(*r)(NewEvent(e))
}
