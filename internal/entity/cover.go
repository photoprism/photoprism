package entity

import (
	"fmt"

	"github.com/photoprism/photoprism/pkg/clean"
)

// coverThumb returns the cover value of a form, cleaned, or ErrInvalidValue if a new value is neither a file
// hash nor a crop name, or names no file in the library. An unchanged or empty value is not checked.
func coverThumb(value, current string) (string, error) {
	if value == current {
		return clean.StripControl(value), nil
	}

	value = clean.StripControl(value)

	if value == "" || value == current {
		return value, nil
	}

	thumb := clean.Thumb(value)

	if thumb == "" {
		thumb = clean.ThumbCrop(value)
	}

	if thumb == "" {
		return "", fmt.Errorf("%w: invalid thumb", ErrInvalidValue)
	}

	if err := coverFileExists(thumb[:40]); err != nil {
		return "", err
	}

	return thumb, nil
}

// coverFileExists returns ErrInvalidValue if no file in the library has the hash of a cover.
func coverFileExists(hash string) error {
	if found, err := FileHashExists(hash); err != nil {
		return err
	} else if !found {
		return fmt.Errorf("%w: unknown thumb", ErrInvalidValue)
	}

	return nil
}
