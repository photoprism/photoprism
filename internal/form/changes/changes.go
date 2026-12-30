/*
Package changes describes which fields of an item were changed, with their previous and new values.
It imports no other PhotoPrism package.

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
package changes

import (
	"maps"
	"slices"
)

// Change is the previous and new value of a field, complete and with its type.
type Change struct {
	Old, New       any
	OldSrc, NewSrc string
	Names          map[string]string // Names of the items to which the values refer, by ID.
	Secret         bool              // The field was changed, the values are left out.
}

// Changes maps the changed fields of an item to their values.
type Changes map[string]Change

// Fields returns the names of the changed fields in alphabetical order.
func (c Changes) Fields() []string {
	return slices.Sorted(maps.Keys(c))
}
