package mock

import (
	"fmt"
	"sort"
	"strings"

	"github.com/zitadel/oidc/v3/pkg/oidc"
)

// Identity is a test user the dummy provider can authenticate. A client selects one by sending
// its key as login_hint in the authorization request; without a hint, the default identity is used.
type Identity struct {
	Subject           string
	Name              string
	PreferredUsername string
	Nickname          string
	Email             string
	EmailVerified     bool
	PhoneNumber       string
	Zoneinfo          string
	Groups            []string
	Claims            map[string]any
	// UserInfoOmits lists claims the userinfo response leaves out while the ID token keeps them.
	UserInfoOmits []string
	// IDTokenClaims replaces or adds claims in the ID token only.
	IDTokenClaims map[string]any
}

// DefaultSubject is the subject of the identity used when a request has no login_hint.
const DefaultSubject = "sub00000001"

// identities maps each login_hint to the test user it selects. Keys and usernames avoid the
// account fixtures of the main repository, except "alice", which deliberately collides with one.
var identities = map[string]Identity{
	"": {
		Subject:           DefaultSubject,
		Name:              "Test",
		PreferredUsername: "prefname",
		Nickname:          "testnick",
		Email:             "test@example.com",
		EmailVerified:     true,
		PhoneNumber:       "0791234567",
	},
	// olivia is a member of the admin group.
	"olivia": {
		Subject:           "sub00000002",
		Name:              "Olivia Admin",
		PreferredUsername: "olivia",
		Email:             "olivia@example.com",
		EmailVerified:     true,
		Groups:            []string{"photoprism-admin", "staff"},
	},
	// oscar is a member of the user group.
	"oscar": {
		Subject:           "sub00000003",
		Name:              "Oscar User",
		PreferredUsername: "oscar",
		Email:             "oscar@example.com",
		EmailVerified:     true,
		Groups:            []string{"photoprism-user"},
	},
	// otto belongs to no group and has an unverified email address.
	"otto": {
		Subject:           "sub00000004",
		Name:              "Otto Unverified",
		PreferredUsername: "otto",
		Email:             "otto@example.com",
		EmailVerified:     false,
	},
	// ola has a verified email address in another domain.
	"ola": {
		Subject:           "sub00000005",
		Name:              "Ola Other",
		PreferredUsername: "ola",
		Email:             "ola@example.org",
		EmailVerified:     true,
	},
	// odette has too many groups to list, so the provider refers to another claim source.
	"odette": {
		Subject:           "sub00000006",
		Name:              "Odette Overage",
		PreferredUsername: "odette",
		Email:             "odette@example.com",
		EmailVerified:     true,
		Claims: map[string]any{
			"_claim_names":   map[string]any{"groups": "src1"},
			"_claim_sources": map[string]any{"src1": map[string]any{"endpoint": "https://graph.example.com/groups"}},
		},
	},
	// petra carries the role a PhotoPrism Portal grants as an identity provider.
	"petra": {
		Subject:           "sub00000007",
		Name:              "Petra Portal",
		PreferredUsername: "petra",
		Email:             "petra@example.com",
		EmailVerified:     true,
		Claims:            map[string]any{"pp_issuer_kind": "portal", "pp_role": "manager"},
	},
	// paula is admitted by a PhotoPrism Portal that leaves the role to the instance.
	"paula": {
		Subject:           "sub00000025",
		Name:              "Paula Portal",
		PreferredUsername: "paula",
		Email:             "paula@example.com",
		EmailVerified:     true,
		Groups:            []string{"photoprism-admin"},
		Claims:            map[string]any{"pp_issuer_kind": "portal", "pp_role": "default"},
	},
	// alice has the name of a local account in the main repository's fixtures.
	"alice": {
		Subject:           "sub00000008",
		Name:              "Alice Conflict",
		PreferredUsername: "alice",
		Email:             "alice.oidc@example.com",
		EmailVerified:     true,
	},
	// nobody has no claim a username can be derived from.
	"nobody": {
		Subject:       "sub00000009",
		Email:         "nobody@example.com",
		EmailVerified: false,
	},
	// jose has non-ASCII name claims and a verified ASCII email address.
	"jose": {
		Subject:           "sub00000010",
		Name:              "José García",
		PreferredUsername: "josé",
		Email:             "jose@example.com",
		EmailVerified:     true,
	},
	// josefa has a non-ASCII preferred username, ASCII name claims and an unverified email address.
	"josefa": {
		Subject:           "sub00000011",
		Name:              "Josefa Nunez",
		PreferredUsername: "josefa.núñez",
		Nickname:          "Pepa",
		Email:             "josefa@example.com",
		EmailVerified:     false,
	},
	// jesus has only non-ASCII name claims and an unverified email address.
	"jesus": {
		Subject:           "sub00000012",
		Name:              "Jesús",
		PreferredUsername: "jesús",
		Email:             "jesus@example.com",
		EmailVerified:     false,
	},
	// kate has an ASCII username and a verified email address with a non-ASCII character.
	"kate": {
		Subject:           "sub00000013",
		PreferredUsername: "kate",
		Email:             "\u212Aate@example.com",
		EmailVerified:     true,
	},
	// zora has a valid zoneinfo claim.
	"zora": {
		Subject:           "sub00000014",
		PreferredUsername: "zora",
		Email:             "zora@example.com",
		EmailVerified:     true,
		Zoneinfo:          "Europe/Berlin",
	},
	// zeno has a zoneinfo claim that is not a valid time zone name.
	"zeno": {
		Subject:           "sub00000015",
		PreferredUsername: "zeno",
		Email:             "zeno@example.com",
		EmailVerified:     true,
		Zoneinfo:          "Europe/Ber\u0000lin",
	},
	// soren is shaped like a Microsoft Entra ID user: a non-ASCII name and a preferred username in the ID token only.
	"soren": {
		Subject:           "sub00000016",
		Name:              "Søren Møller",
		PreferredUsername: "soren.moller@example.com",
		Email:             "soren.moller@example.com",
		UserInfoOmits:     []string{"preferred_username"},
	},
	// sigrid has non-ASCII name claims and a preferred username in the ID token only.
	"sigrid": {
		Subject:           "sub00000017",
		Name:              "Sigrid Ødegård",
		PreferredUsername: "sigrid.ødegård",
		Email:             "sigrid@example.com",
		UserInfoOmits:     []string{"preferred_username"},
	},
	// ingrid has a non-ASCII name and a reserved preferred username in the ID token only.
	"ingrid": {
		Subject:           "sub00000018",
		Name:              "Ingrid Ås",
		PreferredUsername: "cs5gfen1bgxz7s9i",
		Email:             "ingrid@example.com",
		UserInfoOmits:     []string{"preferred_username"},
	},
	// erik has an email address that only the ID token marks as verified.
	"erik": {
		Subject:           "sub00000019",
		PreferredUsername: "erik",
		Email:             "erik@example.com",
		EmailVerified:     true,
		UserInfoOmits:     []string{"email_verified"},
	},
	// nils has no name claims and an email address that only the ID token marks as verified.
	"nils": {
		Subject:       "sub00000020",
		Email:         "nils@example.com",
		EmailVerified: true,
		UserInfoOmits: []string{"email_verified"},
	},
	// tove has a name and nickname in the ID token only.
	"tove": {
		Subject:           "sub00000021",
		Name:              "Tove Berg",
		PreferredUsername: "tove",
		Nickname:          "Tovi",
		Email:             "tove@example.com",
		EmailVerified:     true,
		UserInfoOmits:     []string{"name", "nickname"},
	},
	// ulla has another name and nickname in the ID token than in the userinfo response.
	"ulla": {
		Subject:           "sub00000022",
		Name:              "Ulla Lund",
		PreferredUsername: "ulla",
		Nickname:          "Ulli",
		Email:             "ulla@example.com",
		EmailVerified:     true,
		IDTokenClaims:     map[string]any{"name": "Ulla Token", "nickname": "Token"},
	},
	// vera has an ID token that verifies another email address than the userinfo response has.
	"vera": {
		Subject:           "sub00000023",
		PreferredUsername: "vera",
		Email:             "vera@example.com",
		EmailVerified:     true,
		UserInfoOmits:     []string{"email_verified"},
		IDTokenClaims:     map[string]any{"email": "vera.other@example.com"},
	},
	// wanda has an ID token that states email_verified as a string.
	"wanda": {
		Subject:           "sub00000024",
		PreferredUsername: "wanda",
		Email:             "wanda@example.com",
		IDTokenClaims:     map[string]any{"email_verified": "true"},
	},
}

// IdentityByHint returns the identity selected by a login_hint, or an error if the hint is unknown.
func IdentityByHint(hint string) (Identity, error) {
	if id, ok := identities[strings.ToLower(strings.TrimSpace(hint))]; ok {
		return id, nil
	}

	return Identity{}, fmt.Errorf("unknown login_hint %q, use one of %s", hint, strings.Join(LoginHints(), ", "))
}

// IdentityBySubject returns the identity with the specified subject, or the default identity.
func IdentityBySubject(subject string) Identity {
	for _, id := range identities {
		if id.Subject == subject {
			return id
		}
	}

	return identities[""]
}

// LoginHints returns the sorted login_hint values that select a non-default identity.
func LoginHints() []string {
	hints := make([]string, 0, len(identities))

	for hint := range identities {
		if hint != "" {
			hints = append(hints, hint)
		}
	}

	sort.Strings(hints)

	return hints
}

// SetUserInfo populates a userinfo response with the claims of the identity.
func (id Identity) SetUserInfo(info *oidc.UserInfo) {
	info.Subject = id.Subject
	info.Name = id.Name
	info.PreferredUsername = id.PreferredUsername
	info.Nickname = id.Nickname
	info.Email = id.Email
	info.EmailVerified = oidc.Bool(id.EmailVerified)

	if id.PhoneNumber != "" {
		info.PhoneNumber = id.PhoneNumber
		info.PhoneNumberVerified = oidc.Bool(true)
	}

	if id.Zoneinfo != "" {
		info.Zoneinfo = id.Zoneinfo
	}

	if len(id.Groups) > 0 {
		info.AppendClaims("groups", id.Groups)
	}

	for k, v := range id.Claims {
		info.AppendClaims(k, v)
	}

	info.AppendClaims("private_claim", "test")
}

// SetIDTokenClaims populates the user claims of an ID token, applying IDTokenClaims.
func (id Identity) SetIDTokenClaims(info *oidc.UserInfo) {
	id.SetUserInfo(info)

	for k, v := range id.IDTokenClaims {
		s, isString := v.(string)

		switch {
		case k == "name" && isString:
			info.Name = s
		case k == "nickname" && isString:
			info.Nickname = s
		case k == "preferred_username" && isString:
			info.PreferredUsername = s
		case k == "email" && isString:
			info.Email = s
		default:
			info.AppendClaims(k, v)
		}
	}
}

// SetUserInfoResponse populates a userinfo endpoint response, which leaves out the claims in UserInfoOmits.
func (id Identity) SetUserInfoResponse(info *oidc.UserInfo) {
	id.SetUserInfo(info)

	for _, claim := range id.UserInfoOmits {
		switch claim {
		case "preferred_username":
			info.PreferredUsername = ""
		case "name":
			info.Name = ""
		case "nickname":
			info.Nickname = ""
		case "email_verified":
			info.EmailVerified = false
		}
	}
}
