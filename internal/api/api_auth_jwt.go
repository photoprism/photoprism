package api

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"github.com/photoprism/photoprism/internal/auth/acl"
	clusterjwt "github.com/photoprism/photoprism/internal/auth/jwt"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/list"
)

// authAnyJWT returns a client session for a Portal-issued JWT that verifies against the cached JWKS and whose
// issuer, audience and scope the instance accepts, or nil so the caller can fall back to other flows. It also
// reports whether it checked the token's signature: one that failed is charged to the failure limit.
func authAnyJWT(c *gin.Context, clientIP, authToken string, resource acl.Resource, perms acl.Permissions) (sess *entity.Session, checked bool) {
	// Check if token may be a JWT, and skip verification for clients over the authentication rate limit.
	if !shouldAttemptJWT(c, authToken) || limiter.Auth.Reject(clientIP) {
		return nil, false
	}

	conf := get.Config()

	if conf == nil {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debug("auth: skipping portal jwt (config unavailable)")
		}
		return nil, false
	}

	// Determine whether JWT authentication is possible
	// based on the local config and client IP address.
	if !shouldAllowJWT(conf, clientIP) {
		return nil, false
	}

	requiredScope := resource.String()
	expected := expectedClaimsFor(conf, requiredScope)

	// verifyTokenFromPortal handles cryptographic validation (signature, issuer,
	// audience, temporal claims) and enforces that the token includes any scopes
	// listed in expected.Scope. Local authorization still happens below so instances
	// can apply their own allow-list semantics.
	claims, unverified, refused := verifyTokenFromPortal(c.Request.Context(), authToken, expected, jwtIssuerCandidates(conf))

	// A token whose signature could not be verified counts against the authentication rate limit.
	if unverified {
		limiter.Auth.Reserve(clientIP)
	}

	checked = unverified || refused

	if claims == nil {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debugf(
				"auth: portal jwt rejected for resource %s (client=%s required_scope=%q perms=%s)",
				resource,
				clean.IP(clientIP, "?"),
				strings.Join(expected.Scope, " "),
				perms.String(),
			)
		}
		return nil, checked
	}

	rememberPortalPeer(c)

	// Check if config allows resource access to be authorized with JWT.
	allowedScopes := conf.JWTAllowedScopes()
	if !acl.ScopeAttrPermits(allowedScopes, resource, perms) {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debugf("auth: portal jwt scope blocked by instance allow-list (allowed=%q resource=%s perms=%s)", allowedScopes.String(), resource, perms.String())
		}
		return nil, true
	}

	// Check if token allows access to specified resource.
	tokenScopes := acl.ScopeAttr(claims.Scope)
	if !acl.ScopeAttrPermits(tokenScopes, resource, perms) {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debugf("auth: portal jwt missing required scope (token_scope=%q resource=%s perms=%s)", clean.Scope(claims.Scope), resource, perms.String())
		}
		return nil, true
	}

	// The session keeps only the token scopes the instance allow-list admits, so later scope checks use both.
	if sessionScope, ok := jwtSessionScope(tokenScopes, allowedScopes); !ok {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debugf("auth: portal jwt scope has no resource the instance allow-list admits (resource=%s)", resource)
		}
		return nil, true
	} else {
		claims.Scope = sessionScope
	}

	var issuedAt, notBefore, expiresAt *time.Time
	if claims.IssuedAt != nil {
		t := claims.IssuedAt.Time
		issuedAt = &t
	}
	if claims.NotBefore != nil {
		t := claims.NotBefore.Time
		notBefore = &t
	}
	if claims.ExpiresAt != nil {
		t := claims.ExpiresAt.Time
		expiresAt = &t
	}

	return entity.NewSessionFromJWT(c, &entity.JWT{
		Token:     authToken,
		ID:        claims.ID,
		Issuer:    claims.Issuer,
		Subject:   claims.Subject,
		Scope:     claims.Scope,
		Audience:  claims.Audience,
		IssuedAt:  issuedAt,
		NotBefore: notBefore,
		ExpiresAt: expiresAt,
	}), false
}

// jwtSessionScope returns the scope a cluster JWT session keeps: the token scopes the allow-list admits. It reports
// false if none remain or the stored string would not parse back to the same entries.
func jwtSessionScope(token, allowed list.Attr) (string, bool) {
	result := acl.ScopeAttrWithin(token, allowed)

	if scope := result.String(); scope != "" && len(acl.ScopeAttr(scope)) == len(result) {
		return scope, true
	}

	return "", false
}

// shouldAttemptJWT reports whether JWT verification should run for the supplied
// request context and token.
func shouldAttemptJWT(c *gin.Context, token string) bool {
	if c == nil {
		return false
	}

	if token == "" || strings.Count(token, ".") != 2 {
		return false
	}

	return true
}

// shouldAllowJWT reports whether the current node configuration permits JWT
// authentication for the request originating from clientIP.
func shouldAllowJWT(conf *config.Config, clientIP string) bool {
	if conf == nil || conf.Portal() {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debug("auth: skipping portal jwt (not a node)")
		}
		return false
	}

	if conf.JWKSUrl() == "" {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debug("auth: skipping portal jwt (jwks url not configured)")
		}
		return false
	}

	cidr := strings.TrimSpace(conf.ClusterCIDR())
	if cidr == "" {
		return true
	}

	if _, err := cluster.ParseCIDRs(cidr); err != nil || !header.IsIP(clientIP) {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debugf("auth: skipping portal jwt (invalid cidr %q or client ip %q)", clean.Log(cidr), clean.Log(clientIP))
		}
		return false
	}

	if !cluster.CIDRsContain(cidr, clientIP) {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debugf("auth: skipping portal jwt (client ip %q outside allowed cidr %q)", clean.Log(clientIP), clean.Log(cidr))
		}
		return false
	}

	return true
}

// expectedClaimsFor builds the ExpectedClaims used to validate JWTs for the
// current node and required scope.
func expectedClaimsFor(conf *config.Config, requiredScope string) clusterjwt.ExpectedClaims {
	expected := clusterjwt.ExpectedClaims{
		Audience: fmt.Sprintf("node:%s", conf.NodeUUID()),
		JWKSURL:  conf.JWKSUrl(),
	}

	if requiredScope != "" {
		expected.Scope = []string{requiredScope}
	}

	return expected
}

// verifyTokenFromPortal verifies the token against each issuer candidate and returns its claims, or nil.
// unverified reports that its signature could not be verified, see clusterjwt.Unverified, and refused that it
// verified but its claims or scopes were refused, see clusterjwt.ClaimsRefused.
func verifyTokenFromPortal(ctx context.Context, token string, expected clusterjwt.ExpectedClaims, issuers []string) (claims *clusterjwt.Claims, unverified, refused bool) {
	if len(issuers) == 0 {
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debug("auth: portal jwt verification skipped (no issuer candidates)")
		}
		return nil, false, false
	}

	var lastErr error

	for _, issuer := range issuers {
		expected.Issuer = issuer
		verified, err := get.VerifyJWT(ctx, token, expected)
		if err == nil {
			return verified, false, false
		}
		lastErr = err
		if log.IsLevelEnabled(logrus.DebugLevel) {
			log.Debugf("auth: portal jwt issuer candidate %s rejected (%s)", clean.LogUri(cluster.RedactedConfiguredUrl(issuer)), clean.Error(err))
		}
		// The key and signature checks do not depend on the issuer, so the other candidates would fail the same way.
		if clusterjwt.SignatureFailed(err) {
			return nil, clusterjwt.Unverified(err), false
		}
	}

	if lastErr != nil && log.IsLevelEnabled(logrus.DebugLevel) {
		log.Debugf("auth: portal jwt verification failed after %d issuer attempts (%s)", len(issuers), clean.Error(lastErr))
	}

	return nil, false, clusterjwt.ClaimsRefused(lastErr)
}

// jwtIssuerCandidates returns the possible issuer values the node should accept
// for Portal JWTs. It prefers the explicit portal cluster identifier and then
// falls back to configured URLs so legacy installations migrate seamlessly.
func jwtIssuerCandidates(conf *config.Config) []string {
	var out []string
	if uuid := conf.ClusterUUID(); uuid != "" {
		out = append(out, fmt.Sprintf("portal:%s", uuid))
	}
	if portal := strings.TrimSpace(conf.PortalUrl()); portal != "" {
		out = append(out, strings.TrimRight(portal, "/"))
	}
	if site := strings.TrimSpace(conf.SiteUrl()); site != "" {
		out = append(out, strings.TrimRight(site, "/"))
	}
	return out
}
