package cluster

import (
	"fmt"
	"net/http"

	"github.com/photoprism/photoprism/pkg/clean"
)

// InstanceRedirectError reports a redirect an instance answered a Portal request with. The URLs it
// holds are redacted.
type InstanceRedirectError struct {
	NodeUUID   string
	Url        string
	Location   string
	StatusCode int
}

// Error names the node, the requested URL and the redirect target, so the operator can correct the node's URL.
func (e *InstanceRedirectError) Error() string {
	if e.Location == "" {
		return fmt.Sprintf("node %s answers %s with a redirect (status %d), set its advertise URL to the URL the instance serves",
			clean.Log(e.NodeUUID), clean.LogUri(e.Url), e.StatusCode)
	}

	return fmt.Sprintf("node %s redirects %s to %s (status %d), set its advertise URL to the URL the instance serves",
		clean.Log(e.NodeUUID), clean.LogUri(e.Url), clean.LogUri(e.Location), e.StatusCode)
}

// InstanceRedirect returns an *InstanceRedirectError if resp has a 3xx status, and nil otherwise.
func InstanceRedirect(nodeUUID, requestUrl string, resp *http.Response) error {
	location, ok := redirectFrom(resp)

	if !ok {
		return nil
	}

	return &InstanceRedirectError{NodeUUID: nodeUUID, Url: redactedConfiguredUrl(requestUrl), Location: location, StatusCode: resp.StatusCode}
}
