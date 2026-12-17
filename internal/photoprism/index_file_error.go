package photoprism

import (
	"strings"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/txt"
)

// fileErrorLine is an error message without a trailing stack trace; it keeps the error chain, so clean.Error
// removes its paths.
type fileErrorLine struct {
	msg string
	err error
}

// Error returns the message without the stack trace.
func (e fileErrorLine) Error() string {
	return e.msg
}

// Unwrap returns the error the message was taken from.
func (e fileErrorLine) Unwrap() error {
	return e.err
}

// fileError returns the text stored as the error of an indexed file: the message without a trailing stack trace
// and without the file paths its error chain carries, shortened to the column size.
func fileError(err error) string {
	if err == nil {
		return ""
	}

	msg := err.Error()

	// Recovered panics append "\nstack:", and libvips errors "\nStack:", followed by the trace.
	for _, marker := range []string{"\nstack:", "\nStack:"} {
		if i := strings.Index(msg, marker); i >= 0 {
			msg = msg[:i]
		}
	}

	return clean.ErrorBytes(fileErrorLine{msg: msg, err: err}, txt.ClipError)
}
