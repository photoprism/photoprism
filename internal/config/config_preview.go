package config

import (
	"fmt"

	"gopkg.in/yaml.v2"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// checkPreviewAccess returns an error if preview-access has an unknown value, or if session cannot be
// enforced as configured. Public mode and the Portal ignore session with a warning.
func (c *Config) checkPreviewAccess() error {
	switch access := c.PreviewAccess(); {
	case access == PreviewAccessToken:
		return nil
	case access != PreviewAccessSession:
		return fmt.Errorf("config: preview-access must be %s or %s, not %s", PreviewAccessToken, PreviewAccessSession, clean.Log(access))
	case c.Public():
		event.SystemWarn([]string{"config", "preview-access", "session is ignored in public mode"})
		return nil
	case c.Portal():
		event.SystemWarn([]string{"config", "preview-access", "session is ignored by the portal"})
		return nil
	case !c.SessionCookie():
		return fmt.Errorf("config: preview-access session requires session-cookie to be enabled")
	case c.HttpCachePublic():
		return fmt.Errorf("config: preview-access session cannot be used with public caching, which %s enables", c.publicCacheOption())
	}

	if c.Starting() {
		log.Infof("config: previews require a signed-in session of the user the token belongs to")
	}

	return nil
}

// publicCacheOption returns the name of the option that makes HttpCachePublic true.
func (c *Config) publicCacheOption() string {
	if c.options.HttpCachePublic {
		return "http-cache-public"
	}

	return "cdn-url"
}

// checkPreviewAccessPatch returns an error if the options patch would enable public caching while
// previews require a session. The patch values are read as applyOptionValues applies them.
func (c *Config) checkPreviewAccessPatch(patch Values) error {
	if !c.PreviewSessionRequired() {
		return nil
	}

	probe := struct {
		HttpCachePublic bool   `yaml:"HttpCachePublic"`
		CdnUrl          string `yaml:"CdnUrl"`
	}{c.options.HttpCachePublic, c.options.CdnUrl}

	subset := Values{}

	for _, key := range []string{"HttpCachePublic", "CdnUrl"} {
		if v, ok := patch[key]; ok {
			subset[key] = v
		}
	}

	if len(subset) == 0 {
		return nil
	} else if b, err := yaml.Marshal(subset); err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidOptionValue, err)
	} else if err = yaml.Unmarshal(b, &probe); err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidOptionValue, err)
	}

	if probe.HttpCachePublic || probe.CdnUrl != "" {
		return fmt.Errorf("%w: preview-access session cannot be used with public caching", ErrInvalidOptionValue)
	}

	return nil
}
