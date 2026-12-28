package authn

// Generic status messages for authentication and authorization:
const (
	Passcode = "passcode"
	Session  = "session"
	Sessions = "sessions"
	Users    = "users"

	// AppPassword, AccessToken, and ClientCredentials name sign-in methods in log lines.
	AppPassword       = "app password"
	AccessToken       = "access token"
	ClientCredentials = "client credentials"
)
