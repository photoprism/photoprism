package dl

import (
	"bufio"
	"errors"
	"strings"
)

// YoutubedlError is a error from youtube-dl
type YoutubedlError string

func (e YoutubedlError) Error() string {
	return string(e)
}

// stderrError returns the message of the last "ERROR: " line yt-dlp wrote to stderr, or an empty string.
func stderrError(stderr string) (message string) {
	const errorPrefix = "ERROR: "

	scanner := bufio.NewScanner(strings.NewReader(stderr))

	for scanner.Scan() {
		if line := scanner.Text(); strings.HasPrefix(line, errorPrefix) {
			message = line[len(errorPrefix):]
		}
	}

	return message
}

// ErrNotAPlaylist error when single entry when expected a playlist
var ErrNotAPlaylist = errors.New("single entry when expected a playlist")

// ErrNotASingleEntry error when playlist when expected a single entry
var ErrNotASingleEntry = errors.New("playlist when expected a single entry")

// ErrPlaylistEmpty indicates that yt-dlp returned a playlist response with zero usable entries.
var ErrPlaylistEmpty = errors.New("playlist returned no entries")
