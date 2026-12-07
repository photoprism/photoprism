package form

import "github.com/photoprism/photoprism/pkg/clean"

// SearchUsers represents a user search form.
type SearchUsers struct {
	Query      string `form:"q"`
	User       string `form:"user"`
	Name       string `form:"name"`
	Email      string `form:"email"`
	AuthID     string `form:"auth_id"`
	AuthIssuer string `form:"-" serialize:"-"`
	All        bool   `form:"all"`
	Deleted    bool   `form:"deleted"`
	Count      int    `form:"count" binding:"required" serialize:"-"`
	Offset     int    `form:"offset" serialize:"-"`
	Order      string `form:"order" serialize:"-"`
	Reverse    bool   `form:"reverse" serialize:"-"`
}

// Auth returns the sanitized auth ID to filter by.
func (f *SearchUsers) Auth() string {
	return clean.Auth(f.AuthID)
}

// Issuer returns the sanitized issuer whose auth IDs the filter matches.
func (f *SearchUsers) Issuer() string {
	return clean.Uri(f.AuthIssuer)
}

// GetQuery returns the current search query string.
func (f *SearchUsers) GetQuery() string {
	return f.Query
}

// SetQuery stores the raw query string.
func (f *SearchUsers) SetQuery(q string) {
	f.Query = q
}

// ParseQueryString deserializes the query string into form fields.
func (f *SearchUsers) ParseQueryString() error {
	return ParseQueryString(f)
}
