package api

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// parseUploadMtime parses a client-side file modification time sent with an upload, either as Unix seconds or
// as an RFC 3339 timestamp. Empty, out-of-range, and future values are rejected.
func parseUploadMtime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)

	if value == "" {
		return time.Time{}, errors.New("empty value")
	}

	var mtime time.Time

	if unix, err := strconv.ParseInt(value, 10, 64); err == nil {
		if unix <= 0 {
			return time.Time{}, fmt.Errorf("invalid unix timestamp %d", unix)
		} else if unix > time.Now().Unix() {
			return time.Time{}, errors.New("timestamp is in the future")
		}

		mtime = time.Unix(unix, 0).UTC()
	} else if parsed, parseErr := time.Parse(time.RFC3339, value); parseErr == nil {
		mtime = parsed.UTC()
	} else {
		return time.Time{}, errors.New("unsupported time format")
	}

	if mtime.Unix() <= 0 {
		return time.Time{}, errors.New("time is out of range")
	} else if mtime.After(time.Now()) {
		return time.Time{}, errors.New("time is in the future")
	}

	return mtime, nil
}

// setUploadFileMtime sets the modification time of a saved upload on disk.
func setUploadFileMtime(fileName string, mtime time.Time) error {
	if fileName == "" || mtime.IsZero() {
		return errors.New("invalid file name or modification time")
	}

	return os.Chtimes(fileName, time.Time{}, mtime)
}
