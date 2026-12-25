package config

import (
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// reportPreviewAccess logs a warning if preview-access has an unknown value, if public mode or the Portal
// ignores session, and for every option that session takes precedence over.
func (c *Config) reportPreviewAccess() {
	switch access := c.previewAccessOption(); {
	case access == "" || access == PreviewAccessToken:
		return
	case access != PreviewAccessSession:
		event.SystemWarn([]string{"config", "preview-access", "%s is not supported, using %s, so previews do not require a session (use %s or %s)"},
			clean.LogQuote(access), PreviewAccessToken, PreviewAccessToken, PreviewAccessSession)
		return
	case c.Public():
		event.SystemWarn([]string{"config", "preview-access", "session is ignored in public mode"})
		return
	case c.Portal():
		event.SystemWarn([]string{"config", "preview-access", "session is ignored by the portal"})
		return
	}

	if !c.options.SessionCookie {
		event.SystemWarn([]string{"config", "preview-access", "session sets the session cookie although session-cookie is disabled, enable it or set preview-access to token"})
	}

	if c.UseCdn() {
		event.SystemWarn([]string{"config", "preview-access", "session loads previews from this server and not from cdn-url, set preview-access to token to use the cdn for them"})
	}

	if c.options.HttpCachePublic {
		event.SystemWarn([]string{"config", "preview-access", "session keeps previews private although http-cache-public is enabled, disable it or set preview-access to token"})
	} else if c.HttpCachePublic() && !c.UseCdn() {
		event.SystemWarn([]string{"config", "preview-access", "session keeps previews private although cdn-url enables public caching, remove it or set preview-access to token"})
	}

	if c.Starting() {
		log.Infof("config: previews require a signed-in session of the user the token belongs to")
	}
}
