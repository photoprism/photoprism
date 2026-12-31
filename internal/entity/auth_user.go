package entity

import (
	"errors"
	"fmt"
	"net/mail"
	"path"
	"strings"
	"time"

	"github.com/ulule/deepcopier"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/list"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// User identifier prefixes.
const (
	UserUID               = byte('u')
	UserPrefix            = "user"
	OwnerUnknown          = ""
	UsernameLengthDefault = 1
	PasswordLengthDefault = 8
)

// UsernameLength specifies the minimum length of the username in characters.
var UsernameLength = UsernameLengthDefault

// PasswordLength specifies the minimum length of a password in characters (runes, not bytes).
var PasswordLength = PasswordLengthDefault

// UsersPath is the relative path for user assets.
var UsersPath = "users"

// Users is a convenience alias for slices of User.
type Users []User

// User represents an account that can authenticate with PhotoPrism.
type User struct {
	ID           int           `gorm:"primaryKey;size:32" json:"ID" yaml:"-"`
	UUID         string        `gorm:"type:bytes;size:64;column:user_uuid;index:idx_auth_users_user_uuid;" json:"UUID,omitempty" yaml:"UUID,omitempty"`
	UserUID      string        `gorm:"type:bytes;size:42;column:user_uid;uniqueIndex:uix_auth_users_user_uid;" json:"UID" yaml:"UID"`
	AuthProvider string        `gorm:"type:bytes;size:128;default:'';" json:"AuthProvider" yaml:"AuthProvider,omitempty"`
	AuthMethod   string        `gorm:"type:bytes;size:128;default:'';" json:"AuthMethod" yaml:"AuthMethod,omitempty"`
	AuthIssuer   string        `gorm:"type:bytes;size:255;default:'';" json:"AuthIssuer,omitempty" yaml:"AuthIssuer,omitempty"`
	AuthID       string        `gorm:"type:bytes;size:255;index;default:'';" json:"AuthID" yaml:"AuthID,omitempty"`
	UserName     string        `gorm:"size:200;index;" json:"Name" yaml:"Name,omitempty"`
	DisplayName  string        `gorm:"size:200;" json:"DisplayName" yaml:"DisplayName,omitempty"`
	UserEmail    string        `gorm:"size:255;index;" json:"Email" yaml:"Email,omitempty"`
	BackupEmail  string        `gorm:"size:255;" json:"BackupEmail,omitempty" yaml:"BackupEmail,omitempty"`
	UserRole     string        `gorm:"size:64;default:'';" json:"Role" yaml:"Role,omitempty"`
	UserScope    string        `gorm:"size:1024;default:'*';" json:"Scope" yaml:"Scope,omitempty"`
	UserAttr     string        `gorm:"size:1024;default:'';" json:"Attr" yaml:"Attr,omitempty"`
	SuperAdmin   bool          `json:"SuperAdmin" yaml:"SuperAdmin,omitempty"`
	CanLogin     bool          `json:"CanLogin" yaml:"CanLogin,omitempty"`
	LoginAt      *time.Time    `json:"LoginAt" yaml:"LoginAt,omitempty"`
	ExpiresAt    *time.Time    `gorm:"index" json:"ExpiresAt,omitempty" yaml:"ExpiresAt,omitempty"`
	WebDAV       bool          `gorm:"column:webdav;" json:"WebDAV" yaml:"WebDAV,omitempty"`
	MCP          int           `gorm:"column:mcp;type:int;size:16;default:0;" json:"MCP" yaml:"MCP,omitempty"`
	BasePath     string        `gorm:"type:bytes;size:1024;" json:"BasePath" yaml:"BasePath,omitempty"`
	UploadPath   string        `gorm:"type:bytes;size:1024;" json:"UploadPath" yaml:"UploadPath,omitempty"`
	CanInvite    bool          `json:"CanInvite" yaml:"CanInvite,omitempty"`
	InviteToken  string        `gorm:"type:bytes;size:64;index;" json:"-" yaml:"-"`
	InvitedBy    string        `gorm:"size:64;" json:"-" yaml:"-"`
	VerifyToken  string        `gorm:"type:bytes;size:64;" json:"-" yaml:"-"`
	VerifiedAt   *time.Time    `json:"VerifiedAt,omitempty" yaml:"VerifiedAt,omitempty"`
	ConsentAt    *time.Time    `json:"ConsentAt,omitempty" yaml:"ConsentAt,omitempty"`
	BornAt       *time.Time    `gorm:"index" json:"BornAt,omitempty" yaml:"BornAt,omitempty"`
	UserDetails  *UserDetails  `gorm:"foreignKey:UserUID;references:UserUID;-:migration" json:"Details,omitempty" yaml:"Details,omitempty"`
	UserSettings *UserSettings `gorm:"foreignKey:UserUID;references:UserUID;-:migration" json:"Settings,omitempty" yaml:"Settings,omitempty"`
	UserShares   UserShares    `gorm:"-" json:"Shares,omitempty" yaml:"Shares,omitempty"`
	ResetToken   string        `gorm:"type:bytes;size:64;" json:"-" yaml:"-"`
	PreviewToken string        `gorm:"type:bytes;size:64;column:preview_token;" json:"-" yaml:"-"`
	Thumb        string        `gorm:"type:bytes;size:128;index;default:'';" json:"Thumb" yaml:"Thumb,omitempty"`
	ThumbSrc     string        `gorm:"type:bytes;size:8;default:'';" json:"ThumbSrc" yaml:"ThumbSrc,omitempty"`
	RefID        string        `gorm:"type:bytes;size:16;" json:"-" yaml:"-"`
	CreatedAt    time.Time     `json:"CreatedAt" yaml:"-"`
	UpdatedAt    time.Time     `json:"UpdatedAt" yaml:"-"`
	DeletedAt    DeletedAt     `gorm:"index" json:"DeletedAt,omitzero" yaml:"-"`
	cliRevoke    bool
	dropPasscode bool
	detached     []string
}

// TableName returns the entity table name.
func (User) TableName() string {
	return "auth_users"
}

// NewUser creates a new user entity with defaults.
func NewUser() (m *User) {
	uid := rnd.GenerateUID(UserUID)

	return &User{
		UserUID:      uid,
		UserDetails:  NewUserDetails(uid),
		UserSettings: NewUserSettings(uid),
		PreviewToken: GenerateToken(),
		RefID:        rnd.RefID(UserPrefix),
	}
}

// OidcUser creates a new OIDC user entity, or an empty one if the subject is not valid for sign-in.
func OidcUser(userInfo *oidc.UserInfo, issuer, userName string) User {
	if !ValidOIDCSignInSub(userInfo.Subject) {
		return User{}
	}

	authId := userInfo.Subject

	return User{
		UserName:     userName,
		DisplayName:  clean.Name(userInfo.Name),
		UserEmail:    authn.VerifiedEmail(userInfo.Email, bool(userInfo.EmailVerified)),
		AuthProvider: authn.ProviderOIDC.String(),
		AuthIssuer:   clean.Uri(issuer),
		AuthID:       authId,
	}
}

// WhereAuthIssuer limits a query on accounts to those of the OIDC issuer or of no recorded issuer, comparing the
// issuer exactly as OIDC requires; without an issuer, accounts of every issuer match.
func WhereAuthIssuer(stmt *gorm.DB, issuer string) *gorm.DB {
	if issuer == "" {
		return stmt
	}

	return stmt.Where("(auth_issuer = '' OR auth_issuer = ?)", issuer)
}

// FindUser returns the matching user or nil if it was not found.
func FindUser(find User) *User {
	if m := findUserRow(find); m != nil {
		return m.LoadRelated()
	}

	return nil
}

// findUserRow finds a user like FindUser, without loading its details, settings and shares.
func findUserRow(find User) *User {
	m := &User{}

	// Build query.
	stmt := UnscopedDb()
	if find.ID != 0 && find.UserName != "" {
		stmt = stmt.Where("id = ? OR user_name = ?", find.ID, find.UserName)
	} else if find.ID != 0 {
		stmt = stmt.Where("id = ?", find.ID)
	} else if find.HasUID() {
		stmt = stmt.Where("user_uid = ?", find.UserUID)
	} else if authn.ProviderOIDC.Equal(find.AuthProvider) && find.AuthID != "" {
		stmt = WhereAuthIssuer(stmt.Where("auth_provider = ? AND auth_id = ?", find.AuthProvider, find.AuthID), find.AuthIssuer)
	} else if find.AuthProvider != "" && find.AuthID != "" && find.UserName != "" {
		stmt = stmt.Where("auth_provider = ? AND auth_id = ? OR user_name = ?", find.AuthProvider, find.AuthID, find.UserName)
	} else if find.UserName != "" {
		stmt = stmt.Where("user_name = ?", find.UserName)
	} else if find.AuthProvider != "" && find.AuthID != "" {
		stmt = stmt.Where("auth_provider = ? AND auth_id = ?", find.AuthProvider, find.AuthID)
	} else {
		return nil
	}

	// Find matching record.
	if err := stmt.First(m).Error; err != nil {
		return nil
	}

	return m
}

// FirstOrCreateUser returns an existing record, inserts a new record, or returns nil in case of an error.
func FirstOrCreateUser(m *User) *User {
	if m == nil {
		return nil
	}

	if found := FindUser(*m); found != nil {
		return found
	} else if err := m.Create(); err != nil {
		event.AuditErr([]string{"user", "failed to create", status.Error(err)})
		return nil
	} else {
		return m
	}
}

// FindUserByName returns the matching user or nil if it was not found.
func FindUserByName(userName string) *User {
	userName = clean.Username(userName)

	if userName == "" {
		return nil
	}

	return FindUser(User{UserName: userName})
}

// FindRestorableUser returns the deleted account whose stored username is identical to the sanitized
// name, unless an active account has that name, and reports whether any account has it; held is false
// if the lookup fails. The username is compared byte for byte.
func FindRestorableUser(userName string) (m *User, held bool) {
	name := clean.Username(userName)

	if name == "" {
		return nil, false
	}

	var found []User

	if err := UnscopedDb().Where("user_name = ?", name).Order("id").Find(&found).Error; err != nil || len(found) == 0 {
		return nil, false
	}

	for i := range found {
		if !found[i].IsDeleted() {
			return nil, true
		} else if m == nil && found[i].UserName == name {
			m = &found[i]
		}
	}

	if m == nil {
		return nil, true
	}

	return m.LoadRelated(), true
}

// CountNonASCIIUsernames returns the number of active accounts whose usernames contain characters other than ASCII.
func CountNonASCIIUsernames() int {
	var names []string

	if err := Db().Model(&User{}).Where("id > 0 AND user_name <> ''").Pluck("user_name", &names).Error; err != nil {
		log.Debugf("users: %s", clean.Error(err))
		return 0
	}

	count := 0

	for _, name := range names {
		if !authn.IsASCIIUsername(name) {
			count++
		}
	}

	return count
}

// FindUserByExactName returns the account whose sanitized username equals the sanitized name, or nil if there
// is none. It prefers an active account to a deleted one and, among either, a stored name identical to the
// sanitized one. The usernames are compared byte for byte.
func FindUserByExactName(userName string) *User {
	name := clean.Username(userName)

	if name == "" {
		return nil
	}

	var found []User

	if err := UnscopedDb().Where("user_name = ?", name).Order("id").Find(&found).Error; err != nil {
		return nil
	}

	return exactUserMatch(found, name)
}

// exactUserMatch returns the account whose sanitized username equals name, ranking an active account before a
// deleted one and, among either, a stored name identical to name first; found must be ordered by id.
func exactUserMatch(found []User, name string) *User {
	best, bestRank := -1, 4

	for i := range found {
		if clean.Username(found[i].UserName) != name {
			continue
		}

		rank := 0

		if found[i].IsDeleted() {
			rank += 2
		}

		if found[i].UserName != name {
			rank++
		}

		if rank < bestRank {
			best, bestRank = i, rank
		}
	}

	if best < 0 {
		return nil
	}

	return found[best].LoadRelated()
}

// CheckRestore returns an error if another active account has the account's username, as stored or
// sanitized.
func (m *User) CheckRestore() error {
	var holder User

	names := []string{m.UserName}

	if s := clean.Username(m.UserName); s != "" && s != m.UserName {
		names = append(names, s)
	}

	if err := Db().Where("user_name IN (?) AND id <> ?", names, m.ID).First(&holder).Error; err == nil {
		return fmt.Errorf("user %s already exists", clean.LogQuote(m.UserName))
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	return nil
}

// SetEmail sets the email address and clears its verification if the address changes. An address that
// differs from the stored one only in letter case is not a change, so the stored form is kept.
func (m *User) SetEmail(email string) {
	if m.HasEmail(email) {
		return
	}

	m.UserEmail = email
	m.VerifiedAt = nil
	m.VerifyToken = GenerateToken()
}

// HasEmail reports whether email is the address of the account, ignoring letter case and surrounding spaces.
func (m *User) HasEmail(email string) bool {
	return strings.EqualFold(strings.TrimSpace(email), m.UserEmail)
}

// EmailVerified reports whether the account's email address has been verified,
// i.e. VerifiedAt is set to a non-zero time. PhotoPrism does not verify emails,
// so this is false for operator-managed accounts and true only when an upstream
// IdP asserted it.
func (m *User) EmailVerified() bool {
	return clean.TimeSet(m.VerifiedAt)
}

// FindLocalUser returns the local account with exactly the sanitized name, as FindUserByExactName does, or nil
// if there is none.
func FindLocalUser(userName string) *User {
	name := clean.Username(userName)

	if name == "" {
		return nil
	}

	var found []User

	if err := UnscopedDb().
		Where("user_name = ? AND auth_provider IN (?)", name, authn.LocalProviders).
		Order("id").Find(&found).Error; err != nil {
		return nil
	}

	return exactUserMatch(found, name)
}

// FindUserByUID returns the matching user or nil if it was not found.
func FindUserByUID(uid string) *User {
	if rnd.InvalidUID(uid, UserUID) {
		return nil
	}

	return FindUser(User{UserUID: uid})
}

// GetUID returns the unique id as string.
func (m *User) GetUID() string {
	if m == nil {
		return ""
	}

	return m.UserUID
}

// HasUID tests if the user has a valid uid.
func (m *User) HasUID() bool {
	return rnd.IsUID(m.UserUID, UserUID)
}

// InvalidUID tests if the user does not have a valid uid.
func (m *User) InvalidUID() bool {
	return !m.HasUID()
}

// IsSystemOrInvalid checks whether the user is a system user or has an invalid ID.
func (m *User) IsSystemOrInvalid() bool {
	if m == nil {
		return true
	}

	return m.ID <= 0 || m.InvalidUID()
}

// SameUID checks if the given uid matches the own uid.
func (m *User) SameUID(uid string) bool {
	if m == nil {
		return false
	} else if m.UserUID == "" || rnd.InvalidUID(uid, UserUID) {
		return false
	}

	return m.UserUID == uid
}

// InitAccount sets the name and password of the initial super admin account.
func (m *User) InitAccount(initName, initPasswd, scope string) (updated bool) {
	// User must exist and the password must not be empty.
	initPasswd = strings.TrimSpace(initPasswd)
	if m.InvalidUID() || initPasswd == "" {
		return false
	} else if m.IsDeleted() || m.HasProvider(authn.ProviderNone) {
		event.SystemDebug([]string{"config", "init", "admin account", status.Disabled})
		return false
	} else if !m.CanLogIn() {
		event.SystemWarn([]string{"config", "init", "admin account", status.Disabled})
	}

	// Abort if user has a password.
	existingPasswd := FindPassword(m.UserUID)

	if existingPasswd != nil {
		return false
	}

	// Set initial password.
	initialPasswd := NewPassword(m.UserUID, initPasswd, true)

	// Save password.
	if err := initialPasswd.Save(); err != nil {
		event.AuditErr([]string{"user %s", "failed to change password", status.Error(err)}, m.RefID)
		return false
	}

	// Change username if needed.
	if initName != "" && initName != m.UserName {
		if err := m.UpdateUsername(initName); err != nil {
			event.AuditErr([]string{"user %s", "failed to change username to %s", status.Error(err)}, m.RefID, clean.Log(initName))
		}
	}

	// Limit account scope if needed.
	if scope != "" && scope != m.UserScope {
		if err := m.UpdateScope(scope); err != nil {
			event.AuditErr([]string{"user %s", "failed to change scope to %s", status.Error(err)}, m.RefID, clean.Log(scope))
		}
	}

	return true
}

// Create new entity in the database.
func (m *User) Create() (err error) {
	return m.create(false)
}

// create inserts the account; keepName exempts an existing name, e.g. one migrated from a legacy
// table, from the ASCII rule for new usernames.
func (m *User) create(keepName bool) (err error) {
	// The initial admin account is exempt from the handle check, so that it can always be created from
	// the config.
	if !keepName && m.UserName != "" && !authn.IsASCIIUsername(m.UserName) {
		return m.usernameASCIIError(m.UserName)
	} else if m.ID != 1 && m.UserName != "" && (!m.ValidHandle() || !keepName && !authn.PortableUsername(m.UserName)) {
		return fmt.Errorf("username %s is not supported", clean.LogQuote(m.UserName))
	}

	err = Db().Create(m).Error

	if err == nil {
		m.SaveRelated()
		m.WarnExistingBasePath()
	}

	return err
}

// Save persists the user and invalidates their cached authentication on success.
func (m *User) Save() (err error) {
	m.GenerateTokens(false)

	err = UnscopedDb().Save(m).Error

	if err == nil {
		m.SaveRelated()
		m.deleteDisabledPasscode()
		FlushUserSessionCache(m.UserUID)
	}

	return err
}

// Delete marks the entity as deleted.
func (m *User) Delete() (err error) {
	if m.IsSystemOrInvalid() {
		return fmt.Errorf("cannot delete system user")
	} else if m.UserUID == "" {
		return fmt.Errorf("uid is required to delete user")
	}

	m.RevokeGrants()

	// Release the preview token registrations of the sessions deleted below, after evicting them from the cache.
	FlushUserSessionCache(m.UserUID)
	m.releasePreviewTokens()

	if err = UnscopedDb().Delete(&Session{}, "user_uid = ?", m.UserUID).Error; err != nil {
		event.AuditErr([]string{"user %s", "delete", "failed to remove sessions", status.Error(err)}, m.RefID)
	}

	err = Db().Delete(m).Error

	FlushSessionCache()

	return err
}

// IsDeleted checks if the user account has been deleted.
func (m *User) IsDeleted() bool {
	if m == nil {
		return true
	} else if !m.DeletedAt.Valid {
		return false
	}

	return !m.DeletedAt.Time.IsZero()
}

// LoadRelated loads related settings and details.
func (m *User) LoadRelated() *User {
	m.Details()
	m.Settings()
	m.RefreshShares()

	return m
}

// SaveRelated saves related settings and details.
func (m *User) SaveRelated() *User {
	_ = m.saveRelated()

	return m
}

// saveRelated saves related settings and details, and returns the errors it audit-logged.
func (m *User) saveRelated() error {
	var settingsErr, detailsErr error

	if settingsErr = m.Settings().Save(); settingsErr != nil {
		event.AuditErr([]string{"user %s", "failed to save settings", status.Error(settingsErr)}, m.RefID)
	}
	if detailsErr = m.Details().Save(); detailsErr != nil {
		event.AuditErr([]string{"user %s", "failed to save details", status.Error(detailsErr)}, m.RefID)
	}

	return errors.Join(settingsErr, detailsErr)
}

// Updates multiple properties in the database.
func (m *User) Updates(values any) error {
	return UnscopedDb().Model(m).Updates(values).Error
}

// BeforeCreate sets a random UID if needed before inserting a new row to the database.
func (m *User) BeforeCreate(tx *gorm.DB) error {
	if m.UserSettings != nil {
		m.UserSettings.UserUID = m.UserUID
	}

	if m.UserDetails != nil {
		m.UserDetails.UserUID = m.UserUID
	}

	m.GenerateTokens(false)

	if rnd.InvalidRefID(m.RefID) {
		m.RefID = rnd.RefID(UserPrefix)
		tx.Statement.SetColumn("RefID", m.RefID)
	}

	if rnd.IsUnique(m.UserUID, UserUID) {
		return nil
	}

	m.UserUID = rnd.GenerateUID(UserUID)
	tx.Statement.SetColumn("UserUID", m.UserUID)

	return nil
}

// IsExpired checks if the user account has expired.
func (m *User) IsExpired() bool {
	if m.ExpiresAt == nil {
		return false
	}

	return m.ExpiresAt.Before(time.Now())
}

// IsDisabled checks if the user account has been deleted or has expired.
func (m *User) IsDisabled() bool {
	if m == nil {
		return true
	}

	return m.IsDeleted() || m.IsExpired() && !m.SuperAdmin
}

// UpdateLoginTime updates the login timestamp and returns it if successful.
func (m *User) UpdateLoginTime() *time.Time {
	if m == nil {
		return nil
	} else if m.IsDeleted() {
		return nil
	}

	// Align a super admin's stored role with the running edition on login so a
	// leftover out-of-edition role (e.g. a Portal cluster_admin on a Plus
	// instance) does not surface in the admin UI. No-op for regular accounts.
	if m.NormalizeAdminRole() {
		if err := Db().Model(m).UpdateColumn("UserRole", m.UserRole).Error; err == nil {
			event.AuditInfo([]string{"users", "%s", "role normalized to %s", status.Succeeded}, clean.Log(m.UserName), m.UserRole)
		}
	}

	timeStamp := TimeStamp()

	if err := Db().Model(m).UpdateColumn("LoginAt", timeStamp).Error; err != nil {
		return nil
	}

	m.LoginAt = timeStamp

	return timeStamp
}

// CanLogIn checks if the user is allowed to log in and use the Web UI/API.
func (m *User) CanLogIn() bool {
	if m == nil {
		return false
	} else if m.IsSystemOrInvalid() || m.IsDeleted() || m.HasProvider(authn.ProviderNone) {
		return false
	} else if !m.CanLogin && !m.SuperAdmin || m.UserName == "" {
		return false
	} else if m.IsDisabled() || m.IsUnknown() || !m.IsRegistered() {
		return false
	} else {
		return acl.Rules.Allow(acl.ResourceConfig, m.AclRole(), acl.AccessOwn)
	}
}

// isInactive reports whether the account is registered, but deleted, expired, deactivated, or without a role.
func (m *User) isInactive() bool {
	if m == nil || !m.IsRegistered() {
		return false
	}

	return m.IsDisabled() || m.HasProvider(authn.ProviderNone) || m.HasRole(acl.RoleNone)
}

// DenyLogIn checks if the user should be denied access to the web UI/API
func (m *User) DenyLogIn() bool {
	return !m.CanLogIn()
}

// DenyClientAccess checks if client applications bound to the user must be refused. Unlike DenyLogIn,
// it does not consult CanLogin, so they keep working within their own scope while web login is disabled.
func (m *User) DenyClientAccess() bool {
	if m == nil {
		return true
	}

	return m.IsDisabled() || m.IsUnknown() || !m.IsRegistered() || m.HasProvider(authn.ProviderNone)
}

// DenyLoginSession checks if a login session of the account must be refused: outside public mode, a registered
// account must be able to sign in.
func (m *User) DenyLoginSession(public bool) bool {
	return !public && m.IsRegistered() && m.DenyLogIn()
}

// CanUseWebDAV checks whether the user is allowed to use WebDAV to synchronize files.
func (m *User) CanUseWebDAV() bool {
	if m == nil {
		// Abort check if user is nil for any reason.
		return false
	} else if !m.WebDAV || m.IsSystemOrInvalid() || m.IsDisabled() || m.IsUnknown() || !m.IsRegistered() || m.HasProvider(authn.ProviderNone) {
		// Deny WebDAV access if WebDAV is disabled, the user does not have a
		// regular, registered account, or the account has been deactivated.
		return false
	} else {
		// Check if the ACL allows downloading files via WebDAV based on the user role.
		return acl.Rules.Allow(acl.ResourceWebDAV, m.AclRole(), acl.ActionDownload)
	}
}

// CanUseMCP checks whether the user may use the MCP server, which the MCP setting allows unless it is -1.
func (m *User) CanUseMCP() bool {
	if m == nil || m.MCP < 0 || m.IsSystemOrInvalid() || m.IsDisabled() || m.IsUnknown() || !m.IsRegistered() || m.HasProvider(authn.ProviderNone) {
		return false
	}

	return acl.Rules.Allow(acl.ResourceMCP, m.AclRole(), acl.ActionView)
}

// CanUpload checks if the user is allowed to upload files.
func (m *User) CanUpload() bool {
	if m == nil {
		// Abort check if user is nil for any reason.
		return false
	} else if m.IsDisabled() || m.HasProvider(authn.ProviderNone) || m.IsUnknown() {
		// Deny uploading if the user is unknown or the account has been deactivated.
		return false
	} else {
		// Check if the ACL allows uploading photos based on the user role.
		return acl.Rules.Allow(acl.ResourcePhotos, m.AclRole(), acl.ActionUpload)
	}
}

// DefaultBasePath returns the default base path of the user, named after the user handle or, if the
// username has no valid handle, "+" and the user UID, a name no handle can take. It returns an empty
// string if neither is available.
func (m *User) DefaultBasePath() string {
	if m.ValidHandle() {
		return path.Join(UsersPath, m.Handle())
	} else if rnd.IsUID(m.UserUID, UserUID) {
		return path.Join(UsersPath, "+"+m.UserUID)
	}

	return ""
}

// ValidHandle reports whether the username yields a handle that can name the user's default folder.
func (m *User) ValidHandle() bool {
	return m.Handle() != ""
}

// RequiresBasePath reports whether the user may only access files in their own base path, so that
// access requires one.
func (m *User) RequiresBasePath() bool {
	return m.AclRole().RequiresBasePath()
}

// GetBasePath returns the user's relative base path. A default resolved from a username without a
// valid handle is replaced by the default based on the user UID.
func (m *User) GetBasePath() string {
	if m.BasePath == "" && m.RequiresBasePath() {
		m.BasePath = m.DefaultBasePath()
	} else if !m.ValidHandle() && (m.BasePath == UsersPath || m.BasePath == ".") {
		m.BasePath = m.DefaultBasePath()
	}

	return m.BasePath
}

// SetBasePath changes the user's relative base path.
func (m *User) SetBasePath(dir string) *User {
	if list.Contains(list.List{"", ".", "./", "/", "\\"}, dir) {
		m.BasePath = ""
	} else if dir == "~" && m.UserName != "" {
		m.BasePath = m.DefaultBasePath()
	} else {
		m.BasePath = clean.UserPath(dir)
	}

	return m
}

// GetUploadPath returns the user's relative upload path.
func (m *User) GetUploadPath() string {
	basePath := m.GetBasePath()

	if list.Contains(list.List{"", ".", "./"}, m.UploadPath) {
		return basePath
	} else if basePath != "" && strings.HasPrefix(m.UploadPath, basePath+"/") {
		return m.UploadPath
	} else if basePath == "" && m.UploadPath == "~" && m.UserName != "" {
		return m.DefaultBasePath()
	}

	return path.Join(basePath, m.UploadPath)
}

// SetUploadPath changes the user's relative upload path.
func (m *User) SetUploadPath(dir string) *User {
	basePath := m.GetBasePath()

	if list.Contains(list.List{"", ".", "./", "/", "\\"}, dir) {
		m.UploadPath = ""
	} else if basePath == "" && dir == "~" && m.UserName != "" {
		m.UploadPath = m.DefaultBasePath()
	} else {
		m.UploadPath = clean.UserPath(dir)
	}

	return m
}

// String returns an identifier that can be used in logs.
func (m *User) String() string {
	if m == nil {
		return "User<nil>"
	}

	if n := m.Username(); n != "" {
		return clean.LogQuote(n)
	} else if n = m.FullName(); n != "" {
		return clean.LogQuote(n)
	}

	return clean.Log(m.UserUID)
}

// Provider returns the authentication provider name.
func (m *User) Provider() authn.ProviderType {
	if m.AuthProvider != "" {
		return authn.ProviderType(m.AuthProvider)
	} else if m.ID == Visitor.ID {
		return authn.ProviderLink
	} else if m.ID == 1 {
		return authn.ProviderLocal
	} else if m.UserName != "" && m.ID > 0 {
		return authn.ProviderDefault
	}

	return authn.ProviderNone
}

// HasProvider checks if the user has the given auth provider.
func (m *User) HasProvider(t authn.ProviderType) bool {
	return m.Provider().Is(t)
}

// SetProvider set the authentication provider.
func (m *User) SetProvider(t authn.ProviderType) *User {
	if m == nil {
		return nil
	} else if t == "" {
		return m
	}

	returns := !m.Provider().SupportsPasscodeAuthentication() && t.SupportsPasscodeAuthentication()

	m.AuthProvider = t.String()

	if !m.Provider().SupportsPasscodeAuthentication() && m.Method().Is(authn.Method2FA) {
		m.AuthMethod = ""
	} else if returns && m.Method() == authn.MethodUndefined && m.hasActivatedPasscode() {
		// An account that returns to a provider with passcodes keeps the 2FA that a provider change cleared.
		m.AuthMethod = authn.Method2FA.String()
	}

	return m
}

// Method returns the authentication method.
func (m *User) Method() authn.MethodType {
	return authn.Method(m.AuthMethod)
}

// SetMethod sets a custom authentication method.
func (m *User) SetMethod(method authn.MethodType) *User {
	if m == nil {
		return nil
	} else if method == "" {
		return m
	}

	// It must not be possible to activate 2FA if the authentication provider does not support passcodes.
	if !m.Provider().SupportsPasscodeAuthentication() && method.Is(authn.Method2FA) {
		return m
	}

	// Disabling 2FA deletes the passcode once the account is saved, so a provider change cannot enable it again.
	if method.Is(authn.Method2FA) {
		m.dropPasscode = false
	} else if m.Method().Is(authn.Method2FA) {
		m.dropPasscode = true
	}

	m.AuthMethod = method.String()

	return m
}

// setProviderAndMethod sets the provider and method of the form, so that disabling 2FA in the same form deletes the
// passcode also when the provider change clears the method first.
func (m *User) setProviderAndMethod(frm form.User) {
	twoFactor := m.Method().Is(authn.Method2FA)

	m.SetProvider(frm.Provider())
	m.SetMethod(frm.Method())

	if method := frm.Method(); twoFactor && method != authn.MethodUndefined && !method.Is(authn.Method2FA) {
		m.dropPasscode = true
	}
}

// hasActivatedPasscode reports whether the account has an activated passcode.
func (m *User) hasActivatedPasscode() bool {
	if m == nil || !m.HasUID() {
		return false
	}

	passcode := m.Passcode(authn.KeyTOTP)

	return passcode != nil && passcode.ActivatedAt != nil
}

// deleteDisabledPasscode deletes the TOTP passcode of a saved account whose 2FA has been disabled.
func (m *User) deleteDisabledPasscode() {
	if m == nil || !m.dropPasscode {
		return
	}

	m.dropPasscode = false

	if m.Method().Is(authn.Method2FA) {
		return
	}

	if res := UnscopedDb().Delete(&Passcode{}, "uid = ? AND key_type = ?", m.UserUID, authn.KeyTOTP.String()); res.Error != nil {
		event.AuditErr([]string{"user %s", "passcode", "delete", status.Error(res.Error)}, m.RefID)
	} else if res.RowsAffected > 0 {
		event.AuditInfo([]string{"user %s", "passcode", status.Deleted}, m.RefID)
	}
}

// SetAuthID sets a custom authentication identifier and detaches it from other accounts.
func (m *User) SetAuthID(id, issuer string) *User {
	if m.setAuthID(id, issuer) {
		m.DetachAuthID()
	}

	return m
}

// setAuthID sets the auth id and issuer if the id is not empty, without changing other accounts.
func (m *User) setAuthID(id, issuer string) bool {
	authId := clean.Auth(id)

	if authId == "" {
		return false
	}

	m.AuthID = authId
	m.AuthIssuer = clean.Uri(issuer)

	return true
}

// FindAuthIDHolders returns the accounts other than uid that hold the auth id for the provider, scoped to
// accounts without an issuer or with the same issuer as FindUser does, or to any issuer if it is empty.
func FindAuthIDHolders(provider, authId, issuer, uid string) (holders Users, err error) {
	if provider == "" || authId == "" {
		return holders, nil
	}

	stmt := WhereAuthIssuer(UnscopedDb().Where("user_uid <> ? AND auth_provider = ? AND auth_id = ?", uid, provider, authId), issuer)

	err = stmt.Find(&holders).Error

	return holders, err
}

// DetachAuthID sets the provider of other accounts holding the auth id to none and revokes their
// sessions, as for other privilege changes. Super admins keep the identifier.
func (m *User) DetachAuthID() {
	const cond = "user_uid = ? AND auth_provider = ? AND auth_id = ? AND super_admin = FALSE"

	if !m.HasUID() || m.AuthProvider == "" || m.AuthID == "" {
		return
	}

	holders, err := FindAuthIDHolders(m.AuthProvider, m.AuthID, m.AuthIssuer, m.UserUID)

	if err != nil {
		event.AuditErr([]string{"user %s", "failed to resolve auth id conflicts", status.Error(err)}, m.RefID)
		return
	}

	for i := range holders {
		other := &holders[i]

		if other.SuperAdmin {
			continue
		}

		res := UnscopedDb().Model(&User{}).Where(cond, other.UserUID, m.AuthProvider, m.AuthID).
			Updates(Values{"auth_id": "", "auth_provider": authn.ProviderNone})

		if res.Error != nil {
			event.AuditErr([]string{"user %s", "failed to resolve auth id conflicts", status.Error(res.Error)}, m.RefID)
			continue
		} else if res.RowsAffected == 0 {
			continue
		}

		other.AuthID = ""
		other.AuthProvider = authn.ProviderNone.String()
		m.detached = append(m.detached, other.UserUID)
		FlushUserSessionCache(other.UserUID)
		revoked := other.RevokeDerivedSessions(nil)

		event.AuditWarn([]string{"user %s", "auth id detached from user %s", "%d sessions revoked", status.Updated}, m.RefID, other.RefID, revoked)
	}
}

// DetachedAccounts returns the UIDs of the accounts from which DetachAuthID has removed the auth id of this one.
func (m *User) DetachedAccounts() []string {
	if m == nil {
		return nil
	}

	return m.detached
}

// UpdateAuthID updates the custom authentication identifier and then detaches it from other accounts.
func (m *User) UpdateAuthID(id, issuer string) error {
	if m.InvalidUID() {
		return errors.New("invalid user uid")
	}

	detach := m.setAuthID(id, issuer)

	// Update auth id and issuer record.
	if err := m.Updates(Values{
		"AuthID":     m.AuthID,
		"AuthIssuer": m.AuthIssuer,
	}); err != nil {
		return err
	}

	if detach {
		m.DetachAuthID()
	}

	return nil
}

// AuthInfo returns information about the authentication type.
func (m *User) AuthInfo() string {
	provider := m.Provider()
	method := m.Method()

	if method.IsDefault() {
		return provider.Pretty()
	}

	return fmt.Sprintf("%s (%s)", provider.Pretty(), method.Pretty())
}

// Passcode returns the related auth key by type, if one exists.
func (m *User) Passcode(t authn.KeyType) *Passcode {
	if m == nil {
		return nil
	} else if m.UserUID == "" {
		return nil
	}

	return FindPasscode(Passcode{UID: m.GetUID(), KeyType: t.String()})
}

// Username returns the user's login name as sanitized string.
func (m *User) Username() string {
	return clean.Username(m.UserName)
}

// SetUsername sets the login username to the specified string.
func (m *User) SetUsername(login string) (err error) {
	if m.ID < 0 {
		return fmt.Errorf("system users cannot be modified")
	}

	raw := login
	login = clean.Username(login)

	// Empty?
	if login == "" {
		return fmt.Errorf("username is empty")
	} else if m.UserName == login {
		return nil
	} else if !authn.IsASCIIUsername(raw) {
		return m.usernameASCIIError(raw)
	} else if m.ID != 1 && !authn.PortableUsername(raw) {
		return fmt.Errorf("username %s is not supported", clean.LogQuote(raw))
	} else if m.UserName != "" && m.ID != 1 {
		// An account whose stored name the sanitizer no longer accepts may be renamed, since
		// that is the only way to repair it.
		if _, nameErr := authn.Username(m.UserName); nameErr == nil {
			return fmt.Errorf("username cannot be changed")
		}
	}

	// Update username and slug.
	m.UserName = login

	// Update display name.
	if m.DisplayName == "" || m.DisplayName == AdminDisplayName && m.ID == 1 {
		m.DisplayName = m.FullName()
	}

	return nil
}

// UpdateUsername changes the login name in the database.
func (m *User) UpdateUsername(login string) (err error) {
	// Check if the name already exists or has not changed.
	if m.UserName == login || m.ID <= 0 {
		return nil
	} else if user := FindUserByName(login); user != nil {
		return fmt.Errorf("user %s already exists", clean.LogQuote(login))
	}

	// Set new username.
	if err = m.SetUsername(login); err != nil {
		return err
	}

	// Save to database.
	return m.Updates(Values{
		"UserName":    m.UserName,
		"DisplayName": m.DisplayName,
	})
}

// Email returns the user's login email for authentication.
func (m *User) Email() string {
	return clean.Email(m.UserEmail)
}

// Handle returns the user's login handle.
func (m *User) Handle() string {
	return clean.Handle(m.UserName)
}

// FullName returns the name of the user for display purposes.
func (m *User) FullName() string {
	if m.DisplayName != "" {
		return m.DisplayName
	}

	if n := m.Details().DisplayName(); n != "" {
		return n
	}

	return clean.NameCapitalized(strings.ReplaceAll(m.Handle(), ".", " "))
}

// SetRole sets the user role specified as string.
func (m *User) SetRole(role string) *User {
	m.UserRole = acl.ParseRole(role).String()

	return m
}

// HasRole checks the user role specified as string.
func (m *User) HasRole(role acl.Role) bool {
	return m.AclRole() == role
}

// AclRole returns the user role for ACL permission checks.
func (m *User) AclRole() acl.Role {
	role := clean.Role(m.UserRole)

	switch {
	case m.SuperAdmin:
		// SuperAdmins map to the strongest operator role available. On Portal
		// builds that is cluster_admin (registered in acl.UserRoles); CE/Pro
		// leave it unregistered, so super admins resolve to RoleAdmin there.
		if r, ok := acl.UserRoles[acl.RoleClusterAdmin.String()]; ok {
			return r
		}
		return acl.RoleAdmin
	case role == "":
		return acl.RoleNone
	case m.UserName == "":
		return acl.RoleVisitor
	default:
		return acl.UserRoles[role]
	}
}

// NormalizeAdminRole aligns a super admin's stored role with the running
// edition. A SuperAdmin's effective role is fixed by the edition — cluster_admin
// when the edition registers it (the Portal), otherwise admin — which is exactly
// what AclRole resolves at runtime. Persisting that target means a stored role
// which differs from it (most often a leftover Portal cluster_admin on a Plus/Pro
// instance, but also any non-admin-tier role) is rewritten so the stored and
// effective roles agree and the value no longer surfaces as a disabled,
// out-of-edition role in the admin UI. The target is derived from the edition's
// registered roles, not from entity.Admin, because CreateDefaultUsers overwrites
// Admin with the stored seed-admin row at bootstrap. It only ever touches super
// admins, so it cannot grant or revoke privileges for a regular account. Returns
// true if the role was changed; the caller persists the result.
func (m *User) NormalizeAdminRole() bool {
	if m == nil || !m.SuperAdmin {
		return false
	}

	// The edition's super-admin role (mirrors AclRole's SuperAdmin branch).
	target := acl.RoleAdmin.String()
	if _, ok := acl.UserRoles[acl.RoleClusterAdmin.String()]; ok {
		target = acl.RoleClusterAdmin.String()
	}

	if clean.Role(m.UserRole) == target {
		return false
	}

	m.SetRole(target)

	return true
}

// Settings returns the user settings and initializes them if necessary.
func (m *User) Settings() *UserSettings {
	if m.UserSettings != nil {
		m.UserSettings.UserUID = m.UserUID
		return m.UserSettings
	} else if m.GetUID() == "" {
		m.UserSettings = &UserSettings{}
		return m.UserSettings
	} else if err := CreateUserSettings(m); err != nil {
		m.UserSettings = NewUserSettings(m.UserUID)
	}

	return m.UserSettings
}

// Details returns user profile information and initializes it if needed.
func (m *User) Details() *UserDetails {
	if m.UserDetails != nil {
		m.UserDetails.UserUID = m.UserUID
		return m.UserDetails
	} else if m.GetUID() == "" {
		m.UserDetails = &UserDetails{}
		return m.UserDetails
	} else if err := CreateUserDetails(m); err != nil {
		m.UserDetails = NewUserDetails(m.UserUID)
	}

	return m.UserDetails
}

// Scope returns optional user account scope as sanitized string.
func (m *User) Scope() string {
	if m.UserScope == "" {
		return "*"
	}

	return clean.Scope(m.UserScope)
}

// HasScope returns true if the user has scope restrictions.
func (m *User) HasScope() bool {
	return m.UserScope != "" && m.UserScope != list.Any
}

// NoScope returns true if the user has no scope restrictions.
func (m *User) NoScope() bool {
	return !m.HasScope()
}

// UpdateScope updates optional user account scope.
func (m *User) UpdateScope(scope string) error {
	m.UserScope = clean.Scope(scope)
	return m.Updates(Values{"user_scope": m.UserScope})
}

// Attr returns optional user account attributes as sanitized string.
// Example: https://learn.microsoft.com/en-us/troubleshoot/windows-server/identity/useraccountcontrol-manipulate-account-properties
func (m *User) Attr() string {
	return clean.Attr(m.UserAttr)
}

// UpdateAttr updates optional user account attributes.
func (m *User) UpdateAttr(attr string) error {
	m.UserAttr = clean.Attr(attr)
	return m.Updates(Values{"user_attr": m.UserAttr})
}

// IsRegistered checks if this user has a registered account with a valid ID, username, and role.
func (m *User) IsRegistered() bool {
	if m == nil {
		return false
	}

	// Registered users must have an ID, a UID, a username and a known role, except visitor.
	return m.ID > 0 && m.UserName != "" && m.HasUID() && !m.IsVisitor()
}

// NotRegistered checks if the user is not registered with an own account.
func (m *User) NotRegistered() bool {
	return !m.IsRegistered()
}

// Equal returns true if the user specified matches.
func (m *User) Equal(u *User) bool {
	if m == nil || u == nil {
		return false
	}

	return m.UserUID == u.UserUID
}

// IsAdmin checks if the user is an admin with username. The Portal-only
// cluster_admin operator role counts as an admin so account-management logic
// (e.g. SaveForm role changes) treats it like a regular admin.
func (m *User) IsAdmin() bool {
	if m == nil {
		return false
	}

	if !m.IsSuperAdmin() && !m.IsRegistered() {
		return false
	}

	if m.IsSuperAdmin() {
		return true
	}

	return acl.IsAdminRole(m.AclRole())
}

// IsSuperAdmin checks if the user is a super admin.
func (m *User) IsSuperAdmin() bool {
	if m == nil {
		return false
	}

	return m.SuperAdmin
}

// IsVisitor checks if the user is a sharing link visitor.
func (m *User) IsVisitor() bool {
	return m.AclRole() == acl.RoleVisitor || m.ID == Visitor.ID
}

// HasSharedAccessOnly checks if the user as only access to shared resources.
func (m *User) HasSharedAccessOnly(resource acl.Resource) bool {
	if acl.Rules.Deny(resource, m.AclRole(), acl.AccessShared) {
		return false
	}

	return acl.Rules.DenyAll(resource, m.AclRole(), acl.Permissions{acl.AccessAll, acl.AccessLibrary})
}

// IsUnknown checks if the user is unknown.
func (m *User) IsUnknown() bool {
	if m == nil {
		return true
	}

	return m.InvalidUID() || m.ID == UnknownUser.ID || m.UserUID == UnknownUser.UserUID || m.HasRole(acl.RoleNone)
}

// releasePreviewTokens removes the preview token registrations of the account's stored sessions.
func (m *User) releasePreviewTokens() {
	var ids []string

	if m.UserUID == "" {
		return
	}

	if err := Db().Model(&Session{}).Where("user_uid = ?", m.UserUID).Pluck("id", &ids).Error; err != nil {
		event.AuditErr([]string{"user %s", "failed to release preview tokens", status.Error(err)}, m.RefID)
		return
	}

	for _, id := range ids {
		PreviewToken.Unset(id)
	}
}

// RevokeDerivedSessions deletes user login sessions, including those created using app passwords.
func (m *User) RevokeDerivedSessions(omit []string) (deleted int) {
	return m.RevokeSessions(omit, authn.RevokeDerivedSessions)
}

// RevokeSessions deletes all user sessions depending on the scope, except for the ones specified to omit.
func (m *User) RevokeSessions(omit []string, scope authn.SessionScope) (deleted int) {
	if m.UserUID == "" {
		return 0
	}

	// Limit deletion to the user's own sessions, excluding the ids passed as argument.
	stmt := Db().Where("user_uid = ?", m.UserUID)

	if len(omit) > 0 {
		stmt = stmt.Where("id NOT IN (?)", omit)
	}

	// Restrict the session types removed based on the revocation scope.
	switch scope {
	case authn.RevokeLoginSessions:
		// Keep app passwords, client access tokens, and sessions derived from app passwords.
		stmt = stmt.Where("auth_provider NOT IN (?)", authn.ClientProviders)
	case authn.RevokeDerivedSessions:
		// Keep app passwords and client access tokens, but delete regular
		// login sessions and those derived from app passwords.
		stmt = stmt.Where("auth_provider NOT IN (?) OR auth_method = ?",
			authn.ClientProviders, authn.MethodSession.String())
	case authn.RevokeAllSessions:
		// Remove all sessions, including app passwords, client access tokens, and derived sessions.
	}

	// Grants of connected apps end together with derived sessions, which also removes their access tokens.
	if scope == authn.RevokeDerivedSessions || scope == authn.RevokeAllSessions {
		m.RevokeGrants()
	}

	// Fetch matching sessions from the database.
	sess := Sessions{}

	if err := stmt.Find(&sess).Error; err != nil {
		event.AuditErr([]string{"user %s", "failed to invalidate sessions", status.Error(err)}, m.RefID)
		return 0
	}

	// Delete sessions from cache and database.
	for _, s := range sess {
		if err := s.Delete(); err != nil {
			event.AuditWarn([]string{"user %s", "failed to invalidate session %s", status.Error(err)}, m.RefID, clean.Log(s.RefID))
		} else {
			deleted++
		}
	}

	// Release the preview token registrations of the sessions an inactive account keeps, such as app passwords.
	if m.isInactive() {
		m.releasePreviewTokens()
	}

	// Return number of deleted sessions.
	return deleted
}

// SetPassword sets a new password stored as hash.
func (m *User) SetPassword(password string) error {
	if !m.IsRegistered() {
		return fmt.Errorf("only registered users can change their password")
	}

	if err := ValidatePasswordLength(password); err != nil {
		return err
	}

	pw := NewPassword(m.UserUID, password, false)

	if err := pw.Save(); err != nil {
		return err
	}

	// A new password ends the connected apps of the account.
	m.RevokeGrants()

	return m.RegenerateTokens()
}

// ValidatePasswordLength returns an error if the password is too short or too long to be set.
func ValidatePasswordLength(password string) error {
	if len([]rune(password)) < PasswordLength {
		return fmt.Errorf("password must have at least %d characters", PasswordLength)
	} else if len(password) > txt.ClipPassword {
		return fmt.Errorf("password must have less than %d characters", txt.ClipPassword)
	}

	return nil
}

// DeletePassword removes the password of the user account, if one has been set.
func (m *User) DeletePassword() (err error) {
	// Make sure the user has a valid UID.
	if m.InvalidUID() {
		return fmt.Errorf("invalid user uid")
	}

	// Find local account password.
	pw := FindPassword(m.UserUID)

	// Return without error if no password has been set.
	if pw == nil {
		return nil
	}

	// Remove local account password.
	if err = pw.Delete(); err != nil {
		event.AuditErr([]string{"user %s", "failed to remove password", status.Error(err)}, m.RefID)
	} else {
		event.AuditWarn([]string{"user %s", "password has been removed"}, m.RefID)
		m.RevokeGrants()
	}

	return err
}

// ClearRestoredPassword removes the local password of a restored account whose provider is oidc, so that it signs
// in through its identity provider. A restore that sets a new password does not call it.
func (m *User) ClearRestoredPassword() error {
	if m == nil || !m.Provider().Is(authn.ProviderOIDC) {
		return nil
	}

	if err := m.DeletePassword(); err != nil {
		return err
	}

	FlushUserSessionCache(m.UserUID)

	return nil
}

// RestoreChangesCredentials reports whether restoring the deleted account with the form values would set a password
// or change its auth provider, auth method, auth id or issuer, or the password an account restored as oidc drops.
// Any password counts, so the result does not depend on the stored one.
func (m *User) RestoreChangesCredentials(frm form.User) bool {
	if m == nil {
		return false
	} else if frm.Password != "" {
		return true
	}

	restored := *m
	restored.setProviderAndMethod(frm)
	restored.setAuthID(frm.AuthID, frm.AuthIssuer)

	switch {
	case restored.Provider() != m.Provider(), effectiveMethod(restored.Method()) != effectiveMethod(m.Method()):
		return true
	case restored.AuthID != m.AuthID, restored.AuthIssuer != m.AuthIssuer:
		return true
	}

	pw := FindPassword(m.UserUID)

	return pw != nil && !pw.Empty() && restored.Provider().Is(authn.ProviderOIDC)
}

// effectiveMethod returns the auth method that applies, which is the default method when none is set.
func effectiveMethod(method authn.MethodType) authn.MethodType {
	if method == authn.MethodUndefined {
		return authn.MethodDefault
	}

	return method
}

// RevokeGrants ends the apps connected to the account, with their access tokens and pending authorization codes,
// and returns the number of revoked grants.
func (m *User) RevokeGrants() int {
	if m == nil || m.UserUID == "" {
		return 0
	}

	if err := UnscopedDb().Delete(&AuthCode{}, "user_uid = ?", m.UserUID).Error; err != nil {
		event.AuditErr([]string{"user %s", "failed to remove authorization codes", status.Error(err)}, m.RefID)
	}

	n := DeleteUserGrants(m.UserUID)

	if n > 0 {
		event.AuditInfo([]string{"user %s", "revoked %d connected apps", status.Deleted}, m.RefID, n)
	}

	return n
}

// InvalidPassword returns true if the specified password is invalid or the account is not registered.
func (m *User) InvalidPassword(s string) bool {
	// Fail if not a registered user account.
	if !m.IsRegistered() {
		log.Warn("only registered users can log in")
		return true
	}

	// Fail if no password has been provided.
	if s == "" {
		return true
	}

	// Find local account password.
	pw := FindPassword(m.UserUID)

	// Fail if no password has been set.
	if pw == nil {
		return true
	}

	// Fail if the specified password is invalid.
	if pw.Invalid(s) {
		return true
	}

	// Password seems to be valid!
	return false
}

// VerifyPassword checks if the user has the specified password and the account is registered.
func (m *User) VerifyPassword(s string) bool {
	return !m.InvalidPassword(s)
}

// InvalidPasscode returns true if the specified passcode cannot be verified or is invalid.
func (m *User) InvalidPasscode(code string) bool {
	if m == nil {
		return true
	}

	valid, _, _ := m.VerifyPasscode(code)

	return !valid
}

// VerifyPasscode checks if the specified passcode could be verified and is valid.
func (m *User) VerifyPasscode(code string) (valid bool, passcode *Passcode, err error) {
	var recovery bool

	if m == nil {
		err = errors.New("user is nil")
	} else if passcode = m.Passcode(authn.KeyTOTP); passcode == nil {
		err = authn.ErrPasscodeNotSetUp
	} else if code == "" {
		err = authn.ErrPasscodeRequired
	} else if l := len(code); l < 1 || l > 255 {
		err = authn.ErrInvalidPasscode
	} else if valid, recovery, err = passcode.Valid(code); recovery {
		// Deactivate 2FA if recovery code has been used.
		passcode, err = m.DeactivatePasscode()
	}

	return valid, passcode, err
}

// ActivatePasscode activates two-factor authentication with a passcode.
func (m *User) ActivatePasscode() (passcode *Passcode, err error) {
	if m == nil {
		err = errors.New("user is nil")
	} else if !m.Provider().SupportsPasscodeAuthentication() {
		err = authn.ErrPasscodeNotSupported
	} else if passcode = m.Passcode(authn.KeyTOTP); passcode == nil {
		// Cannot enable 2FA if user has no passcode.
		err = authn.ErrPasscodeNotSetUp
	} else if err = passcode.Activate(); err == nil {
		// Enable 2FA after passcode has been activated.
		err = m.SetMethod(authn.Method2FA).Save()
		FlushSessionCache()
	} else {
		log.Debugf("passcode: %s", clean.Error(err))
	}

	return passcode, err
}

// DeactivatePasscode disables two-factor authentication with a passcode.
func (m *User) DeactivatePasscode() (passcode *Passcode, err error) {
	if m == nil {
		err = errors.New("user is nil")
	} else if passcode = m.Passcode(authn.KeyTOTP); passcode == nil {
		// Disable 2FA if user has no passcode.
		err = m.SetMethod(authn.MethodDefault).Save()
		FlushSessionCache()
	} else if err = passcode.Delete(); err == nil {
		// Disable 2FA after passcode has been deleted.
		err = m.SetMethod(authn.MethodDefault).Save()
		FlushSessionCache()
	} else {
		log.Debugf("passcode: %s", clean.Error(err))
	}

	return passcode, err
}

// Validate checks if username, email and role are valid and returns an error otherwise. A refused value is
// returned as UserValidationError, a failed database query as is.
func (m *User) Validate() (err error) {
	// Validate username. A stored name keeps its form if another account holds the normalized one, as with
	// SetNormalizedUsername.
	userName, nameErr := m.normalizedUsername()

	if nameErr != nil {
		return UserValidationError{Err: nameErr}
	} else if m.ID <= 0 || userName == m.UserName || m.checkUsernameHolder(userName) == nil {
		m.UserName = userName
	}

	// Check if username also meets the length requirements.
	if len(m.Username()) < UsernameLength {
		return UserValidationError{Err: fmt.Errorf("username must have at least %d characters", UsernameLength)}
	}

	// Refuse a new username that does not yield a valid handle.
	if m.ID == 0 && !m.ValidHandle() {
		return UserValidationError{Err: fmt.Errorf("username %s is not supported", clean.LogQuote(m.UserName))}
	}

	// Check user role. An existing account may have role none, which disables it.
	if role, ok := acl.UserRoles[m.UserRole]; !ok || role == acl.RoleNone && m.ID <= 0 {
		return UserValidationError{Err: fmt.Errorf("unsupported user role")}
	}

	// Check if the username, and the normalized form of a kept name, is unique. An existing account is
	// compared byte for byte, so it stays editable beside an account the database compares as equal.
	var duplicates []User

	if err = Db().
		Where("user_name IN (?) AND id <> ?", []string{m.UserName, userName}, m.ID).
		Find(&duplicates).Error; err != nil {
		return err
	}

	for i := range duplicates {
		if m.ID <= 0 || duplicates[i].UserName == m.UserName || duplicates[i].UserName == userName {
			return UserValidationError{Err: fmt.Errorf("user %s already exists", clean.LogQuote(userName))}
		}
	}

	// Check the email address only if it is new or has changed, since it does not have to be unique.
	if m.UserEmail == "" || m.UserEmail == m.storedEmail() {
		return nil
	}

	// Parse and validate email address.
	if a, err := mail.ParseAddress(m.UserEmail); err != nil {
		return UserValidationError{Err: fmt.Errorf("email %s is invalid", clean.LogQuote(m.UserEmail))}
	} else if email := a.Address; !strings.ContainsRune(email, '.') {
		return UserValidationError{Err: fmt.Errorf("email %s does not have a fully qualified domain", clean.LogQuote(m.UserEmail))}
	} else {
		m.UserEmail = email
	}

	return nil
}

// normalizedUsername returns the username in the form Validate stores it. A stored name the sanitizer
// no longer accepts as written is normalized rather than refused, so an account provisioned earlier
// stays editable; a new one is refused, so the caller sees what was rejected. Only a new account
// must have an ASCII name, so existing names are never transliterated.
func (m *User) normalizedUsername() (string, error) {
	if m.ID <= 0 {
		userName, err := authn.NewUsername(m.UserName)

		if errors.Is(err, authn.ErrNotASCII) {
			return "", m.usernameASCIIError(m.UserName)
		} else if err != nil {
			return "", fmt.Errorf("username is %s", err.Error())
		}

		return userName, nil
	}

	userName, err := authn.Username(m.UserName)

	if err != nil && userName != "" {
		userName, err = authn.Username(userName)
	}

	if err != nil {
		return "", fmt.Errorf("username is %s", err.Error())
	}

	return userName, nil
}

// usernameASCIIError returns authn.ErrNotASCII, naming the ASCII form of name as an example if
// it is a username that no other account holds. If another account holds name itself, it reports that.
func (m *User) usernameASCIIError(name string) error {
	if s := clean.Username(name); s != "" && m.exactUsernameHolder(s) {
		return fmt.Errorf("user %s already exists", clean.LogQuote(s))
	}

	if s := authn.FoldUsername(name); len(s) >= UsernameLength && len(s) <= txt.ClipUsername &&
		clean.Handle(s) != "" && m.checkUsernameHolder(s) == nil {
		return fmt.Errorf("%w, e.g. %s", authn.ErrNotASCII, clean.LogQuote(s))
	}

	return authn.ErrNotASCII
}

// exactUsernameHolder reports whether another account, including a deleted one, has exactly the name.
func (m *User) exactUsernameHolder(name string) bool {
	var found []User

	if err := UnscopedDb().Where("user_name = ? AND id <> ?", name, m.ID).Find(&found).Error; err != nil {
		return false
	}

	for i := range found {
		if found[i].UserName == name {
			return true
		}
	}

	return false
}

// storedEmail returns the email address saved for the account, or an empty string if it has not been saved.
func (m *User) storedEmail() string {
	if m.ID <= 0 {
		return ""
	}

	stored := User{}

	if err := UnscopedDb().Select("user_email").Where("id = ?", m.ID).First(&stored).Error; err != nil {
		return ""
	}

	return stored.UserEmail
}

// SetFormValues sets the values specified in the form; DetachAuthID detaches the auth id from other
// accounts once the account is saved.
func (m *User) SetFormValues(frm form.User) *User {
	m.UserName = frm.Username()
	m.setProviderAndMethod(frm)
	m.setAuthID(frm.AuthID, frm.AuthIssuer)
	m.UserEmail = frm.Email()
	m.DisplayName = frm.DisplayName
	m.SuperAdmin = frm.SuperAdmin
	m.CanLogin = frm.CanLogin
	m.WebDAV = frm.WebDAV
	m.MCP = frm.MCPSetting()
	m.SetRole(frm.Role())
	if scope := frm.Scope(); scope != "" {
		m.UserScope = scope
	}
	m.UserAttr = frm.Attr()
	m.SetBasePath(frm.BasePath)
	m.SetUploadPath(frm.UploadPath)

	// Set display name default if empty.
	if m.DisplayName == "" || m.DisplayName == AdminDisplayName && m.ID == 1 {
		m.DisplayName = m.FullName()
	}

	return m
}

// GenerateTokens generates the preview token as needed.
func (m *User) GenerateTokens(force bool) *User {
	if m.ID < 0 {
		return m
	}

	if m.PreviewToken == "" || force {
		m.PreviewToken = GenerateToken()
	}

	return m
}

// RegenerateTokens replaces the existing preview token.
func (m *User) RegenerateTokens() error {
	if m.ID < 0 {
		return nil
	}

	// Remember the current token so its cached entry can be released once the new one is stored.
	oldPreviewToken := m.PreviewToken

	m.GenerateTokens(true)

	if err := m.Updates(Values{"preview_token": m.PreviewToken}); err != nil {
		return err
	}

	// Rewrite the copy on the user's sessions that still hold the replaced token, so a surviving session
	// (e.g. an app password) reloads the new one, then drop the replaced token from the in-memory cache.
	if oldPreviewToken != "" && oldPreviewToken != m.PreviewToken {
		if err := Db().Model(&Session{}).
			Where("user_uid = ? AND preview_token = ?", m.UserUID, oldPreviewToken).
			Update("preview_token", m.PreviewToken).Error; err != nil {
			event.AuditWarn([]string{"user %s", "failed to update session preview token", status.Error(err)}, m.RefID)
		} else {
			// Evict the account's cached sessions and WebDAV credentials so the next request reloads them.
			FlushUserSessionCache(m.UserUID)
		}

		// Released last, so a lookup that read the old row before the flush cannot keep it registered.
		PreviewToken.UnsetValue(oldPreviewToken)
	}

	return nil
}

// RefreshShares updates the list of shares.
func (m *User) RefreshShares() *User {
	m.UserShares = FindUserShares(m.GetUID())
	return m
}

// NoShares checks if the user has no shares yet.
func (m *User) NoShares() bool {
	if m.NotRegistered() {
		return true
	}

	return m.UserShares.Empty()
}

// HasShares checks if the user has any shares.
func (m *User) HasShares() bool {
	return !m.NoShares()
}

// HasShare if an uid was shared with the user.
func (m *User) HasShare(uid string) bool {
	if m.NotRegistered() || m.NoShares() {
		return false
	}

	// Check if the share list contains the specified UID.
	return m.UserShares.Contains(uid)
}

// SharedUIDs returns shared entity UIDs.
func (m *User) SharedUIDs() UIDs {
	if m.IsRegistered() && m.NoShares() {
		m.RefreshShares()
	}

	return m.UserShares.UIDs()
}

// RedeemToken updates shared entity UIDs using the specified token.
func (m *User) RedeemToken(token string) (n int) {
	if !m.IsRegistered() {
		return 0
	}

	granted := false

	// A share this link issued is counted without a new redemption, as the sharing page redeems on
	// every load. Every other outcome needs the link to admit it, and a link that admits none leaves
	// the share as it stands.
	for _, link := range FindRedeemedLinksByToken(token, "") {
		found := FindUserShare(UserShare{UserUID: m.GetUID(), ShareUID: link.ShareUID})

		if !link.Redeemable() {
			if found.IssuedBy(link) {
				n++
			}

			continue
		}

		if found != nil {
			// A lapsed row grants nothing, so reinstating it admits the account and counts a view as a
			// first share does. Taking over a row that still grants the record counts none, since the
			// account holds it either way.
			readmitted := found.Expired()

			if err := found.UpdateLink(link); err != nil {
				event.AuditErr([]string{"user %s", "share token update failed", status.Error(err)}, m.RefID)
			} else if readmitted {
				link.Redeem()

				granted = true
			}

			n++

			continue
		}

		share := NewUserShare(m.GetUID(), link.ShareUID, link.Perm, link.ExpiresAt())
		share.LinkUID = link.LinkUID
		share.Comment = link.Comment

		if err := share.Save(); err != nil {
			event.AuditErr([]string{"user %s", "share token redeem failed", status.Error(err)}, m.RefID)
			continue
		}

		link.Redeem()

		granted = true
		n++
	}

	// Reload the shares, so the caller sees what this redemption added. A cached list is re-derived
	// on read only while it is empty.
	if granted {
		m.RefreshShares()
	}

	return n
}

// Form returns a populated user form to perform changes.
func (m *User) Form() (form.User, error) {
	frm := form.User{UserDetails: &form.UserDetails{}}

	if err := deepcopier.Copy(m).To(&frm); err != nil {
		return frm, err
	}

	if err := deepcopier.Copy(m.UserDetails).To(frm.UserDetails); err != nil {
		return frm, err
	}

	// The copier skips this field, as its types differ.
	frm.DeletedAt = m.DeletedAt.Ptr()

	return frm, nil
}

// PrivilegeLevelChange checks if saving the form changes the user privileges.
func (m *User) PrivilegeLevelChange(frm form.User) bool {
	return m.UserRole != frm.Role() ||
		m.SuperAdmin != frm.SuperAdmin ||
		m.CanLogin != frm.CanLogin ||
		m.WebDAV != frm.WebDAV ||
		m.MCP != frm.MCPSetting() ||
		m.UserAttr != frm.Attr() ||
		m.AuthProvider != frm.AuthProvider ||
		m.AuthMethod != frm.AuthMethod ||
		m.AuthIssuer != frm.AuthIssuer ||
		m.AuthID != frm.AuthID ||
		m.BasePath != frm.BasePath ||
		m.UploadPath != frm.UploadPath
}

// SaveForm updates the entity using form data and stores it in the database.
// Privilege-level fields (role, login, WebDAV, MCP, paths) are applied only when byAdmin;
// the most sensitive ones (super-admin status, auth provider/method such as 2FA, external
// identity) also require a super admin u or bySuperAdmin. The caller decides both, since
// a principal without an account fails u.IsAdmin() and u.IsSuperAdmin().
func (m *User) SaveForm(frm form.User, u *User, byAdmin, bySuperAdmin bool) error {
	if m.UserName == "" || m.IsSystemOrInvalid() {
		return fmt.Errorf("system users cannot be modified")
	} else if frm.SuperAdmin && !acl.IsAdminRole(acl.Role(frm.Role())) {
		// Super admins must keep an admin-level role. cluster_admin is the
		// Portal operator role and counts as admin-level (it is unused on CE/Pro).
		return fmt.Errorf("super admin must not have a non-admin role")
	} else if frm.BasePath != "" && clean.UserPath(frm.BasePath) == "" {
		return fmt.Errorf("invalid base folder")
	} else if frm.UploadPath != "" && clean.UserPath(frm.UploadPath) == "" {
		return fmt.Errorf("invalid upload folder")
	}

	// Ignore details if not set.
	if frm.UserDetails == nil {
		// Ignore.
	} else if err := deepcopier.Copy(frm.UserDetails).To(m.UserDetails); err != nil {
		return err
	} else {
		m.UserDetails.UserCountry = clean.Country(m.UserDetails.UserCountry)
		m.UserDetails.UserAbout = txt.Clip(m.UserDetails.UserAbout, txt.ClipComment)
		m.UserDetails.UserBio = txt.Clip(m.UserDetails.UserBio, txt.ClipText)
	}

	// Sanitize display name.
	if n := clean.Name(frm.DisplayName); n != "" && n != m.DisplayName {
		m.SetDisplayName(n, SrcManual)
	}

	// Set display name default if empty.
	if m.DisplayName == "" || m.DisplayName == AdminDisplayName && m.ID == 1 {
		m.DisplayName = m.FullName()
	}

	// Only admins may change the email address, since it is not verified.
	if email := frm.Email(); email != "" && byAdmin {
		m.SetEmail(email)
	}

	// Apply privilege-level changes only when the caller is authorized as an
	// admin. A trusted cluster service principal has no end-user identity, so
	// the handler passes byAdmin explicitly instead of relying on u.IsAdmin(),
	// which a user-less token can never satisfy.
	detachAuthID, restored := false, false

	if u != nil && byAdmin {
		// Restore account.
		if frm.DeletedAt == nil && m.IsDeleted() {
			if err := m.CheckRestore(); err != nil {
				return err
			}

			m.DeletedAt = DeletedAt{}
			restored = true
		}

		// Prevent admins from locking themselves out: keep their current role
		// and keep login enabled on a self-save. Forcing RoleAdmin here would
		// silently demote a Portal cluster_admin; an explicit self role change
		// is already rejected by the update handler.
		if u.Equal(m) {
			m.CanLogin = true
		} else {
			m.SetRole(frm.Role())
			m.CanLogin = frm.CanLogin
		}

		m.WebDAV = frm.WebDAV
		m.MCP = frm.MCPSetting()
		m.UserAttr = frm.Attr()

		// Only super-admin-level authority may change the auth method or grant super admin:
		// an actual super admin, or bySuperAdmin (the trusted cluster service principal).
		if u.IsSuperAdmin() || bySuperAdmin {
			if !u.Equal(m) {
				m.SuperAdmin = frm.SuperAdmin
			}

			if !u.Equal(m) || frm.Provider() != authn.ProviderNone {
				m.setProviderAndMethod(frm)
			} else {
				m.SetMethod(frm.Method())
			}
			detachAuthID = m.setAuthID(frm.AuthID, frm.AuthIssuer)
		}

		m.SetBasePath(frm.BasePath)
		m.SetUploadPath(frm.UploadPath)
	}

	// Ensure super admins keep an admin-tier role that the running edition
	// actually registers; see NormalizeAdminRole.
	m.NormalizeAdminRole()

	// Settings and details are saved first, so that the account row is not changed when they fail.
	if err := m.saveRelated(); err != nil {
		return err
	}

	m.GenerateTokens(false)

	if err := UnscopedDb().Save(m).Error; err != nil {
		return err
	}

	m.deleteDisabledPasscode()

	// Other accounts are detached only once this one holds the auth id.
	if detachAuthID {
		m.DetachAuthID()
	}

	FlushUserSessionCache(m.UserUID)

	if restored {
		return m.ClearRestoredPassword()
	}

	return nil
}

// SetDisplayName sets a new display name and, if possible, splits it into its components.
func (m *User) SetDisplayName(name, src string) *User {
	name = clean.Name(name)

	d := m.Details()
	priority := SrcPriority[src] >= SrcPriority[d.NameSrc]

	if name == "" || !priority && m.DisplayName != "" {
		return m
	}

	m.DisplayName = name

	if !priority {
		return m
	}

	d.NameSrc = src

	// Try to parse name into components.
	n := txt.ParseName(name)

	d.NameTitle = n.Title
	d.GivenName = n.Given
	d.MiddleName = n.Middle
	d.FamilyName = n.Family
	d.NameSuffix = n.Suffix

	return m
}

// SetGivenName updates the user's given name.
func (m *User) SetGivenName(name string) *User {
	m.Details().SetGivenName(name)
	return m
}

// SetFamilyName updates the user's family name.
func (m *User) SetFamilyName(name string) *User {
	m.Details().SetFamilyName(name)
	return m
}

// HasAvatar reports if a user avatar image has been set.
func (m *User) HasAvatar() bool {
	if m == nil {
		return false
	}

	return m.Thumb != ""
}

// SetAvatar updates the user avatar image.
func (m *User) SetAvatar(thumb, thumbSrc string) error {
	if m.UserName == "" || m.IsSystemOrInvalid() {
		return fmt.Errorf("system user avatars cannot be changed")
	}

	if SrcPriority[thumbSrc] < SrcPriority[m.ThumbSrc] && m.Thumb != "" {
		return fmt.Errorf("no permission to change avatar")
	}

	m.Thumb = thumb
	m.ThumbSrc = thumbSrc

	return m.Updates(Values{"thumb": m.Thumb, "thumb_src": m.ThumbSrc})
}
