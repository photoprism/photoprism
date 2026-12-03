package hub

import (
	"errors"
	"net"
	"net/http"
	"runtime"
)

// requestAttempts is the number of times sendRequest sends a request before it gives up.
const requestAttempts = 3

// Request represents basic environment specs for debugging.
type Request struct {
	ClientVersion string `json:"ClientVersion"`
	ClientSerial  string `json:"ClientSerial"`
	ClientOS      string `json:"ClientOS"`
	ClientArch    string `json:"ClientArch"`
	ClientCPU     int    `json:"ClientCPU"`
	ClientEnv     string `json:"ClientEnv"`
	ClientRuntime string `json:"ClientRuntime"`
	ClientOpt     string `json:"ClientOpt"`
	PartnerID     string `json:"PartnerID"`
	ApiToken      string `json:"ApiToken"` //nolint:gosec // G117: Hub API token payload field.
}

// ClientOpt hooks let tests and extensions append optional context information
// to Hub requests; callers may replace the function to emit custom strings.
var ClientOpt = func() string {
	return ""
}

// NewRequest creates a new backend key request instance.
func NewRequest(version, serial, env, clientRuntime, partnerId, token string) *Request {
	return &Request{
		ClientVersion: version,
		ClientSerial:  serial,
		ClientOS:      runtime.GOOS,
		ClientArch:    runtime.GOARCH,
		ClientCPU:     runtime.NumCPU(),
		ClientEnv:     env,
		ClientRuntime: clientRuntime,
		ClientOpt:     ClientOpt(),
		PartnerID:     partnerId,
		ApiToken:      token,
	}
}

// sendRequest sends req with client up to requestAttempts times until one attempt returns a response.
// It retries only when the connection could not be established, so the service processes the body at most
// once, and each retry sends a copy of req with a fresh body from GetBody. The first attempt's error is returned
// when none succeeds.
func sendRequest(client *http.Client, req *http.Request) (*http.Response, error) {
	var firstErr error

	for i := range requestAttempts {
		attempt := req

		if i > 0 {
			if req.GetBody == nil {
				break
			}

			body, err := req.GetBody()

			if err != nil {
				break
			}

			attempt = req.Clone(req.Context())
			attempt.Body = body
		}

		// #nosec G704 callers validate the request URL with ValidateServiceURL.
		r, err := client.Do(attempt)

		if err == nil {
			return r, nil
		} else if firstErr == nil {
			firstErr = err
		}

		if !retryable(err) {
			break
		}
	}

	return nil, firstErr
}

// retryable reports whether err shows that the connection to the service or its proxy could not be
// established, so the request was not sent and may be sent again.
func retryable(err error) bool {
	var dnsErr *net.DNSError
	var opErr *net.OpError

	if errors.As(err, &dnsErr) {
		return true
	}

	return errors.As(err, &opErr) && (opErr.Op == "dial" || opErr.Op == "proxyconnect")
}
