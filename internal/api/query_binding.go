package api

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin/binding"
)

// errMissingRequestURL is returned when a request to bind has no URL.
var errMissingRequestURL = errors.New("missing request url")

// QueryForm binds the URL query parameters of a request and never reads its body, so search
// handlers bind their forms with it. Like binding.Form, it refuses a query that cannot be parsed.
var QueryForm binding.Binding = queryFormBinding{}

// queryFormBinding implements QueryForm.
type queryFormBinding struct{}

// Name returns the name of the binding.
func (queryFormBinding) Name() string {
	return "query"
}

// Bind validates the raw query of the request and binds its values to obj.
func (queryFormBinding) Bind(req *http.Request, obj any) error {
	if req == nil || req.URL == nil {
		return errMissingRequestURL
	}

	if _, err := url.ParseQuery(req.URL.RawQuery); err != nil {
		return err
	}

	return binding.Query.Bind(req, obj)
}
