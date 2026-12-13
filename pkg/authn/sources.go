package authn

// SourceType represents the channel a sign-in comes through, e.g. as the realm of the login log.
type SourceType string

// Sign-in sources.
const (
	SourceAPI    SourceType = "api"
	SourceWebDAV SourceType = "webdav"
	SourceOAuth2 SourceType = SourceType(MethodOAuth2)
)

// String returns the source as a string.
func (t SourceType) String() string {
	return string(t)
}
