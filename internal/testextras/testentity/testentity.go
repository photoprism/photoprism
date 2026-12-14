/*
Package testentity provides testing cleanup and validation capabilities.
Do not reference this package in any go filename that does not end in _test.go!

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
package testentity

import (
	"os"
	"strings"

	"github.com/photoprism/photoprism/internal/event"
)

var log = event.Log
var allowRemoveNew = false

func init() {
	cn := os.Getenv("PHOTOPRISM_TEST_CLEANUPNEW")
	if strings.ToLower(cn) == "true" {
		allowRemoveNew = true
	}
}
