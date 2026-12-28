package entity

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/list"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
	"github.com/photoprism/photoprism/pkg/txt"
	"github.com/photoprism/photoprism/pkg/txt/report"
)

// SessionPrefix for RefID.
const (
	SessionPrefix = "sess"
	UnknownIP     = limiter.DefaultIP
)

// IdTokenMaxSize is the maximum number of bytes stored in the id_token column (see the IdToken
// field's VARBINARY size). It bounds the OIDC ID token kept for RP-initiated logout (id_token_hint);
// callers must not persist a longer value, since a truncated JWT is unusable as a logout hint.
const IdTokenMaxSize = 4096

// UsableIdToken returns the OIDC ID token to persist for RP-initiated logout: the token itself
// when it fits the id_token column, and nothing when it does not, since a provider refuses a
// truncated JWT as an id_token_hint and an absent hint ends the flow at the login page instead.
// It reports whether the token was dropped, which callers surface.
func UsableIdToken(idToken string) (usable string, dropped bool) {
	if len(idToken) > IdTokenMaxSize {
		return "", true
	}

	return idToken, false
}

// Sessions is a convenience alias for slices of Session.
type Sessions []Session

// Session represents an authenticated user or client session persisted in the database.
type Session struct {
	ID           string          `gorm:"type:bytes;size:2048;primaryKey;autoIncrement:false;" json:"-" yaml:"ID"`
	authToken    string          `gorm:"-" yaml:"-"`
	stored       bool            `gorm:"-" yaml:"-"`
	UserUID      string          `gorm:"type:bytes;size:42;index;default:'';" json:"UserUID" yaml:"UserUID,omitempty"`
	UserName     string          `gorm:"size:200;index;" json:"UserName" yaml:"UserName,omitempty"`
	user         *User           `gorm:"-" yaml:"-"`
	ClientUID    string          `gorm:"type:bytes;size:42;index;default:'';" json:"ClientUID" yaml:"ClientUID,omitempty"`
	ClientName   string          `gorm:"size:200;default:'';" json:"ClientName" yaml:"ClientName,omitempty"`
	ClientIP     string          `gorm:"size:64;column:client_ip;index" json:"ClientIP" yaml:"ClientIP,omitempty"`
	client       *Client         `gorm:"-" yaml:"-"`
	AuthProvider string          `gorm:"type:bytes;size:128;default:'';" json:"AuthProvider" yaml:"AuthProvider,omitempty"`
	AuthMethod   string          `gorm:"type:bytes;size:128;default:'';" json:"AuthMethod" yaml:"AuthMethod,omitempty"`
	AuthIssuer   string          `gorm:"type:bytes;size:255;default:'';" json:"AuthIssuer,omitempty" yaml:"AuthIssuer,omitempty"`
	AuthID       string          `gorm:"type:bytes;size:255;index;default:'';" json:"AuthID" yaml:"AuthID,omitempty"`
	AuthScope    string          `gorm:"size:1024;default:'';" json:"AuthScope" yaml:"AuthScope,omitempty"`
	AuthAudience string          `gorm:"type:bytes;size:512;default:'';" json:"-" yaml:"AuthAudience,omitempty"`
	GrantType    string          `gorm:"type:bytes;size:64;default:'';" json:"GrantType" yaml:"GrantType,omitempty"`
	LastActive   int64           `json:"LastActive" yaml:"LastActive,omitempty"`
	SessExpires  int64           `gorm:"index" json:"Expires" yaml:"Expires,omitempty"`
	SessTimeout  int64           `json:"Timeout" yaml:"Timeout,omitempty"`
	PreviewToken string          `gorm:"type:bytes;size:64;column:preview_token;default:'';" json:"-" yaml:"-"`
	AccessToken  string          `gorm:"type:bytes;size:4096;column:access_token;default:'';" json:"-" yaml:"-"`
	RefreshToken string          `gorm:"type:bytes;size:2048;column:refresh_token;default:'';" json:"-" yaml:"-"`
	IdToken      string          `gorm:"type:bytes;size:4096;column:id_token;default:'';" json:"-" yaml:"IdToken,omitempty"`
	UserAgent    string          `gorm:"size:512;" json:"UserAgent" yaml:"UserAgent,omitempty"`
	DataJSON     json.RawMessage `gorm:"type:bytes;size:16384;" json:"-" yaml:"Data,omitempty"`
	data         *SessionData    `gorm:"-" yaml:"-"`
	RefID        string          `gorm:"type:bytes;size:16;default:'';" json:"ID" yaml:"-"`
	LoginIP      string          `gorm:"size:64;column:login_ip" json:"LoginIP" yaml:"-"`
	LoginAt      *time.Time      `json:"LoginAt" yaml:"-"`
	CreatedAt    time.Time       `json:"CreatedAt" yaml:"CreatedAt"`
	UpdatedAt    time.Time       `json:"UpdatedAt" yaml:"UpdatedAt"`
	Status       int             `gorm:"-" json:"Status" yaml:"-"`

	cacheGeneration *AuthCacheGeneration `gorm:"-" json:"-" yaml:"-"`
}

// TableName returns the entity table name.
func (Session) TableName() string {
	return "auth_sessions"
}

// NewSession creates a new session with the expiration and idle time specified in seconds (-1 for infinite).
func NewSession(expiresIn, timeout int64) (sess *Session) {
	generation := CurrentAuthCacheGeneration()
	sess = &Session{cacheGeneration: &generation}

	sess.Regenerate()

	// Set session expiration time in seconds (-1 for infinite).
	sess.SetExpiresIn(expiresIn)

	// Set session idle time in seconds (-1 for infinite).
	sess.SetTimeout(timeout)

	return sess
}

// NewSessionFromToken creates a transient access-token session backed by the caller's bearer token.
// It copies scope, client metadata, and request context so service-key and API token flows can reuse
// the existing authorization path without persisting state.
func NewSessionFromToken(c *gin.Context, token, scope, refId string) *Session {
	if token == "" {
		return nil
	}

	// "vision-api"
	if !rnd.IsRefID(refId) {
		refId = rnd.AuthTokenID("key")
	}

	// Create new session
	sess := &Session{
		Status: http.StatusOK,
		RefID:  refId,
	}

	// Determine token string.
	sess.SetAuthToken(token)

	// Set scope/claims metadata.
	sess.SetScope(scope)
	sess.SetGrantType(authn.GrantToken)
	sess.SetMethod(authn.MethodDefault)
	sess.SetProvider(authn.ProviderAccessToken)
	sess.SetClientIP(header.ClientIP(c))
	sess.SetUserAgent(header.ClientUserAgent(c))

	// Derive timestamps from JWT claims when available.
	now := time.Now().UTC()

	sess.CreatedAt = now
	sess.UpdatedAt = now
	sess.LastActive = now.Unix()

	// Expires in 60 seconds.
	sess.SetExpiresIn(60)
	sess.SetTimeout(60)

	return sess
}

// SessionStatusUnauthorized returns a session with status unauthorized (401).
func SessionStatusUnauthorized() *Session {
	return &Session{Status: http.StatusUnauthorized}
}

// SessionStatusForbidden returns a session with status forbidden (403).
func SessionStatusForbidden() *Session {
	return &Session{Status: http.StatusForbidden}
}

// SessionStatusTooManyRequests returns a session with status too many requests (429).
func SessionStatusTooManyRequests() *Session {
	return &Session{Status: http.StatusTooManyRequests}
}

// FindSessionByRefID finds an existing session by ref ID.
func FindSessionByRefID(refId string) *Session {
	m, _ := LookupSessionByRefID(refId)
	return m
}

// LookupSessionByRefID returns the session with the specified reference ID. It returns neither a session nor
// an error if there is no such session, and the error if the session cannot be read.
func LookupSessionByRefID(refId string) (*Session, error) {
	if !rnd.IsRefID(refId) {
		return nil, nil
	}

	generation := CurrentAuthCacheGeneration()
	m := &Session{cacheGeneration: &generation}

	if err := UnscopedDb().Where("ref_id = ?", refId).First(m).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	m.stored = true

	return m, nil
}

// AuthToken returns the session's bearer token. Stored sessions read this value from
// the database/cache, while transient sessions (for example, portal JWTs) mirror the
// bearer presented in the current request so audit logs and diagnostics can report the
// correct token.
func (m *Session) AuthToken() string {
	return m.authToken
}

// SetAuthToken assigns the bearer token and derives the session ID from it. Always
// pass the exact token presented by the caller (JWT, API key, etc.) so follow-up
// actions reference the same value.
func (m *Session) SetAuthToken(authToken string) *Session {
	oldID := m.ID

	m.authToken = authToken
	m.ID = rnd.SessionID(authToken)
	m.stored = false

	// Release the preview token registered under the previous ID; saving or loading the session
	// registers it under the new one.
	if rnd.IsSessionID(oldID) && oldID != m.ID {
		PreviewToken.Unset(oldID)
	}

	return m
}

// AuthTokenType returns the authentication token type.
func (m *Session) AuthTokenType() string {
	return header.AuthBearer
}

// Regenerate (re-)initializes the session with a random auth token, ID, and RefID.
func (m *Session) Regenerate() *Session {
	if !rnd.IsSessionID(m.ID) {
		// Skip deleting existing session if session ID is not set (or invalid).
	} else if err := m.Delete(); err != nil {
		// Failed to delete existing session.
		event.AuditErr([]string{m.IP(), "session %s", "failed to delete", status.Error(err)}, m.RefID)
	} else {
		// Successfully deleted existing session.
		event.AuditErr([]string{m.IP(), "session %s", "deleted"}, m.RefID)
	}

	// Set new auth token and ref id.
	m.SetAuthToken(rnd.AuthToken())
	m.RefID = rnd.RefID(SessionPrefix)

	// Get current time.
	now := Now()

	// Set timestamps to now.
	m.CreatedAt = now
	m.UpdatedAt = now

	return m
}

// CacheDuration updates the session entity cache.
func (m *Session) CacheDuration(d time.Duration) {
	if !rnd.IsSessionID(m.ID) {
		return
	}

	CacheSession(m, d)
}

// errClientOwnerUnavailable is returned when the account a client belongs to cannot be read.
var errClientOwnerUnavailable = errors.New("client owner unavailable")

// resolveClient assigns the client of a client session before it is shared through the session cache,
// keeping the auth provider and method stored with the session, and returns an error if the client or
// its owner cannot be read.
func (m *Session) resolveClient() error {
	if m.client != nil || m.ClientUID == "" {
		return nil
	}

	c, err := CachedClientByUID(m.ClientUID)

	if err != nil {
		return err
	}

	m.setClient(&c, true)

	if m.UserUID != "" && m.user == nil {
		return errClientOwnerUnavailable
	}

	return nil
}

// Cache caches the session with the default expiration duration.
func (m *Session) Cache() {
	m.CacheDuration(SessionCacheDuration)
}

// ClearCache deletes the session from the cache.
func (m *Session) ClearCache() {
	DeleteFromSessionCache(m.ID)
}

// Create new entity in the database.
func (m *Session) Create() (err error) {
	if err = Db().Create(m).Error; err == nil && rnd.IsSessionID(m.ID) {
		m.stored = true
		m.Cache()
	}

	return err
}

// Save inserts a new session, or updates the row of a session that is already stored.
func (m *Session) Save() error {
	if m.stored {
		if err := Update(m, "ID"); err != nil {
			if verifyErr := m.VerifyStored(); verifyErr != nil {
				return verifyErr
			}

			return err
		}
	} else if err := Db().Save(m).Error; err != nil {
		return err
	}

	if rnd.IsSessionID(m.ID) {
		m.stored = true
		m.Cache()
	}

	// Limit the number of sessions that are created with an app password.
	if !m.GetMethod().IsSession() {
		return nil
	} else if !m.GetProvider().IsApplication() {
		return nil
	} else if client := m.GetClient(); client.NoName() || client.Tokens() < 1 {
		return nil
	} else if deleted := DeleteClientSessions(client, authn.MethodSession, client.Tokens(), m.ID); deleted > 0 {
		event.AuditInfo([]string{m.IP(), "session %s", "deleted %s"}, m.RefID, english.Plural(deleted, "previously created client session", "previously created client sessions"))
	}

	return nil
}

// Delete permanently deletes a session.
func (m *Session) Delete() error {
	return DeleteSession(m)
}

// Updates multiple properties in the database.
func (m *Session) Updates(values any) error {
	return UnscopedDb().Model(m).Updates(values).Error
}

// BeforeCreate creates a random UID if needed before inserting a new row to the database.
func (m *Session) BeforeCreate(tx *gorm.DB) error {
	if rnd.InvalidRefID(m.RefID) {
		m.RefID = rnd.RefID(SessionPrefix)
		tx.Statement.SetColumn("RefID", m.RefID)
	}

	if rnd.IsSessionID(m.ID) {
		return nil
	}

	m.Regenerate()

	tx.Statement.SetColumn("ID", m.ID)

	return nil
}

// SetClient sets the client of this session, including its auth provider and method.
func (m *Session) SetClient(c *Client) *Session {
	return m.setClient(c, false)
}

// setClient sets the client of this session and, unless keepAuth is true, its auth provider and method.
func (m *Session) setClient(c *Client, keepAuth bool) *Session {
	if c == nil {
		return m
	}

	m.client = c
	m.ClientUID = c.GetUID()
	m.ClientName = c.ClientName

	if !keepAuth {
		m.AuthProvider = c.Provider().String()
		m.AuthMethod = c.Method().String()
	}

	m.AuthScope = c.Scope()

	// Keep an owner already resolved, and the owner's UID if its account cannot be read.
	if u := m.user; u != nil && c.UserUID != "" && u.UserUID == c.UserUID {
		m.SetUser(u)
	} else if u = c.User(); u.HasUID() || c.UserUID == "" {
		m.SetUser(u)
	} else {
		m.user = nil
		m.UserUID = c.UserUID
		m.UserName = c.UserName
	}

	return m
}

// SetClientName changes the client name of this session.
func (m *Session) SetClientName(s string) *Session {
	if s == "" {
		return m
	}

	m.ClientName = clean.Name(s)

	return m
}

// GetClient returns the client this session belongs to.
func (m *Session) GetClient() *Client {
	if m == nil {
		return &Client{}
	} else if m.client != nil {
		return m.client
	}

	// Get client ID.
	uid := m.ClientUID

	if c, err := CachedClientByUID(uid); err == nil {
		m.setClient(&c, true)
		return m.client
	}

	// Get client role.
	role := m.clientRole(false)

	return &Client{
		UserUID:    m.UserUID,
		UserName:   m.UserName,
		ClientUID:  uid,
		ClientName: m.GetClientName(),
		ClientRole: role.String(),
		AuthScope:  m.Scope(),
		AuthMethod: m.AuthMethod,
	}
}

// GetClientName returns the client name.
func (m *Session) GetClientName() string {
	return m.ClientName
}

// GetClientRole returns the client ACL role.
func (m *Session) GetClientRole() acl.Role {
	return m.clientRole(true)
}

// GetClientInfo returns the client identifier string.
func (m *Session) GetClientInfo() string {
	if m.HasClient() {
		return m.GetClient().String()
	} else if m.ClientName != "" {
		return m.ClientName
	}

	return report.NotAssigned
}

// HasClient checks if a client entity is assigned to the session.
func (m *Session) HasClient() bool {
	if m == nil {
		return false
	}

	return m.ClientUID != ""
}

// NoClient if this session has no client entity assigned.
func (m *Session) NoClient() bool {
	return !m.HasClient()
}

// IsOAuthApp reports whether the session is an access token of an app connected with the OAuth app flow.
func (m *Session) IsOAuthApp() bool {
	return m != nil && authn.Provider(m.AuthProvider) == authn.ProviderOAuthApp
}

// HasAudience reports whether the session was issued for a specific resource only, such as an app access token.
func (m *Session) HasAudience() bool {
	return m != nil && m.AuthAudience != ""
}

// IsClient checks if this session authenticates an API client.
func (m *Session) IsClient() bool {
	return authn.Provider(m.AuthProvider).IsClient()
}

// IsApplication checks whether this session has been authenticated using an app password.
// The application provider is set only for user-bound app passwords, regardless of the grant
// type that minted them (password for local users, session for OIDC-only users, cli for the
// "auth add" command), so the provider alone identifies an app password.
func (m *Session) IsApplication() bool {
	return authn.Provider(m.AuthProvider).IsApplication()
}

// IsAppPassword reports whether the session is an app password, and not a session that was signed in with one.
func (m *Session) IsAppPassword() bool {
	return m.IsApplication() && m.GetMethod().IsNot(authn.MethodSession)
}

// clientRole resolves the client role for this session. When resolve is true it
// may perform a one-time lookup via CachedClientByUID; callers that already
// depend on GetClientRole must pass resolve=false to avoid a recursive loop
// between GetClient() and GetClientRole().
func (m *Session) clientRole(resolve bool) acl.Role {
	if m == nil {
		return acl.RoleNone
	}

	if c := m.client; c != nil {
		return c.AclRole()
	}

	if !resolve || m.ClientUID == "" {
		// Skip lookup to avoid recursive loop.
	} else if c, err := CachedClientByUID(m.ClientUID); err == nil {
		m.setClient(&c, true)
		return c.AclRole()
	}

	if m.IsClient() {
		if authn.MethodJWT.NotEqual(m.AuthMethod) {
			// Do nothing.
		} else if role, _, hasRole := strings.Cut(m.AuthIssuer, ":"); !hasRole {
			// Do nothing.
		} else if aclRole, roleFound := acl.ClientRoles[role]; roleFound {
			return aclRole
		}

		return acl.RoleClient
	}

	return acl.RoleNone
}

// ClientDisabled reports whether the session belongs to a registered client that is missing, deleted, or
// disabled, based on the cached client rather than the copy held by the session.
func (m *Session) ClientDisabled() bool {
	if m == nil || m.ClientUID == "" {
		return false
	}

	c, err := CachedClientByUID(m.ClientUID)

	return err != nil || c.Disabled()
}

// GetUser returns the related user entity.
func (m *Session) GetUser() *User {
	switch {
	case m == nil:
		return &User{}
	case m.user != nil:
		return m.user
	case m.UserUID == "":
		return &User{}
	}

	if u := FindUserByUID(m.UserUID); u != nil {
		m.SetUser(u)
		return m.user
	}

	return &User{}
}

// PeekUser returns the session's user like GetUser, but reads only the account row if the user is not
// loaded yet, for frequent checks that need no related records.
func (m *Session) PeekUser() *User {
	switch {
	case m == nil:
		return &User{}
	case m.user != nil:
		return m.user
	case rnd.InvalidUID(m.UserUID, UserUID):
		return &User{}
	}

	if u := findUserRow(User{UserUID: m.UserUID}); u != nil {
		m.SetUser(u)
		return m.user
	}

	return &User{}
}

// GetUserRole returns the session's user ACL role.
func (m *Session) GetUserRole() acl.Role {
	return m.GetUser().AclRole()
}

// LogRole returns the role that audit logs name for the session: the client role of a client session, otherwise
// the account role.
func (m *Session) LogRole() acl.Role {
	if m == nil {
		return acl.RoleNone
	} else if m.IsClient() {
		return m.GetClientRole()
	}

	return m.GetUserRole()
}

// UserInfo returns the session's user information.
func (m *Session) UserInfo() string {
	name := m.GetUserName()

	if name != "" {
		return name
	}

	return m.GetUserRole().String()
}

// SetUser updates the user entity of this session.
func (m *Session) SetUser(u *User) *Session {
	if u == nil {
		return m
	}

	// Update user.
	m.user = u
	m.UserUID = u.UserUID
	m.UserName = u.UserName

	// Default to user scope.
	if m.NoScope() {
		m.AuthScope = u.Scope()
	}

	// Update the preview token, which stays registered only while the account is active.
	if !u.isInactive() {
		m.SetPreviewToken(u.PreviewToken)
	} else if m.ID != "" {
		PreviewToken.Unset(m.ID)
	}

	return m
}

// HasUser checks if a user entity is assigned to the session.
func (m *Session) HasUser() bool {
	if m == nil {
		return false
	}

	return m.UserUID != ""
}

// NoUser checks if this session has no user entity assigned.
func (m *Session) NoUser() bool {
	return !m.HasUser()
}

// RefreshUser updates the cached user data.
func (m *Session) RefreshUser() *Session {
	// Remove user if uid is nil.
	if m.UserUID == "" {
		m.user = nil
		return m
	}

	// Fetch matching record.
	if u := FindUserByUID(m.UserUID); u != nil {
		m.SetUser(u)
	}

	return m
}

// GetUserName returns the login name.
func (m *Session) GetUserName() string {
	return m.UserName
}

// GetAuthInfo returns information about the authentication type.
func (m *Session) GetAuthInfo() string {
	provider := m.GetProvider()
	method := m.GetMethod()

	if method.IsDefault() {
		return provider.Pretty()
	}

	return fmt.Sprintf("%s (%s)", provider.Pretty(), method.Pretty())
}

// SetAuthID sets a custom authentication identifier.
func (m *Session) SetAuthID(id, issuer string) *Session {
	if id == "" {
		return m
	}

	m.AuthID = clean.Auth(id)
	m.AuthIssuer = clean.Uri(issuer)

	return m
}

// GetProvider returns the authentication provider.
func (m *Session) GetProvider() authn.ProviderType {
	return authn.Provider(m.AuthProvider)
}

// SetProvider updates the session's authentication provider.
func (m *Session) SetProvider(provider authn.ProviderType) *Session {
	if provider == "" {
		return m
	}

	m.AuthProvider = provider.String()

	return m
}

// GetMethod returns the authentication method.
func (m *Session) GetMethod() authn.MethodType {
	return authn.Method(m.AuthMethod)
}

// Is2FA checks if 2-Factor Authentication (2FA) was used to log in.
func (m *Session) Is2FA() bool {
	return m.GetMethod().Is(authn.Method2FA)
}

// SetMethod sets a custom authentication method.
func (m *Session) SetMethod(method authn.MethodType) *Session {
	if method == "" {
		return m
	}

	m.AuthMethod = method.String()

	return m
}

// Scope returns the authorization scope as a sanitized string.
func (m *Session) Scope() string {
	return clean.Scope(m.AuthScope)
}

// NoScope checks if the session has no scope restrictions.
func (m *Session) NoScope() bool {
	return m.AuthScope == "" || m.AuthScope == list.Any
}

// HasScope checks if the session has scope restrictions.
func (m *Session) HasScope() bool {
	return m.AuthScope != "" && m.AuthScope != list.Any
}

// ValidateScope checks if the scope does not exclude access to specified resource.
func (m *Session) ValidateScope(resource acl.Resource, perms acl.Permissions) bool {
	return acl.ScopePermits(m.AuthScope, resource, perms)
}

// InsufficientScope checks if the scope does not include access to specified resource.
func (m *Session) InsufficientScope(resource acl.Resource, perms acl.Permissions) bool {
	return !m.ValidateScope(resource, perms)
}

// ScopePermitsAny checks if the scope, if any, permits perm on at least one of the resources.
// It is independent of the role check in GrantsForAny, which may match another resource, and
// requires a session.
func (m *Session) ScopePermitsAny(resources acl.Resources, perm acl.Permission) bool {
	if m.NoScope() {
		return true
	}

	perms := acl.Permissions{perm}

	for i := range resources {
		if m.ValidateScope(resources[i], perms) {
			return true
		}
	}

	return false
}

// ScopePermitsDownload checks if the scope includes download access to pictures or their files, the two
// resources the download endpoints authorize against. Token delivery consults it; the endpoints apply
// their own per-resource scope check.
func (m *Session) ScopePermitsDownload() bool {
	return m.ScopePermitsAny(acl.Resources{acl.ResourcePhotos, acl.ResourceFiles}, acl.ActionDownload)
}

// ScopePermitsPreview checks if the scope includes viewing pictures or their files, the two resources
// thumbnails and videos authorize against. The preview endpoints apply their own per-resource scope check.
func (m *Session) ScopePermitsPreview() bool {
	return m.ScopePermitsAny(acl.Resources{acl.ResourcePhotos, acl.ResourceFiles}, acl.ActionView)
}

// RolePermitsPreview checks if the client role of the session may view pictures or their files, as the
// REST API requires. The preview endpoints apply their own per-resource role check.
func (m *Session) RolePermitsPreview() bool {
	role := m.GetClientRole()
	perms := acl.Permissions{acl.ActionView}

	return acl.Rules.AllowAny(acl.ResourcePhotos, role, perms) || acl.Rules.AllowAny(acl.ResourceFiles, role, perms)
}

// SignedPreview reports whether the session belongs to a registered client without an account and has a
// valid ID, so it receives signed preview tokens instead of a stored one.
func (m *Session) SignedPreview() bool {
	return m.HasClient() && m.NoUser() && m.IsClient() && rnd.IsSessionID(m.ID)
}

// SetScope sets a custom authentication scope.
func (m *Session) SetScope(scope string) *Session {
	if scope == "" {
		return m
	}

	m.AuthScope = clean.Scope(scope)

	return m
}

// GetGrantType returns the session's grant type as authn.GrantType.
func (m *Session) GetGrantType() authn.GrantType {
	return authn.Grant(m.GrantType)
}

// SetGrantType sets the session's grant type if no type has been set yet.
func (m *Session) SetGrantType(t authn.GrantType) *Session {
	if t.IsUndefined() || m.GrantType != "" {
		return m
	}

	m.GrantType = t.String()

	return m
}

// ChangePassword changes the password of the current user.
func (m *Session) ChangePassword(newPw string) (err error) {
	u := m.GetUser()

	if u == nil {
		return fmt.Errorf("unknown user")
	}

	// Change password.
	if err = u.SetPassword(newPw); err != nil {
		return err
	}

	if !u.isInactive() {
		m.SetPreviewToken(u.PreviewToken)
	}

	return nil
}

// SetPreviewToken updates the preview token if not empty, or generates one if the session has none and
// does not receive signed preview tokens. A different value already registered under the session ID is
// released first.
func (m *Session) SetPreviewToken(token string) *Session {
	switch {
	case m.ID == "":
		return m
	case token != "":
		m.PreviewToken = token
	case m.PreviewToken == "" && !m.SignedPreview():
		m.PreviewToken = GenerateToken()
	default:
		return m
	}

	if prev := PreviewToken.Get(m.ID); prev != "" && prev != m.PreviewToken {
		PreviewToken.Unset(m.ID)
	}

	PreviewToken.Set(m.ID, m.PreviewToken)

	return m
}

// GetData returns the data that belong to this session.
func (m *Session) GetData() (data *SessionData) {
	if m.data != nil {
		return m.data
	}

	data = NewSessionData()

	if len(m.DataJSON) == 0 {
		return data
	} else if err := json.Unmarshal(m.DataJSON, data); err != nil {
		log.Errorf("auth: failed to read session data (%s)", err)
	} else {
		data.RefreshShares()
		m.data = data
	}

	return data
}

// SetData updates the data that belong to this session.
func (m *Session) SetData(data *SessionData) *Session {
	if data == nil {
		log.Debugf("auth: nil cannot be set as session data (%s)", m.RefID)
		return m
	}

	// Refresh session data.
	data.RefreshShares()

	if j, err := json.Marshal(data); err != nil {
		log.Debugf("auth: failed to set session data (%s)", err)
	} else {
		m.DataJSON = j
	}

	m.data = data

	return m
}

// SetContext sets the session request context.
func (m *Session) SetContext(c *gin.Context) *Session {
	if c == nil || m == nil {
		return &Session{}
	}

	// Set client ip address from request context.
	if clientIp := header.ClientIP(c); clientIp != "" {
		m.SetClientIP(clientIp)
	} else if m.ClientIP == "" {
		// Unit tests often do not set a client IP.
		m.SetClientIP(UnknownIP)
	}

	// Set client user agent from request context.
	if ua := header.ClientUserAgent(c); ua != "" {
		m.SetUserAgent(ua)
	}

	return m
}

// UpdateContext sets the session request context and updates the session entry in the database if it has changed.
// It returns ErrSessionNotFound if the session no longer exists, which callers must refuse.
func (m *Session) UpdateContext(c *gin.Context) error {
	if m == nil {
		return ErrSessionNotFound
	} else if c == nil {
		return nil
	}

	changed := false

	// Set client ip address from request context.
	if clientIp := header.ClientIP(c); clientIp != "" && (clientIp != m.ClientIP || m.LoginIP == "") {
		m.SetClientIP(clientIp)
		changed = true
	} else if m.ClientIP == "" {
		// Unit tests often do not set a client IP.
		m.SetClientIP(UnknownIP)
		changed = true
	}

	// Set client user agent from request context.
	if ua := header.ClientUserAgent(c); ua != "" && ua != m.UserAgent {
		m.SetUserAgent(ua)
		changed = true
	}

	if !changed {
		return nil
	} else if err := m.saveContext(); errors.Is(err, ErrSessionNotFound) {
		return err
	} else if err != nil {
		log.Debugf("auth:  %s while updating session context", err)
	}

	return nil
}

// saveContext stores the client address, login address, and user agent with an update-only write
// and evicts the session from the cache if its row no longer exists.
func (m *Session) saveContext() error {
	if !rnd.IsSessionID(m.ID) {
		return nil
	}

	res := UnscopedDb().Model(&Session{}).Where("id = ?", m.ID).UpdateColumns(Values{
		"client_ip":  m.ClientIP,
		"login_ip":   m.LoginIP,
		"login_at":   m.LoginAt,
		"user_agent": m.UserAgent,
	})

	if res.Error != nil {
		return res.Error
	} else if res.RowsAffected > 0 {
		return nil
	}

	// MariaDB counts changed rather than matched rows, so zero alone does not prove the row is gone.
	return m.VerifyStored()
}

// VerifyStored returns ErrSessionNotFound if the session no longer exists in the database, after
// removing it from the session and preview token caches.
func (m *Session) VerifyStored() error {
	if m == nil {
		return ErrSessionNotFound
	} else if !rnd.IsSessionID(m.ID) {
		return nil
	}

	var found int64

	if err := UnscopedDb().Model(&Session{}).Where("id = ?", m.ID).Count(&found).Error; err != nil {
		return err
	} else if found > 0 {
		return nil
	}

	clientIp := m.IP()

	m.ClearCache()
	PreviewToken.Unset(m.ID)
	event.AuditWarn([]string{clientIp, "session %s", "not found", status.Denied}, m.RefID)

	return ErrSessionNotFound
}

// IsVisitor checks if the session belongs to a sharing link visitor.
func (m *Session) IsVisitor() bool {
	return m.GetUser().IsVisitor()
}

// IsSuperAdmin checks if the session belongs to a registered super admin user.
func (m *Session) IsSuperAdmin() bool {
	if !m.IsRegistered() {
		return false
	}

	return m.GetUser().IsSuperAdmin()
}

// IsRegistered checks if the session belongs to a registered user account.
func (m *Session) IsRegistered() bool {
	if m == nil || m.user == nil || rnd.InvalidUID(m.UserUID, UserUID) {
		return false
	}

	return m.GetUser().IsRegistered()
}

// NotRegistered checks if the user is not registered with an own account.
func (m *Session) NotRegistered() bool {
	return !m.IsRegistered()
}

// NoShares checks if the session has no shares yet.
func (m *Session) NoShares() bool {
	return !m.HasShares()
}

// HasShares checks if the session has any shares.
func (m *Session) HasShares() bool {
	if user := m.GetUser(); user.IsRegistered() {
		return user.HasShares()
	} else if data := m.GetData(); data == nil {
		return false
	} else {
		return data.HasShares()
	}
}

// HasRegisteredUser checks if the session belongs to a registered user.
func (m *Session) HasRegisteredUser() bool {
	if !m.HasUser() {
		return false
	}

	return m.GetUser().IsRegistered()
}

// HasShare if the session includes the specified share
func (m *Session) HasShare(uid string) bool {
	if user := m.GetUser(); user.IsRegistered() {
		return user.HasShare(uid)
	} else if data := m.GetData(); data == nil {
		return false
	} else {
		return data.HasShare(uid)
	}
}

// SharedUIDs returns shared entity UIDs.
func (m *Session) SharedUIDs() UIDs {
	if user := m.GetUser(); user.IsRegistered() {
		return user.SharedUIDs()
	} else if data := m.GetData(); data == nil {
		return UIDs{}
	} else {
		return data.SharedUIDs()
	}
}

// RedeemToken updates shared entity UIDs using the specified token.
func (m *Session) RedeemToken(token string) (n int) {
	if user := m.GetUser(); user.IsRegistered() {
		return user.RedeemToken(token)
	} else if data := m.GetData(); data == nil {
		return 0
	} else {
		return data.RedeemToken(token)
	}
}

// Expires sets an explicit expiration time.
func (m *Session) Expires(t time.Time) *Session {
	if t.IsZero() {
		return m
	}

	m.SessExpires = t.Unix()

	return m
}

// ExpiresAt returns the time when the session expires.
func (m *Session) ExpiresAt() time.Time {
	if m.SessExpires <= 0 {
		return time.Time{}
	}

	return time.Unix(m.SessExpires, 0)
}

// ExpiresIn returns the expiration time in seconds.
func (m *Session) ExpiresIn() int64 {
	if m.SessExpires <= 0 {
		return 0
	}

	return m.SessExpires - unix.Now()
}

// SetExpiresIn sets the session lifetime in seconds (-1 for infinite).
func (m *Session) SetExpiresIn(expiresIn int64) *Session {
	if expiresIn < 0 {
		m.SessExpires = -1
	} else if expiresIn > 0 {
		m.SessExpires = unix.Now() + expiresIn
	}

	return m
}

// SetTimeout sets the session idle time in seconds (-1 for infinite).
func (m *Session) SetTimeout(timeout int64) *Session {
	if timeout < 0 {
		m.SessTimeout = -1
	} else if timeout > 0 {
		m.SessTimeout = timeout
	}

	return m
}

// Expired checks if the session has expired.
func (m *Session) Expired() bool {
	if m.SessExpires <= 0 {
		return m.TimedOut()
	} else if at := m.ExpiresAt(); at.IsZero() {
		return false
	} else {
		return at.Before(UTC())
	}
}

// TimeoutAt returns the time at which the session will expire due to inactivity.
func (m *Session) TimeoutAt() time.Time {
	if m.SessTimeout <= 0 || m.LastActive <= 0 {
		return m.ExpiresAt()
	} else if t := m.LastActive + m.SessTimeout; t <= m.SessExpires || m.SessExpires <= 0 {
		return time.Unix(m.LastActive+m.SessTimeout, 0)
	} else {
		return m.ExpiresAt()
	}
}

// TimedOut checks if the session has expired due to inactivity..
func (m *Session) TimedOut() bool {
	if at := m.TimeoutAt(); at.IsZero() {
		return false
	} else {
		return at.Before(UTC())
	}
}

// UpdateLastActive sets the time of last activity to now and optionally also updates the auth_sessions table.
func (m *Session) UpdateLastActive(save bool) *Session {
	if m == nil {
		return &Session{}
	} else if m.Invalid() || m.ID == "" {
		return m
	}

	// Set time of last activity to now (Unix timestamp).
	m.LastActive = unix.Now()

	// Update activity timestamp of this session in the auth_sessions table.
	if !save {
		return m
	} else if err := Db().Model(m).UpdateColumn("last_active", m.LastActive).Error; err != nil {
		event.AuditWarn([]string{m.IP(), "session %s", "failed to update activity timestamp", status.Error(err)}, m.RefID)
	}

	// Update the activity timestamp of the parent session, if any.
	if m.GetMethod().IsNot(authn.MethodSession) || m.AuthID == "" || m.AuthID == m.ID {
		return m
	} else if err := Db().Table(Session{}.TableName()).Where("id = ?", m.AuthID).UpdateColumn("last_active", m.LastActive).Error; err != nil {
		event.AuditWarn([]string{m.IP(), "session %s", "failed to update activity timestamp of parent session", status.Error(err)}, m.RefID)
	}

	return m
}

// Invalid checks if the session does not belong to a registered user or a visitor with shares.
func (m *Session) Invalid() bool {
	if m == nil {
		return true
	}

	return !m.Valid()
}

// Valid checks whether the session belongs to a registered user or a visitor with shares.
func (m *Session) Valid() bool {
	if m == nil {
		return false
	} else if m.IsClient() {
		return true
	}

	return m.GetUser().IsRegistered() || m.IsVisitor() && m.HasShares()
}

// Abort aborts the request with the appropriate error code if access to the requested resource is denied.
func (m *Session) Abort(c *gin.Context) bool {
	if m.Valid() {
		return false
	}

	// Abort the request with the appropriate HTTP error code and message.
	switch m.Status {
	case http.StatusUnauthorized:
		c.AbortWithStatusJSON(m.Status, i18n.NewResponse(m.Status, i18n.ErrUnauthorized))
	case http.StatusTooManyRequests:
		c.AbortWithStatusJSON(m.Status, gin.H{"error": "rate limit exceeded", "code": http.StatusTooManyRequests})
	default:
		c.AbortWithStatusJSON(http.StatusForbidden, i18n.NewResponse(http.StatusForbidden, i18n.ErrForbidden))
	}

	return true
}

// SetUserAgent sets the client user agent.
func (m *Session) SetUserAgent(ua string) {
	if m == nil || ua == "" {
		return
	} else if ua = txt.Clip(ua, 512); ua == "" {
		return
	} else if m.UserAgent != "" && m.UserAgent != ua {
		event.AuditWarn([]string{m.IP(), "session %s", "user agent has changed from %s to %s"}, m.RefID, clean.LogQuote(m.UserAgent), clean.LogQuote(ua))
	}

	m.UserAgent = ua
}

// SetClientIP sets the client IP address, and logs a change unless the address stays in the same client
// network (header.ClientNetwork), such as the /64 of a global IPv6 address.
func (m *Session) SetClientIP(ip string) {
	if m == nil || ip == "" {
		return
	} else if parsed := net.ParseIP(ip); parsed == nil {
		return
	} else if ip = parsed.String(); ip == "" {
		return
	} else if m.ClientIP != "" && m.ClientIP != ip && header.ClientNetwork(m.ClientIP) != header.ClientNetwork(ip) {
		event.AuditWarn([]string{ip, "session %s", "client address has changed from %s to %s"}, m.RefID, clean.LogQuote(m.ClientIP), clean.LogQuote(ip))
	}

	m.ClientIP = ip

	if m.LoginIP == "" {
		m.LoginIP = ip
		m.LoginAt = TimeStamp()
	}
}

// IP returns the client IP address, or "unknown" if it is unknown.
func (m *Session) IP() string {
	if m.ClientIP != "" {
		return m.ClientIP
	} else {
		return UnknownIP
	}
}

// HttpStatus returns the session status as HTTP code for the client.
func (m *Session) HttpStatus() int {
	if m.Status > 0 {
		return m.Status
	} else if m.Valid() {
		return http.StatusOK
	}

	return http.StatusUnauthorized
}
