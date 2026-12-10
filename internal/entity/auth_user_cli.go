package entity

import (
	"fmt"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
)

// SetValuesFromCli updates user fields based on CLI flags and records whether they change the privilege level.
// Callers save the account and then call DetachAuthIDFromCli and RevokeSessionsFromCli.
func (m *User) SetValuesFromCli(ctx *cli.Context) error {
	frm := form.NewUserFromCli(ctx)

	// see https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html#renew-the-session-id-after-any-privilege-level-change
	privilegeLevelChange := false

	// Email address.
	if ctx.IsSet("email") {
		m.SetEmail(frm.Email())
	}

	// Display name.
	if ctx.IsSet("name") {
		m.DisplayName = clean.Name(frm.DisplayName)
	}

	// User role, where none disables the account.
	if ctx.IsSet("role") {
		if role := frm.Role(); role != acl.RoleAliasNone && acl.UserRoles[role] == "" {
			return UserValidationError{Err: fmt.Errorf("unsupported user role")}
		}

		m.SetRole(frm.Role())
		privilegeLevelChange = true
	}

	// Authentication Provider.
	if ctx.IsSet("auth") {
		m.SetProvider(frm.Provider())
		privilegeLevelChange = true
	}

	// Authentication ID, which is set after validation and detached from other accounts by DetachAuthIDFromCli.
	if ctx.IsSet("auth-id") {
		if frm.AuthID == "" {
			m.AuthID = ""
			m.AuthIssuer = ""
		}
		privilegeLevelChange = true
	}

	// Authentication Issuer URL, e.g. the Portal base URL when adopting an
	// account into a cluster OIDC identity. Pinning it scopes the link to that
	// issuer instead of matching any provider that asserts the same subject.
	if ctx.IsSet("auth-issuer") {
		m.AuthIssuer = frm.AuthIssuer
		privilegeLevelChange = true
	}

	// Super-admin status.
	if ctx.IsSet("superadmin") {
		m.SuperAdmin = frm.SuperAdmin
		privilegeLevelChange = true
	}

	// Disable login (Web UI)?
	if ctx.IsSet("no-login") {
		m.CanLogin = frm.CanLogin
		privilegeLevelChange = true
	}

	// Allow the use of WebDAV?
	if ctx.IsSet("webdav") {
		m.WebDAV = frm.WebDAV
		privilegeLevelChange = true
	}

	// Allow the use of MCP?
	if ctx.IsSet("mcp") {
		m.MCP = frm.MCPSetting()
		privilegeLevelChange = true
	}

	// Set custom attributes?
	if ctx.IsSet("attr") {
		m.UserAttr = frm.Attr()
		privilegeLevelChange = true
	}

	// Authorization scope.
	if ctx.IsSet("scope") {
		m.UserScope = frm.Scope()
		privilegeLevelChange = true
	}

	// Originals base folder.
	if ctx.IsSet("base-path") {
		m.SetBasePath(frm.BasePath)
		privilegeLevelChange = true
	}

	// Sub-folder for uploads.
	if ctx.IsSet("upload-path") {
		m.SetUploadPath(frm.UploadPath)
		privilegeLevelChange = true
	}

	// Disable two-factor authentication.
	if ctx.IsSet("disable-2fa") && m.Method().Is(authn.Method2FA) {
		m.SetMethod(authn.MethodDefault)
		privilegeLevelChange = true
	}

	// Refuse role none for a super admin, whose role it would not change.
	if (ctx.IsSet("role") || ctx.IsSet("superadmin")) && m.SuperAdmin && acl.RoleNone.Equal(m.UserRole) {
		return UserValidationError{Err: fmt.Errorf("super admin must not have role none")}
	}

	// Validate properties.
	if err := m.Validate(); err != nil {
		// Invalid.
		return err
	}

	if ctx.IsSet("auth-id") && frm.AuthID != "" {
		m.setAuthID(frm.AuthID, m.AuthIssuer)
	}

	if privilegeLevelChange {
		m.cliRevoke = true
	}

	return nil
}


// RevokeSessionsAfterCliSave marks the account so that RevokeSessionsFromCli revokes its sessions once it is saved,
// e.g. after a password change; a privilege level change set from CLI flags marks it as well.
func (m *User) RevokeSessionsAfterCliSave() {
	if m != nil {
		m.cliRevoke = true
	}
}

// RevokeSessionsFromCli revokes the sessions of the account after a privilege level change set from CLI flags or a
// call to RevokeSessionsAfterCliSave, except for app passwords and client access tokens.
func (m *User) RevokeSessionsFromCli() {
	if m == nil || !m.cliRevoke {
		return
	}

	m.cliRevoke = false
	m.RevokeDerivedSessions(nil)
}

// DetachAuthIDFromCli detaches an auth id set with the auth-id flag from other accounts, once this one is saved.
func (m *User) DetachAuthIDFromCli(ctx *cli.Context) {
	if m != nil && ctx != nil && ctx.IsSet("auth-id") {
		m.DetachAuthID()
	}
}

// RestoreFromCli restores a deleted account from CLI input and optionally sets a new password.
func (m *User) RestoreFromCli(ctx *cli.Context, newPassword string) (err error) {
	// Validate the new password before restoring the account.
	if newPassword != "" {
		if err = ValidatePasswordLength(newPassword); err != nil {
			return err
		}
	}

	m.DeletedAt = DeletedAt{}

	// Set values.
	if err = m.SetValuesFromCli(ctx); err != nil {
		return err
	}

	// Save values.
	if err = m.Save(); err != nil {
		return err
	}

	m.DetachAuthIDFromCli(ctx)
	m.RevokeSessionsFromCli()

	if newPassword == "" {
		return nil
	} else if err = m.SetPassword(newPassword); err != nil {
		return err
	}

	return nil
}
