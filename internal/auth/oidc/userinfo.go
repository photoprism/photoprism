package oidc

import (
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/photoprism/photoprism/pkg/authn"
)

// UsernameClaims returns the claims that derive the username of a new account: a copy of the userinfo with the
// name claims it lacks taken from the verified ID token of the same subject, and with the email claim preferred,
// also email_verified, if the ID token states it as a JSON boolean for the same address.
func UsernameClaims(userInfo *oidc.UserInfo, idToken *oidc.IDTokenClaims, preferredClaim string) *oidc.UserInfo {
	if userInfo == nil || idToken == nil || idToken.Subject == "" || idToken.Subject != userInfo.Subject {
		return userInfo
	}

	result := *userInfo

	if lacksClaim(userInfo, authn.OidcClaimPreferredUsername, userInfo.PreferredUsername) {
		result.PreferredUsername = idToken.PreferredUsername
	}

	if lacksClaim(userInfo, authn.OidcClaimName, userInfo.Name) {
		result.Name = idToken.Name
	}

	if lacksClaim(userInfo, authn.OidcClaimNickname, userInfo.Nickname) {
		result.Nickname = idToken.Nickname
	}

	if preferredClaim != authn.OidcClaimEmail {
		// Only the email claim takes the verification from the ID token.
	} else if _, found := userInfo.Claims[authn.OidcClaimEmailVerified]; !found && idTokenEmailVerified(idToken, userInfo.Email) {
		result.EmailVerified = true
	}

	return &result
}

// lacksClaim reports whether the userinfo has neither a value nor the key of a string claim.
func lacksClaim(userInfo *oidc.UserInfo, claim, value string) bool {
	if value != "" {
		return false
	}

	_, found := userInfo.Claims[claim]

	return !found
}

// idTokenEmailVerified reports whether the ID token states with a JSON boolean that the email address is verified,
// where both addresses are ASCII as provided.
func idTokenEmailVerified(idToken *oidc.IDTokenClaims, email string) bool {
	verified, isBool := idToken.Claims[authn.OidcClaimEmailVerified].(bool)

	if !isBool || !verified {
		return false
	}

	email = authn.VerifiedEmail(email, true)

	return email != "" && authn.VerifiedEmail(idToken.Email, true) == email
}
