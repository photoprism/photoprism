/*
Package mountinfo parses the mount table of a Linux process, as found in /proc/self/mountinfo.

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
package mountinfo

import (
	"strconv"
	"strings"
)

// File is the mount table of the current process on Linux.
const File = "/proc/self/mountinfo"

// Mount holds the fields of a mountinfo line that callers use; paths and the file system type are unescaped.
type Mount struct {
	Root         string
	MountPoint   string
	Options      string
	FSType       string
	Source       string
	SuperOptions string
}

// ParseLine returns the fields of a mountinfo line and whether its mount point is complete, i.e. another
// field follows it. Fields are separated by single spaces, since other whitespace may be part of a path.
// FSType, Source and SuperOptions stay empty when the line has no "-" separator, e.g. if it was cut short.
func ParseLine(line string) (m Mount, ok bool) {
	fields := strings.Split(line, " ")

	if len(fields) <= 5 {
		return m, false
	}

	m.Root = Unescape(fields[3])
	m.MountPoint = Unescape(fields[4])
	m.Options = fields[5]

	// Optional fields follow the mount options until a single "-".
	for i := 6; i < len(fields); i++ {
		if fields[i] != "-" {
			continue
		}

		if i+1 < len(fields) {
			m.FSType = Unescape(fields[i+1])
		}

		if i+2 < len(fields) {
			m.Source = Unescape(fields[i+2])
		}

		if i+3 < len(fields) {
			m.SuperOptions = fields[i+3]
		}

		break
	}

	return m, true
}

// Unescape decodes the octal escapes the kernel writes in a mountinfo path, e.g. \040 for a space.
func Unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}

	var b strings.Builder

	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}

		b.WriteByte(s[i])
	}

	return b.String()
}
