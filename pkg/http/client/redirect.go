package client

import (
	"fmt"
	"net/http"
)

// NoRedirect is an http.Client CheckRedirect function that returns the redirect response to the caller
// instead of following it.
func NoRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// MaxRedirects is the number of requests after which LimitRedirects stops following redirects.
const MaxRedirects = 10

// LimitRedirects returns an error once a request has been redirected MaxRedirects times, for use in a
// CheckRedirect function that also checks the redirect target.
func LimitRedirects(via []*http.Request) error {
	if len(via) >= MaxRedirects {
		return fmt.Errorf("stopped after %d redirects", MaxRedirects)
	}

	return nil
}
