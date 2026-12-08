package oidc

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/zitadel/oidc/v3/pkg/client"
	"github.com/zitadel/oidc/v3/pkg/client/rp"
	utils "github.com/zitadel/oidc/v3/pkg/http"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

const (
	// codeExchangeBodyLimit is the number of response body bytes kept as the cause of a failed code exchange.
	codeExchangeBodyLimit = 1024
	// codeExchangeUnparsed marks a cause that is followed by the unparsed provider response, which is not logged.
	codeExchangeUnparsed = "failed to unmarshal response"
	// pkceCookie is the name of the cookie in which the rp package stores the PKCE code verifier.
	pkceCookie = "pkce"
)

// Client represents an OpenID Connect (OIDC) Relying Party Client.
type Client struct {
	rp.RelyingParty
	insecure bool
	prompt   []string
}

// NewClient creates a new OpenID Connect (OIDC) Relying Party (RP) client using the provided discovery URL,
// client credentials, scopes, authorization prompt, and site URL. With portal set, the issuer is the Portal
// and no request follows a redirect.
func NewClient(issuerUri *url.URL, oidcClient, oidcSecret, oidcScopes, oidcPrompt, siteUrl string, insecure, portal bool) (result *Client, err error) {
	if issuerUri == nil {
		err = errors.New("issuer uri required")
		event.AuditErr([]string{"oidc", "provider", status.Error(err)})
		return nil, errors.New("issuer uri required")
	} else if !insecure && issuerUri.Scheme != "https" {
		err = errors.New("issuer uri must use https")
		event.AuditErr([]string{"oidc", "provider", status.Error(err)})
		return nil, err
	}

	// Get redirect URL based on site URL.
	redirectUrl, urlErr := RedirectURL(siteUrl)

	if urlErr != nil {
		event.AuditErr([]string{"oidc", "redirect url", status.Error(urlErr)})
		return nil, urlErr
	}

	// Generate cryptographic keys.
	var hashKey, encryptKey []byte

	if hashKey, err = rnd.RandomBytes(16); err != nil {
		event.AuditErr([]string{"oidc", "hash key", status.Error(err)})
		return nil, err
	}

	if encryptKey, err = rnd.RandomBytes(16); err != nil {
		event.AuditErr([]string{"oidc", "encrypt key", status.Error(err)})
		return nil, err
	}

	// Create cookie handler. The short-lived state (CSRF defense) and PKCE
	// code_verifier cookies keep the Secure attribute on HTTPS deployments; it is
	// only dropped when running insecurely (HTTP issuer / relaxed TLS), gated by the
	// same flag that already permits a non-HTTPS issuer.
	var cookieOpts []utils.CookieHandlerOpt
	if insecure {
		cookieOpts = append(cookieOpts, utils.WithUnsecure())
	}
	// Scope the cookies to the OIDC endpoints under the instance base path instead
	// of the library default Path=/, so they survive to the callback without relying
	// on a shared-domain reverse proxy rewriting the Set-Cookie path.
	cookieOpts = append(cookieOpts, utils.WithPath(CookiePath(siteUrl)))
	cookieHandler := utils.NewCookieHandler(hashKey, encryptKey, cookieOpts...)

	// Create HTTP client.
	httpClient := HttpClient(insecure)

	if portal {
		httpClient = PortalHttpClient(insecure)
	}

	// Set OIDC Relying Party client options.
	clientOpt := []rp.Option{
		rp.WithHTTPClient(httpClient),
		rp.WithCookieHandler(cookieHandler),
		rp.WithVerifierOpts(
			rp.WithIssuedAtOffset(5*time.Second),
			// Accept EdDSA — the PhotoPrism Portal OIDC OP signs ID tokens with
			// Ed25519 — alongside the default RS256 and the other common IdP
			// algorithms; the verifier otherwise rejects EdDSA-signed ID tokens
			// with "signature algorithm not supported".
			rp.WithSupportedSigningAlgorithms("RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "PS256", "PS384", "PS512", "EdDSA"),
			// Disable the library's strict nonce check: its default expects an empty
			// nonce and would reject every value we echo. PhotoPrism validates the
			// nonce itself on the callback (see CheckNonce and README "Nonce Handling").
			rp.WithNonce(nil),
		),
		rp.WithErrorHandler(func(w http.ResponseWriter, r *http.Request, errorType string, errorDesc string, state string) {
			event.AuditErr([]string{"oidc", "%s", "%s (state %s)"}, clean.LogQuote(errorType), clean.LogQuote(errorDesc), clean.LogQuote(state))
			w.WriteHeader(http.StatusInternalServerError)
			w.Header().Add("oidc_error", fmt.Sprintf("oidc: %s", errorDesc))
		}),
	}

	// Perform service discovery through the standardized /.well-known/openid-configuration endpoint.
	discover, err := client.Discover(context.TODO(), issuerUri.String(), httpClient)

	if err != nil {
		event.AuditErr([]string{"oidc", "provider", "service discovery", status.Error(err)})
		return nil, err
	}

	// If possible, use Proof of Key Code Exchange (PKCE).
	for _, v := range discover.CodeChallengeMethodsSupported {
		if v == oidc.CodeChallengeMethodS256 {
			clientOpt = append(clientOpt, rp.WithPKCE(cookieHandler))
		}
	}

	// Set default scopes if no scopes were specified.
	if oidcScopes == "" {
		oidcScopes = authn.OidcRequiredScopes
	}

	event.AuditDebug([]string{"oidc", "provider", "scopes", clean.LogQuote(oidcScopes)})

	// Parse scopes into string slice.
	scopes := clean.Scopes(oidcScopes)

	// Create RelyingParty provider.
	provider, err := rp.NewRelyingPartyOIDC(context.TODO(), issuerUri.String(), oidcClient, oidcSecret, redirectUrl, scopes, clientOpt...)

	if err != nil {
		event.AuditErr([]string{"oidc", "provider", status.Error(err)})
		return nil, err
	}

	if provider.IsPKCE() {
		event.AuditDebug([]string{"oidc", "provider", "pkce", "enabled"})
	} else {
		event.AuditDebug([]string{"oidc", "provider", "pkce", "disabled"})
	}

	// Validate the configured authorization prompt and drop unsupported values, so
	// a typo can never break the redirect to the identity provider.
	prompt, invalidPrompt := ParsePrompt(oidcPrompt)

	if len(invalidPrompt) > 0 {
		event.AuditWarn([]string{"oidc", "provider", "unsupported prompt %s", status.Skipped}, clean.Log(strings.Join(invalidPrompt, " ")))
	}

	// Return OIDC Client with RelyingParty provider.
	return &Client{
		RelyingParty: provider,
		insecure:     insecure,
		prompt:       prompt,
	}, nil
}

// AuthURLHandler redirects a browser to the login page of the configured OIDC identity provider.
func (c *Client) AuthURLHandler(ctx *gin.Context) {
	// Send a per-request nonce (stored in a signed, encrypted cookie) so the
	// provider reflects it back in the ID token; see README "Nonce Handling" for
	// the Cognito rationale. On generation or cookie failure, fall back to a
	// nonce-less redirect.
	var urlParams []rp.URLParamOpt

	if nonce, nonceErr := Nonce(); nonceErr != nil {
		event.AuditWarn([]string{"oidc", "nonce", status.Error(nonceErr)})
	} else if cookieErr := c.CookieHandler().SetCookie(ctx.Writer, NonceCookie, nonce); cookieErr != nil {
		event.AuditWarn([]string{"oidc", "nonce cookie", status.Error(cookieErr)})
	} else {
		urlParams = append(urlParams, rp.WithURLParam(nonceParam, nonce))
	}

	// Ask the provider to re-prompt (e.g. login or select_account) when configured,
	// so a previously rejected user is no longer silently re-authenticated via SSO.
	if len(c.prompt) > 0 {
		urlParams = append(urlParams, rp.WithPromptURLParam(c.prompt...))
	}

	handle := rp.AuthURLHandler(rnd.State, c, urlParams...)
	handle(ctx.Writer, ctx.Request)
}

// codeExchangeRecorder captures the OIDC code-exchange handler's status, headers,
// and the first codeExchangeBodyLimit bytes of its body, so a failure is reported
// to the caller instead of being written to the real response.
type codeExchangeRecorder struct {
	header http.Header
	status int
	body   []byte
}

// Header returns the recorded response headers.
func (w *codeExchangeRecorder) Header() http.Header { return w.header }

// Write keeps the body up to codeExchangeBodyLimit bytes and discards the rest.
func (w *codeExchangeRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}

	if n := codeExchangeBodyLimit - len(w.body); n > 0 {
		w.body = append(w.body, b[:min(n, len(b))]...)
	}

	return len(b), nil
}

// WriteHeader records the response status.
func (w *codeExchangeRecorder) WriteHeader(status int) { w.status = status }

// cause returns the recorded body as the reason for a failed exchange, ending it before an unparsed response,
// with the request values in mask replaced and URI userinfo and queries redacted.
func (w *codeExchangeRecorder) cause(mask ...string) string {
	s := string(w.body)

	// A truncated body ends at the last URI delimiter, so a partial URI is not left unredacted.
	if len(w.body) >= codeExchangeBodyLimit {
		if i := strings.LastIndexFunc(s, clean.UriDelimiter); i >= 0 {
			s = s[:i]
		} else {
			s = ""
		}
	}

	if s = strings.TrimSpace(s); s == "" {
		return ""
	} else if i := strings.Index(s, codeExchangeUnparsed); i >= 0 {
		s = s[:i+len(codeExchangeUnparsed)]
	}

	s = clean.UriQueriesRedacted(clean.UriRedactedText(s))

	// Masked after the URI redaction, so a masked word cannot hide a URI from it.
	for _, v := range mask {
		if len(v) < 4 {
			continue
		}

		s = strings.ReplaceAll(s, v, clean.UriRedactedValue)
		s = strings.ReplaceAll(s, url.QueryEscape(v), clean.UriRedactedValue)
	}

	return s
}

// codeExchangeMask returns the token request values to mask in a logged cause, including the client
// credentials in the form the HTTP Basic authorization header carries them. The caller-chosen code
// comes last, so masking it cannot break the match of a value before it.
func codeExchangeMask(clientId, secret, code, verifier string) []string {
	var mask []string

	if secret != "" {
		basic := url.QueryEscape(clientId) + ":" + url.QueryEscape(secret)
		mask = append(mask, base64.StdEncoding.EncodeToString([]byte(basic)))
	}

	return append(mask, secret, verifier, code)
}

// exchangeError returns the error for a failed exchange and the sanitized message to log for it.
// Only the log message includes the recorded cause; the returned error stays generic.
func (w *codeExchangeRecorder) exchangeError(mask ...string) (logMsg string, err error) {
	if oidcErr := w.header.Get("oidc_error"); oidcErr != "" {
		err = errors.New(oidcErr)
		return clean.ErrorFull(err), err
	}

	err = errors.New("failed to exchange token for user info")

	if cause := w.cause(mask...); cause != "" {
		return clean.ErrorFull(fmt.Errorf("%w: %s", err, cause)), err
	}

	return clean.ErrorFull(err), err
}

// CodeExchangeUserInfo verifies a redirect auth request and returns the user information and tokens if successful.
func (c *Client) CodeExchangeUserInfo(ctx *gin.Context) (userInfo *oidc.UserInfo, tokens *oidc.Tokens[*oidc.IDTokenClaims], err error) {
	getInfo := func(w http.ResponseWriter, r *http.Request, t *oidc.Tokens[*oidc.IDTokenClaims], state string, rp rp.RelyingParty, i *oidc.UserInfo) {
		userInfo = i
		tokens = t
	}

	// Read and clear the per-request nonce cookie set on the authorization redirect
	// so the ID token's nonce claim can be validated once the exchange succeeds.
	expectedNonce, _ := c.CookieHandler().CheckCookie(ctx.Request, NonceCookie)
	c.CookieHandler().DeleteCookie(ctx.Writer, NonceCookie)

	// It would also be possible to directly get the user info from the oidc.IDTokenClaims
	// without performing a request to the userinfo endpoint of the OIDC identity provider.
	handle := rp.CodeExchangeHandler(rp.UserinfoCallback(getInfo), c)

	// Run the exchange against a recorder so a failure isn't written as a raw,
	// unbranded error to the browser; the caller renders a branded page instead.
	rec := &codeExchangeRecorder{header: make(http.Header)}
	verifier, _ := c.CookieHandler().CheckCookie(ctx.Request, pkceCookie)
	handle(rec, ctx.Request)

	if sc := rec.status; sc != 0 && sc != http.StatusOK {
		var logMsg string

		// The request values are masked in case the provider's response repeats them.
		cfg := c.OAuthConfig()
		logMsg, err = rec.exchangeError(codeExchangeMask(cfg.ClientID, cfg.ClientSecret, ctx.Request.FormValue("code"), verifier)...)

		event.SystemError([]string{"oidc", "code exchange", "status %d", "%s"}, sc, logMsg)

		return userInfo, tokens, err
	}

	// Validate the ID token's nonce against the value sent for this request,
	// tolerating a provider that omits the nonce on a session-resumed token.
	if err = CheckNonce(expectedNonce, tokens); err != nil {
		event.SystemError([]string{"oidc", "code exchange", "%s"}, clean.ErrorFull(err))

		return nil, nil, err
	}

	// Propagate any cookies the handler set on success (e.g. clearing the
	// single-use state cookie) to the real response.
	for _, ck := range rec.header.Values("Set-Cookie") {
		ctx.Writer.Header().Add("Set-Cookie", ck)
	}

	return userInfo, tokens, nil
}
