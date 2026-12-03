package client

import "net/http"

// NoRedirect is an http.Client CheckRedirect function that returns the redirect response to the caller
// instead of following it.
func NoRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}
