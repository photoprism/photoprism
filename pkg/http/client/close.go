package client

import (
	"io"
	"net/http"
)

// MaxDrainBytes limits how much of an unread response body DrainAndClose reads before closing it.
const MaxDrainBytes = 64 << 10

// DrainAndClose reads up to MaxDrainBytes of what remains of a response body and closes it.
// Reading the body to its end lets the transport return the connection to the pool.
func DrainAndClose(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}

	_, _ = io.CopyN(io.Discard, resp.Body, MaxDrainBytes)
	_ = resp.Body.Close()
}
